package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
)

// Check facts after prompt assembly, since a high retrieval score alone does
// not mean a supporting passage actually fit in the evidence budget.
func TestEvidenceCoverage(t *testing.T) {
	raw, err := os.ReadFile("../rag/testdata/questions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Query, Answer string }
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal("empty or malformed evaluation set", err)
	}
	articles, err := rag.Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	r := rag.NewRetriever(rag.NewIndex(rag.Split(articles)), provider.Endpoint{}, provider.Endpoint{}, "")
	var evidenceTokens, promptTokens, hits int
	for _, sample := range cases {
		result := r.Search(t.Context(), sample.Query)
		_, text := Evidence(result.Chunks)
		cost := tokens(text)
		evidenceTokens += cost
		promptTokens += inputTokens(instructions+"\n"+text, modelHistory(nil, sample.Query))
		found := false
		for _, fact := range strings.Split(sample.Answer, "|") {
			if strings.Contains(text, fact) {
				found = true
				break
			}
		}
		if !found || cost > evidenceBudget {
			t.Errorf("资料缺失或超出预算 %q (%d tokens)", sample.Query, cost)
		} else {
			hits++
		}
	}
	t.Logf("证据命中 %d/%d · 平均资料 %.1f tokens · 无历史整轮输入 %.1f tokens", hits, len(cases), float64(evidenceTokens)/float64(len(cases)), float64(promptTokens)/float64(len(cases)))
}
