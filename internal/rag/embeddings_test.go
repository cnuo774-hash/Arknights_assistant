package rag

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
)

type countingEmbedder struct {
	mu     sync.Mutex
	inputs []string
	fail   string
}

func (e *countingEmbedder) Embed(_ context.Context, texts []string) ([][]float64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.inputs = append(e.inputs, texts...)
	if slices.Contains(texts, e.fail) {
		return nil, errors.New("failed batch")
	}
	values := make([][]float64, len(texts))
	for pos := range texts {
		values[pos] = []float64{1, float64(pos + 1)}
	}
	return values, nil
}

func TestContentAddressedEmbeddingMigration(t *testing.T) {
	dir := t.TempDir()
	cfg := provider.Endpoint{Provider: "openai", URL: "https://example.org/v1", Model: "A"}
	chunks := []Chunk{{Title: "甲", Text: "一"}, {Title: "乙", Text: "二"}}
	cache, _ := cacheFor(dir, cfg, chunks)
	old := [][]float64{{1, 2}, {3, 4}}
	for i, chunk := range chunks {
		cache.save(chunk.SemanticText(), old[i])
	}
	run := func(corpus []Chunk, expected int) {
		t.Helper()
		e := &countingEmbedder{}
		r := NewRetriever(NewIndex(corpus), cfg, provider.Endpoint{}, dir)
		r.embed = e
		result, err := r.embedCorpus(t.Context(), 2)
		if err != nil || len(result) != len(corpus) || len(e.inputs) != expected {
			t.Fatalf("inputs=%v vectors=%v err=%v", e.inputs, result, err)
		}
		if cfg.Model == "A" && corpus[0].Title == "乙" && !slices.Equal(result[0], old[1]) {
			t.Fatal("reordered corpus used the wrong vector")
		}
	}
	run(chunks, 0)
	revised := []Chunk{chunks[1], {Title: "甲", Text: "新内容"}, chunks[1]}
	run(revised, 1)
	run(revised, 0)
	cfg.Model = "B"
	run(revised, 2)
}

func TestEmbeddingRetryAndQueryFailure(t *testing.T) {
	dir := t.TempDir()
	cfg := provider.Endpoint{Provider: "openai", Model: "test"}
	chunks := make([]Chunk, 9)
	for i := range chunks {
		chunks[i].Text = fmt.Sprintf("词条%d", i)
	}
	e := &countingEmbedder{fail: "查询"}
	r := NewRetriever(NewIndex(chunks), cfg, provider.Endpoint{}, dir)
	r.embed = e
	if got := r.Search(t.Context(), "查询"); got.Warning == "" || len(e.inputs) != 1 {
		t.Fatal(got, e.inputs)
	}
	// Mimic eight previously completed passages before an interruption.
	for _, chunk := range chunks[:8] {
		r.cache.save(chunk.SemanticText(), []float64{1, 1})
	}
	e.fail = "词条8"
	if _, err := r.embedCorpus(t.Context(), 2); err == nil {
		t.Fatal("missing failed batch")
	}
	e.fail = ""
	e.inputs = nil
	if _, err := r.embedCorpus(t.Context(), 2); err != nil || !slices.Equal(e.inputs, []string{"词条8"}) {
		t.Fatal(err, e.inputs)
	}
}

// This filename is the v2 digest produced by 047ee66 for the original 458
// ordered inputs with this endpoint. No account or actual vectors are needed.
func TestShippedV2IndexUpgrade(t *testing.T) {
	articles, err := Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	chunks := Split(articles)
	dir := t.TempDir()
	cfg := provider.Endpoint{Provider: "openai", URL: "https://example.org/v1", Model: "A"}
	const oldFilename = "embeddings-cf00132182cf33683ea65add.json"
	old := make([][]float64, 458)
	expected := map[string][]float64{}
	for i := range old {
		old[i] = []float64{1, float64(i + 1)}
		expected[v2Inputs[i]] = old[i]
	}
	if err := storage.WriteJSON(filepath.Join(dir, oldFilename), old); err != nil {
		t.Fatal(err)
	}
	// Simulate a background refresh before first use: insert and reorder.
	slices.Reverse(chunks)
	chunks = append(chunks, Chunk{Title: "新增条目", Text: "新技能"})
	e := &countingEmbedder{}
	r := NewRetriever(NewIndex(chunks), cfg, provider.Endpoint{}, dir)
	r.embed = e
	got, err := r.embedCorpus(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	reused := 0
	for i, chunk := range chunks {
		if want, ok := expected[chunk.SemanticText()]; ok {
			if !slices.Equal(got[i], want) {
				t.Fatalf("v2 cache mismatch at %d", i)
			}
			reused++
		}
	}
	if reused == 0 || len(e.inputs) != len(chunks)-reused || !slices.Contains(e.inputs, "新增条目。 新技能") {
		t.Fatalf("v2 upgrade: %d reused, %d misses, path %s", reused, len(e.inputs), r.cache.legacyPath)
	}
	t.Logf("v2 升级复用 %d/%d 个内置向量，额外插入一条后共请求 %d 条", reused, len(chunks)-1, len(e.inputs))
}

func TestInvalidEmbeddingCacheIsNotUsed(t *testing.T) {
	dir := t.TempDir()
	cfg := provider.Endpoint{Provider: "openai", Model: "A"}
	chunks := []Chunk{{Title: "12F", Text: strings.TrimPrefix(v2Inputs[0], "12F。 ")}}
	cache, _ := cacheFor(dir, cfg, chunks)
	if err := storage.WriteJSON(cache.legacyPath, [][]float64{{1, 2}}); err != nil {
		t.Fatal(err)
	}
	cache.save(chunks[0].SemanticText(), []float64{0, 0})
	cache.save(chunks[0].SemanticText(), []float64{1, 2, 3})
	e := &countingEmbedder{}
	r := NewRetriever(NewIndex(chunks), cfg, provider.Endpoint{}, dir)
	r.embed = e
	if _, err := r.embedCorpus(t.Context(), 2); err != nil || len(e.inputs) != 1 {
		t.Fatal("corrupted, truncated or incompatible vector reused", err, e.inputs)
	}
}
