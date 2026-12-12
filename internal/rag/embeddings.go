package rag

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
)

// An embedding belongs to the exact input, model, endpoint and output dimension.
// Reordering entries or editing a different passage must not invalidate it.
type embeddingCache struct {
	dir, legacyPath string
}

func cacheFor(dir string, cfg provider.Endpoint, chunks []Chunk) (embeddingCache, string) {
	digest := sha256.New()
	fmt.Fprintf(digest, "v2\x00%s\x00%s\x00%s", cfg.Provider, cfg.URL, cfg.Model)
	model := fmt.Sprintf("%x", digest.Sum(nil)[:12])
	for _, input := range v2Inputs {
		fmt.Fprintf(digest, "\x00%s", input)
	}
	legacy := fmt.Sprintf("%x", digest.Sum(nil)[:12])
	digest.Reset()
	fmt.Fprint(digest, model)
	// The same semantic summary may refer to newly edited full text. The
	// remote collection must only contain point IDs from the current snapshot.
	for _, chunk := range chunks {
		fmt.Fprintf(digest, "\x00%s\x00%s", chunk.ID, chunk.SemanticText())
	}
	scope := fmt.Sprintf("%x", digest.Sum(nil)[:12])
	if dir == "" {
		return embeddingCache{}, scope
	}
	return embeddingCache{
		dir:        filepath.Join(dir, "vectors", model),
		legacyPath: filepath.Join(dir, "embeddings-"+legacy+".json"),
	}, scope
}

func (c embeddingCache) path(text string, dimension int) string {
	key := sha256.Sum256([]byte(text))
	return filepath.Join(c.dir, fmt.Sprintf("%d-%x.json", dimension, key[:16]))
}

func (c embeddingCache) read(text string, dimension int) []float64 {
	if c.dir == "" {
		return nil
	}
	raw, err := os.ReadFile(c.path(text, dimension))
	var vector []float64
	if err != nil || json.Unmarshal(raw, &vector) != nil || len(vector) != dimension ||
		provider.ValidateVectors([][]float64{vector}, 1) != nil {
		return nil
	}
	return vector
}

func (c embeddingCache) save(text string, vector []float64) {
	if c.dir != "" {
		// A read-only cache must not prevent answering from in-memory vectors.
		_ = storage.WriteJSON(c.path(text, len(vector)), vector)
	}
}

func (c embeddingCache) legacy(dimension int) map[string][]float64 {
	if c.legacyPath == "" {
		return nil
	}
	raw, err := os.ReadFile(c.legacyPath)
	var vectors [][]float64
	if err != nil || json.Unmarshal(raw, &vectors) != nil ||
		provider.ValidateVectors(vectors, len(v2Inputs)) != nil || len(vectors[0]) != dimension {
		return nil
	}
	byInput := make(map[string][]float64, len(vectors))
	for i, input := range v2Inputs {
		byInput[input] = vectors[i]
	}
	return byInput
}

func (r *Retriever) embedCorpus(ctx context.Context, dimension int) ([][]float64, error) {
	const batchSize = 8 // Fits DashScope's text-embedding batch limit.
	const workers = 4
	chunks := r.index.chunks
	// Open the old array only on a miss. Never infer alignment from length.
	legacy := sync.OnceValue(func() map[string][]float64 { return r.cache.legacy(dimension) })
	vectors := make([][]float64, len(chunks))
	var missing []string
	positions := make(map[string][]int)
	for pos, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		text := chunk.SemanticText()
		if saved := r.cache.read(text, dimension); saved != nil {
			vectors[pos] = saved
			continue
		}
		if v2Known[text] {
			if saved := legacy()[text]; saved != nil {
				vectors[pos] = saved
				r.cache.save(text, saved)
				continue
			}
		}
		if len(positions[text]) == 0 {
			missing = append(missing, text)
		}
		positions[text] = append(positions[text], pos)
	}

	// Save completed batches even if another batch fails or the caller cancels.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var errorOnce sync.Once
	for worker := range workers {
		wg.Go(func() {
			for start := worker * batchSize; start < len(missing) && ctx.Err() == nil; start += workers * batchSize {
				texts := missing[start:min(start+batchSize, len(missing))]
				batch, err := r.embed.Embed(ctx, texts)
				if err == nil && (len(batch) != len(texts) || len(batch[0]) != dimension) {
					err = fmt.Errorf("嵌入批次与查询向量的数量或维度不匹配")
				}
				if err != nil {
					errorOnce.Do(func() { firstErr = err; cancel() })
					return
				}
				for i, text := range texts {
					for _, pos := range positions[text] {
						vectors[pos] = batch[i]
					}
					r.cache.save(text, batch[i])
				}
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
