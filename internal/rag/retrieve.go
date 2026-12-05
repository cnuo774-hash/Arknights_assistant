package rag

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

type embedder interface {
	Embed(context.Context, []string) ([][]float64, error)
}

type vectorDB interface {
	Prepare(context.Context, int) error
	Upsert(context.Context, []provider.VectorPoint) error
	Search(context.Context, []float64, int) ([]string, error)
	AwaitVisibility(context.Context, provider.VectorPoint) error
}

type Retriever struct {
	index    *Index
	embed    embedder
	remote   vectorDB
	cache    string
	initGate chan struct{}
	vectors  [][]float64
	synced   bool
}

type Result struct {
	Chunks  []Chunk
	Mode    string
	Warning string
}

func NewRetriever(index *Index, embedding, vector provider.Endpoint, cacheDir string) *Retriever {
	r := &Retriever{index: index, initGate: make(chan struct{}, 1)}
	if embedding.Provider == "disabled" || embedding.Provider == "" {
		return r
	}
	r.embed = provider.Embedder{Endpoint: embedding}
	digest := sha256.New()
	fmt.Fprintf(digest, "v2\x00%s\x00%s\x00%s", embedding.Provider, embedding.URL, embedding.Model)
	for _, c := range index.chunks {
		fmt.Fprintf(digest, "\x00%s", c.SemanticText())
	}
	scope := fmt.Sprintf("%x", digest.Sum(nil)[:12])
	r.cache = filepath.Join(cacheDir, "embeddings-"+scope+".json")
	if vector.Provider != "local" && vector.Provider != "" {
		r.remote = &provider.VectorDB{Endpoint: vector, Scope: scope}
	}
	return r
}

func (r *Retriever) Search(ctx context.Context, query string) Result {
	lexical := r.index.rank(query)
	if r.embed == nil {
		return Result{Chunks: r.index.selectChunks(lexical), Mode: "关键词"}
	}
	dense, warning := r.dense(ctx, query)
	if len(dense) == 0 {
		return Result{Chunks: r.index.selectChunks(lexical), Mode: "关键词", Warning: warning}
	}
	return Result{Chunks: r.index.selectChunks(fuse(lexical, dense)), Mode: "混合", Warning: warning}
}

func (i *Index) selectChunks(ranked []scored) []Chunk {
	chunks := []Chunk{}
	bySource := map[string]int{}
	for _, hit := range ranked {
		chunk := i.chunks[hit.Doc]
		if bySource[chunk.URL] >= 2 {
			continue
		}
		chunks = append(chunks, chunk)
		bySource[chunk.URL]++
		if len(chunks) == 5 {
			break
		}
	}
	return chunks
}

func fuse(lexical, dense []scored) []scored {
	scores := map[int]float64{}
	for rank, hit := range lexical[:min(len(lexical), 15)] {
		scores[hit.Doc] += 3.0 / float64(rank+12)
	}
	for rank, hit := range dense[:min(len(dense), 15)] {
		scores[hit.Doc] += 1.0 / float64(rank+12)
	}
	// Strong exact-term evidence keeps its first place while semantic recall still
	// contributes candidates below it. Weak lexical matches compete normally.
	if len(lexical) == 1 || (len(lexical) > 1 && lexical[0].Score >= 1.18*lexical[1].Score) {
		scores[lexical[0].Doc] += 1
	}
	return sorted(scores)
}

