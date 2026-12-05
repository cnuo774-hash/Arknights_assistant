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
	query, answer string
}

var questions = []evalCase{
	{"12F是几星？", "2星术师"}, {"阿兰娜是六星吗", "5星辅助|五星辅助"},
	{"山推荐专精哪个技能？", "多数单守场景的优先专精"},
	{"黄昏适合怎么用？", "大量法术伤害"},
	{"哪个术师阿米娅技能打真实伤害", "「奇美拉」在技能期间造成真实伤害"},
	{"棘刺要开几次技能才能永续？", "第二次开启"},
	{"公开招募看到高级资深干员应该拉几小时？", "九小时"},
	{"LS6能刷什么？", "适合补充干员升级经验"},
	{"缺龙门币去刷什么关", "实验原件押运"},
	{"桃金娘开技能为什么漏怪？", "阻挡数变为零"},
	{"沉默可以处理自爆源石虫吗", "可被沉默的自爆源石虫"},
	{"银灰怎么对付隐匿敌人？", "失去隐匿"},
	{"玛恩纳没开技能的时候挡得住人吗？", "在技能未开启时不阻挡"},
	{"我被群体法伤打崩了，夜莺怎么救场", "提供法术抗性"},
	{"塞雷娅哪个技能给术师增伤", "受到的法术伤害"},
	{"用阿兰娜的道具给物理队打高防有没有用", "无视目标的一部分防御"},
	{"煌的暖机二技能开了以后有什么效果", "扩大攻击范围"},
	{"肉鸽的希望应该先用来招哪些人", "低星干员补阻挡"},
	{"萨米的板子是干什么用的", "密文板可以用来影响后续节点"},
	{"Mountain是近卫吗？", "是6星近卫干员"},
	{"哪一关刷经验卡？", "适合补充干员升级经验"},
	{"加钱加人口的旗手开技能不拦敌人？", "阻挡数变为零"},
	{"Thorns 第三个技能叫什么？", "3技能「至高之术」"},
	{"打 JT8-2 需要带谁？", "JT8-2 对队伍中精英二阿米娅"},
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
	current := measure(t, "section-460 + BM25", newIndex, nil, nil)
	if current.hits < baseline.hits {
		t.Fatal("结构分块的离线召回退化")
	}

	embedBin := os.Getenv("ARK_EVAL_EMBED_BIN")
	if embedBin == "" {
		return
	}
	queries := make([]string, 0, len(questions))
	for _, question := range questions {
		queries = append(queries, question.query)
	}
	queryVectors := appleVectors(t, embedBin, queries)
	for _, variant := range []struct {
		name  string
		index *Index
	}{
		{"fixed-1000/100", oldIndex}, {"section-460", newIndex},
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
	var stats metrics
	var misses, lower []string
	var runes int
	for n, sample := range questions {
		lexical := index.rank(sample.query)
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
			for _, phrase := range strings.Split(sample.answer, "|") {
				if strings.Contains(c.Text, phrase) {
					return true
				}
			}
			return false
		})
		if position >= 0 {
			stats.hits++
			if position > 0 {
				lower = append(lower, fmt.Sprintf("%d:%s", position+1, sample.query))
			}
			stats.reciprocal += 1 / float64(position+1)
		} else {
			misses = append(misses, sample.query)
		}
	}
	t.Logf("%s · Hit@5 %d/%d · MRR@5 %.3f · 平均上下文 %d 字符 · 非首位 %v · misses %v", name, stats.hits, len(questions), stats.reciprocal/float64(len(questions)), runes/len(questions), lower, misses)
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
		if !strings.Contains(c.Context(), "别名"+want) || strings.Contains(c.Text, other) || len([]rune(c.Text)) > 460 {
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
