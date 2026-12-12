package rag

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
)

type evalCase struct {
	Query, Answer string
}

func questions(t *testing.T) []evalCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/questions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []evalCase
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal("empty or malformed evaluation set", err)
	}
	return cases
}

func TestRetrievalEvaluation(t *testing.T) {
	articles, err := Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	var flattened strings.Builder
	for _, article := range articles {
		fmt.Fprintf(&flattened, "%s\n%s\n%s\n\n", article.Title, article.Keywords, article.Body)
	}
	var windows []Chunk
	all := []rune(flattened.String())
	for start := 0; start < len(all); start += 900 {
		windows = append(windows, Chunk{ID: fmt.Sprint(start), URL: fmt.Sprint(start), Text: string(all[start:min(start+1000, len(all))])})
	}
	structured := Split(articles)
	oldIndex, newIndex := NewIndex(windows), NewIndex(structured)
	baseline := measure(t, "fixed-1000/100 + BM25", oldIndex, nil, nil)
	current := measure(t, "topic-280 + BM25", newIndex, nil, nil)
	if current.hits < baseline.hits || current.hits != len(questions(t)) {
		t.Fatal("结构分块的离线召回退化")
	}

	embedBin := os.Getenv("ARK_EVAL_EMBED_BIN")
	if embedBin == "" {
		return
	}
	questions := questions(t)
	queries := make([]string, 0, len(questions))
	for _, question := range questions {
		queries = append(queries, question.Query)
	}
	queryVectors := appleVectors(t, embedBin, queries)
	for _, variant := range []struct {
		name  string
		index *Index
	}{
		{"fixed-1000/100", oldIndex}, {"topic-280", newIndex},
	} {
		input := make([]string, 0, len(variant.index.chunks))
		for _, chunk := range variant.index.chunks {
			input = append(input, chunk.SemanticText())
		}
		embeddings := appleVectors(t, embedBin, input)
		measure(t, variant.name+" + cosine", variant.index, queryVectors, embeddings, "cosine")
		measure(t, variant.name+" + RRF", variant.index, queryVectors, embeddings)
	}
}

type metrics struct {
	hits       int
	reciprocal float64
}

func measure(t *testing.T, name string, index *Index, queries, embeddings [][]float64, mode ...string) metrics {
	t.Helper()
	questions := questions(t)
	var stats metrics
	var misses, lower []string
	var runes int
	for n, sample := range questions {
		lexical := index.rank(sample.Query)
		if embeddings != nil {
			scores := map[int]float64{}
			for doc, vector := range embeddings {
				if score := cosine(queries[n], vector); score > 0 {
					scores[doc] = score
				}
			}
			dense := sorted(scores)
			if slices.Contains(mode, "cosine") {
				lexical = dense
			} else {
				lexical = fuse(lexical, dense)
			}
		}
		selected := index.selectChunks(lexical)
		for _, chunk := range selected {
			runes += len([]rune(chunk.Context()))
		}
		position := slices.IndexFunc(selected, func(c Chunk) bool {
			for _, phrase := range strings.Split(sample.Answer, "|") {
				if strings.Contains(c.Text, phrase) {
					return true
				}
			}
			return false
		})
		if position >= 0 {
			stats.hits++
			if position > 0 {
				lower = append(lower, fmt.Sprintf("%d:%s", position+1, sample.Query))
			}
			stats.reciprocal += 1 / float64(position+1)
		} else {
			misses = append(misses, sample.Query)
		}
	}
	t.Logf("%s · Hit@5 %d/%d · MRR@5 %.3f · 平均召回文本（含关键词） %d 字符 · 非首位 %v · misses %v", name, stats.hits, len(questions), stats.reciprocal/float64(len(questions)), runes/len(questions), lower, misses)
	return stats
}

func appleVectors(t *testing.T, bin string, input []string) [][]float64 {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Stderr = os.Stderr
	payload, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var vectors [][]float64
	if err := json.Unmarshal(payload, &vectors); err != nil {
		t.Fatal(err)
	}
	if err := provider.ValidateVectors(vectors, len(input)); err != nil {
		t.Fatal(err)
	}
	return vectors
}

func TestSectionBoundaries(t *testing.T) {
	articles := []Article{
		{"甲", "https://example.com/a", "别名甲", strings.Repeat(strings.Repeat("甲", 60)+"。", 16)},
		{"乙", "https://example.com/b", "别名乙", strings.Repeat("乙", 950)},
	}
	chunks := Split(articles)
	for _, c := range chunks {
		want, other := "甲", "乙"
		if c.Title == "乙" {
			want, other = other, want
		}
		if !strings.Contains(c.Context(), "别名"+want) || strings.Contains(c.Text, other) || len([]rune(c.Text)) > maxRunes {
			t.Fatalf("块边界无效: %+v", c)
		}
	}
	if len(chunks) < 6 {
		t.Fatalf("长段落需要切分：%d", len(chunks))
	}
}

func TestKnownCorpusCorrections(t *testing.T) {
	articles, err := Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	if len(articles) < 400 {
		t.Fatalf("unexpected corpus size: %d", len(articles))
	}
	for name, fact := range map[string]string{"12F": "2星术师", "阿兰娜": "5星辅助", "山": "6星近卫"} {
		index := slices.IndexFunc(articles, func(a Article) bool { return a.Title == name })
		if index < 0 || !strings.Contains(articles[index].Body, fact) {
			t.Errorf("%s missing %s", name, fact)
		}
	}
}
