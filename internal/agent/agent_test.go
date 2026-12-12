package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

func TestRoutingEvaluation(t *testing.T) {
	articles, err := rag.Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	retriever := rag.NewRetriever(rag.NewIndex(rag.Split(articles)), provider.Endpoint{}, provider.Endpoint{}, "")
	samples := []struct{ prior, next, title string }{
		{"山怎么单守", "那二技能怎么用", "山"},
		{"夜莺怎么处理法伤", "她的大招呢", "夜莺"},
		{"阿兰娜是什么分支", "她的装置呢", "阿兰娜"},
		{"玛恩纳平时挡人吗", "那他的三技能呢", "玛恩纳"},
		{"银灰怎么对付隐匿", "他的专精呢", "银灰"},
		{"棘刺怎么暖机", "那他要开几次", "棘刺"},
		{"玛恩纳解放者如何阻挡，玛恩纳的荣光三技能能覆盖多大范围", "12F星级？", "12F"},
		{"银灰真银斩反隐怎么用", "LS-6 刷什么", "LS-6"},
		{"桃金娘的部署费用和执旗手零阻挡机制", "夜莺呢？", "夜莺"},
		{"阿兰娜有几个支援装置，装置怎么给物理队破甲", "黄昏怎么开", "史尔特尔"},
		{"山优先专精哪个技能，山横扫架势回血多少", "那个技能 LS-6 用得上吗", "LS-6"},
		{"银灰怎么对付隐匿", "塞雷娅一技能是什么", "塞雷娅"},
	}
	hits := make([]int, 3)
	for _, sample := range samples {
		history := []session.Message{
			{Role: "user", Content: sample.prior}, {Role: "assistant", Content: "给出了依据和建议。"},
		}
		queries := []string{sample.next, sample.next + "\n" + sample.prior, RetrievalQuery(history, sample.next)}
		for variant, query := range queries {
			result := retriever.Search(t.Context(), query)
			if len(result.Chunks) > 0 && strings.HasPrefix(result.Chunks[0].Title, sample.title) {
				hits[variant]++
			}
		}
	}
	t.Logf("首条主题命中 · 仅当前问题 %d/%d · 总是拼接历史 %d/%d · 按需拼接历史 %d/%d",
		hits[0], len(samples), hits[1], len(samples), hits[2], len(samples))
	if hits[2] <= hits[0] || hits[2] <= hits[1] {
		t.Fatal("按需路由须优于两种基线")
	}
}

type searchFunc func(context.Context, string) rag.Result

func (f searchFunc) Search(ctx context.Context, query string) rag.Result { return f(ctx, query) }

type modelFunc func(context.Context, string, []provider.Message, func(string)) error

func (f modelFunc) Stream(ctx context.Context, system string, chat []provider.Message, emit func(string)) error {
	return f(ctx, system, chat, emit)
}

func TestWorkflowStreamsOneGeneration(t *testing.T) {
	var calls int
	var events []string
	a := Agent{
		Retrieval: searchFunc(func(_ context.Context, query string) rag.Result {
			if !strings.Contains(query, "山怎么用") {
				t.Fatal(query)
			}
			return rag.Result{Mode: "关键词", Chunks: []rag.Chunk{
				{Title: "山", URL: "https://example.com", Text: "二技能"},
				{Title: "山", URL: "https://example.com", Text: "横扫架势"},
			}}
		}),
		Model: modelFunc(func(_ context.Context, system string, messages []provider.Message, emit func(string)) error {
			calls++
			if !strings.Contains(system, "[1] 山\n横扫架势") || strings.Contains(system, "[2]") || len(messages) != 3 {
				t.Fatalf("context: %s, history: %+v", system, messages)
			}
			emit("横扫")
			emit("架势")
			return nil
		}),
	}
	history := []session.Message{
		{Role: "user", Content: "山怎么用"},
		{Role: "assistant", Content: "较低的部署费用适合开局"},
		{Role: "assistant", Content: "中断输出", Status: "cancelled"},
	}
	err := a.Answer(t.Context(), history, "那二技能呢",
		func(sources []session.Source, _ rag.Result, _ int) {
			if len(sources) != 1 {
				t.Fatal(sources)
			}
			events = append(events, "sources")
		}, func(delta string) { events = append(events, delta) })
	if err != nil || calls != 1 || strings.Join(events, "|") != "sources|横扫|架势" {
		t.Fatalf("calls=%d, events=%v, err=%v", calls, events, err)
	}
}
