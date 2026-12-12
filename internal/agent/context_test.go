package agent

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

func TestMigratedConversationBudget(t *testing.T) {
	// A six-turn fixture fits the old 12-message / 8,500-character window in full.
	// It includes long replies, mixed scripts, and distinct recent questions.
	var history []session.Message
	var previous []provider.Message
	for i := range 6 {
		question := fmt.Sprintf("第 %d 次调整，先锋和治疗怎么配合？", i+1)
		answer := strings.Repeat("先确定阻挡位，再用先锋回费。治疗要覆盖主要承伤位置，给后续部署留出费用。\n", 18)
		history = append(history, session.Message{Role: "user", Content: question}, session.Message{Role: "assistant", Content: answer})
		previous = append(previous, provider.Message{Role: "user", Content: question}, provider.Message{Role: "assistant", Content: answer})
	}
	for _, question := range []string{"那她的技能呢？", "公开招募怎么设置？"} {
		current := modelHistory(history, question)
		before := inputTokens("", previous)
		after := inputTokens("", current[:len(current)-1])
		t.Logf("%s · 六轮历史 %d → %d tokens，保留当前问题全文", question, before, after)
		if after > historyBudget || after >= before || current[len(current)-1].Content != question ||
			!strings.HasPrefix(current[len(current)-3].Content, "第 6 次") {
			t.Fatal("历史截取遗漏当前问题或最近一轮，或超出预算")
		}
		for i, msg := range current {
			if !utf8.ValidString(msg.Content) || (msg.Role == "user") != (i%2 == 0) {
				t.Errorf("invalid message %d", i)
			}
		}
	}
}

func TestContextSkipsFailedTurns(t *testing.T) {
	history := []session.Message{
		{Role: "user", Content: "山二技能怎么用？"}, {Role: "assistant", Content: "横扫架势"},
		{Role: "user", Content: "别的干员"}, {Role: "assistant", Content: "未完成", Status: "cancelled"},
		{Role: "user", Content: "未收到回复的提问"},
	}
	question := "那他的三技能呢？"
	if query := RetrievalQuery(history, question); !strings.Contains(query, "山二技能") {
		t.Error(query)
	}
	got := modelHistory(history, question)
	if len(got) != 3 || got[0].Content != history[0].Content || got[1].Content != history[1].Content {
		t.Fatal(got)
	}
	if clipped := fitText(strings.Repeat("中文と絵文字🧭", 1200), 32); !utf8.ValidString(clipped) || tokens(clipped) > 32 || clipped == "" {
		t.Errorf("invalid UTF-8 token boundary: %q", clipped)
	}
}

func TestEvidenceBudgetAndCitationNumbers(t *testing.T) {
	chunks := []rag.Chunk{
		{Title: "首条", URL: "https://example.org/first", Text: "甲"},
		{Title: "重复", URL: "https://example.org/duplicate", Text: "甲"},
		{Title: "超长", URL: "https://example.org/long", Text: strings.Repeat("段落。", 900)},
		{Title: "末条", URL: "https://example.org/last", Text: "乙"},
	}
	sources, text := Evidence(chunks)
	if len(sources) != 2 || !strings.Contains(text, "[2] 末条") || tokens(text) > evidenceBudget {
		t.Errorf("sources=%v, evidence=%s", sources, text)
	}
}
