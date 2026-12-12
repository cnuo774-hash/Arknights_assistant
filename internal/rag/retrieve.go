package rag

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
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
	cache    embeddingCache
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
	var scope string
	r.cache, scope = cacheFor(cacheDir, embedding, index.chunks)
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

func (r *Retriever) dense(ctx context.Context, query string) ([]scored, string) {
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	// Probe with just the query before starting a potentially costly corpus build.
	queryVectors, err := r.embed.Embed(ctx, []string{query})
	if err != nil {
		return nil, "查询向量暂不可用，已使用关键词检索：" + err.Error()
	}
	queryVector := queryVectors[0]
	vectors, warning, err := r.initialize(ctx, len(queryVector))
	if err != nil {
		return nil, "语义索引暂不可用，已使用关键词检索：" + err.Error()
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

func (r *Retriever) initialize(ctx context.Context, dimension int) ([][]float64, string, error) {
	select {
	case r.initGate <- struct{}{}:
		defer func() { <-r.initGate }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	if r.vectors == nil {
		vectors, err := r.embedCorpus(ctx, dimension)
		if err != nil {
			return nil, "", err
		}
		r.vectors = vectors
	}
	if len(r.vectors[0]) != dimension {
		return nil, "", fmt.Errorf("查询向量维度变化，请检查模型配置后重新保存")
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
