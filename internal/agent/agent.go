package agent

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

//go:embed answer.txt
var instructions string

type Searcher interface {
	Search(context.Context, string) rag.Result
}

type ChatModel interface {
	Stream(context.Context, string, []provider.Message, func(string)) error
}

type Agent struct {
	Retrieval Searcher
	Model     ChatModel
}

func (a Agent) Answer(ctx context.Context, history []session.Message, question string,
	onEvidence func([]session.Source, rag.Result), onText func(string)) error {
	result := a.Retrieval.Search(ctx, RetrievalQuery(history, question))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	sources, evidence := Evidence(result.Chunks)
	onEvidence(sources, result)
	return a.Model.Stream(ctx, instructions+"\n"+evidence, modelHistory(history, question), onText)
}

func Evidence(chunks []rag.Chunk) ([]session.Source, string) {
	sources := []session.Source{}
	byURL := map[string]int{}
	var context strings.Builder
	for _, chunk := range chunks {
		number := byURL[chunk.URL]
		if number == 0 {
			sources = append(sources, session.Source{Title: chunk.Title, URL: chunk.URL})
			number = len(sources)
			byURL[chunk.URL] = number
		}
		fmt.Fprintf(&context, "\n[%d] %s\n%s\n", number, chunk.Title, chunk.Text)
	}
	if len(sources) == 0 {
		return sources, "此次检索未找到可信资料。"
	}
	return sources, context.String()
}

// RetrievalQuery keeps independent questions isolated and adds the last explicit
// topic to short follow-ups without making a separate remote model call.
func RetrievalQuery(history []session.Message, question string) string {
	if !followup(question) {
		return question
	}
	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		if item.Role == "user" && !followup(item.Content) {
			topic := []rune(item.Content)
			return question + "\n" + string(topic[:min(len(topic), 140)])
		}
	}
	return question
}

func followup(text string) bool {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 45 {
		return false
	}
	for _, prefix := range []string{"那他", "那她", "那它", "那要", "那该", "那怎么", "那二", "那三", "那一",
		"然后呢", "那如果", "那么", "它", "他", "她", "这个", "这位", "这种", "刚才", "上述",
		"二技能呢", "三技能呢", "一技能呢", "二技能", "三技能", "一技能", "那一关", "还有呢",
		"需要专精吗", "值得练吗", "怎么用", "先升哪个", "有什么区别"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func modelHistory(history []session.Message, question string) []provider.Message {
	const budget = 8500
	messages := []provider.Message{{Role: "user", Content: question}}
	remaining := budget
	for i := len(history) - 1; i >= max(0, len(history)-12) && remaining > 0; i-- {
		item := history[i]
		if (item.Role != "user" && item.Role != "assistant") || item.Status != "" || item.Content == "" {
			continue
		}
		text := []rune(item.Content)
		if len(text) > remaining {
			text = text[len(text)-remaining:]
		}
		messages = append(messages, provider.Message{Role: item.Role, Content: string(text)})
		remaining -= len(text)
	}
	// Providers expect chronological turns, with a user message first.
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	if messages[0].Role == "assistant" {
		messages = messages[1:]
	}
	merged := messages[:0]
	for _, msg := range messages {
		if n := len(merged); n > 0 && merged[n-1].Role == msg.Role {
			merged[n-1].Content += "\n\n" + msg.Content
		} else {
			merged = append(merged, msg)
		}
	}
	return merged
}