func (r *Retriever) dense(ctx context.Context, query string) ([]scored, string) {
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	var vectors [][]float64
	var warning string
	var queryVectors [][]float64
	var initErr, queryErr error
	var wg sync.WaitGroup
	wg.Go(func() { vectors, warning, initErr = r.initialize(ctx) })
	wg.Go(func() { queryVectors, queryErr = r.embed.Embed(ctx, []string{query}) })
	wg.Wait()
	if initErr != nil {
		return nil, "语义索引暂不可用，已使用关键词检索：" + initErr.Error()
	}
	if queryErr != nil {
		return nil, "查询向量暂不可用，已使用关键词检索：" + queryErr.Error()
	}
	queryVector := queryVectors[0]
	if len(queryVector) != len(vectors[0]) {
		return nil, "查询向量维度已变化，请检查嵌入模型配置"
	}
	if r.remote != nil && warning == "" {
		ids, err := r.remote.Search(ctx, queryVector, 15)
		if err == nil {
			byID := make(map[string]int, len(r.index.chunks))
			for pos, chunk := range r.index.chunks {
				byID[chunk.ID] = pos
			}
			var ranked []scored
			for rank, id := range ids {
				if pos, ok := byID[id]; ok {
					ranked = append(ranked, scored{pos, float64(len(ids) - rank)})
				}
			}
			if len(ranked) != 0 {
				return ranked, warning
			}
		}
		warning = "远程向量查询暂不可用，已使用本地向量"
	}
	scores := map[int]float64{}
	for pos, vector := range vectors {
		if score := cosine(queryVector, vector); score > 0 {
			scores[pos] = score
		}
	}
	return sorted(scores), warning
}

func (r *Retriever) initialize(ctx context.Context) ([][]float64, string, error) {
	select {
	case r.initGate <- struct{}{}:
		defer func() { <-r.initGate }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	chunks := r.index.chunks
	if r.vectors == nil {
		var vectors [][]float64
		if raw, err := os.ReadFile(r.cache); err == nil {
			if json.Unmarshal(raw, &vectors) != nil || provider.ValidateVectors(vectors, len(chunks)) != nil {
				vectors = nil
			}
		}
		if vectors == nil {
			var err error
			vectors, err = r.embedCorpus(ctx)
			if err != nil {
				return nil, "", err
			}
			_ = session.WriteJSON(r.cache, vectors)
		}
		r.vectors = vectors
	}
	if r.remote != nil && !r.synced {
		remoteCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := r.syncRemote(remoteCtx); err != nil {
			return r.vectors, "远程向量库暂不可用，已使用本地向量：" + err.Error(), nil
		}
		r.synced = true
	}
	return r.vectors, "", nil
}

func (r *Retriever) embedCorpus(ctx context.Context) ([][]float64, error) {
	const batchSize = 8 // Also works with DashScope's small text-embedding batch limit.
	const workers = 4
	chunks := r.index.chunks
	vectors := make([][]float64, len(chunks))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var errorOnce sync.Once
	for worker := range workers {
		wg.Go(func() {
			for start := worker * batchSize; start < len(chunks) && ctx.Err() == nil; start += workers * batchSize {
				end := min(start+batchSize, len(chunks))
				texts := make([]string, 0, end-start)
				for _, chunk := range chunks[start:end] {
					texts = append(texts, chunk.SemanticText())
				}
				batch, err := r.embed.Embed(ctx, texts)
				if err != nil {
					errorOnce.Do(func() { firstErr = err; cancel() })
					return
				}
				copy(vectors[start:end], batch)
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return vectors, provider.ValidateVectors(vectors, len(chunks))
}

func (r *Retriever) syncRemote(ctx context.Context) error {
	if err := r.remote.Prepare(ctx, len(r.vectors[0])); err != nil {
		return err
	}
	points := make([]provider.VectorPoint, len(r.vectors))
	for i, values := range r.vectors {
		points[i] = provider.VectorPoint{ID: r.index.chunks[i].ID, Values: values}
	}
	for start := 0; start < len(points); start += 64 {
		if err := r.remote.Upsert(ctx, points[start:min(start+64, len(points))]); err != nil {
			return err
		}
	}
	return r.remote.AwaitVisibility(ctx, points[0])
}

func cosine(a, b []float64) float64 {
	var product, aa, bb float64
	for i := range a {
		product += a[i] * b[i]
		aa += a[i] * a[i]
		bb += b[i] * b[i]
	}
	return product / (math.Sqrt(aa) * math.Sqrt(bb))
}
