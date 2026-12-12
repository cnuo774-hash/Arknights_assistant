package agent

import (
	"context"
	_ "embed"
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
	onEvidence func([]session.Source, rag.Result, int), onText func(string)) error {
	result := a.Retrieval.Search(ctx, RetrievalQuery(history, question))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	sources, evidence := Evidence(result.Chunks)
	system := instructions + "\n" + evidence
	messages := modelHistory(history, question)
	onEvidence(sources, result, inputTokens(system, messages))
	return a.Model.Stream(ctx, system, messages, onText)
}

// RetrievalQuery keeps independent questions isolated and adds the last explicit
// topic to short follow-ups without making a separate remote model call.
func RetrievalQuery(history []session.Message, question string) string {
	if !followup(question) {
		return question
	}
	for i := len(history) - 2; i >= max(0, len(history)-16); i-- {
		item := history[i]
		if item.Role == "user" && history[i+1].Role == "assistant" && history[i+1].Status == "" && !followup(item.Content) {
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
		"需要专精吗", "值得练吗", "怎么用", "先升哪个", "有什么区别", "继续", "再说", "上面", "刚刚", "换成", "有替代", "精二呢", "模组呢", "专精呢"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}
