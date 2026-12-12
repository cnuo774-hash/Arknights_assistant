package rag

import (
	"strings"
	"testing"

	"github.com/cnuo774-hash/Arknights_assistant/data"
)

func TestEntityRetrieval(t *testing.T) {
	articles, err := Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	index := NewIndex(Split(articles))
	samples := []struct{ query, topic string }{
		{"山", "山"}, {"阿", "阿"}, {"令", "令"}, {"W", "W"},
		{"请问年是几星？", "年"}, {"新手要养山吗？", "山"},
		{"陈的一技能叫什么？", "陈"}, {"空的技能", "空"},
		{"红豆的技能", "红豆"}, {"远山二技能", "远山"},
		{"耀骑士临光的职业", "耀骑士临光"}, {"缄默德克萨斯专精三技能", "缄默德克萨斯"},
		{"凛御银灰是先锋吗", "凛御银灰"}, {"梅尔是什么职业", "梅尔"},
		{"SilverAsh the Reignfrost 的职业？", "凛御银灰"},
		{"LANCET-2 资料", "Lancet-2"}, {"Castle3几星", "Castle-3"},
		{"战术演习 LS－6", "LS-6"}, {"ce6", "CE-6"}, {"ＣＥ－６有啥", "CE-6"},
	}
	var hits int
	for _, sample := range samples {
		got := index.selectChunks(index.rank(sample.query))
		if len(got) == 0 || strings.SplitN(got[0].Title, "：", 2)[0] != sample.topic {
			var names []string
			for _, c := range got {
				names = append(names, c.Title)
			}
			t.Errorf("%q want %q first, got %v", sample.query, sample.topic, names)
		} else {
			hits++
		}
	}
	t.Logf("实体首位命中 %d/%d", hits, len(samples))
}

func TestUnrelatedQueries(t *testing.T) {
	articles, err := Load(data.Files)
	if err != nil {
		t.Fatal(err)
	}
	index := NewIndex(Split(articles))
	for _, query := range []string{"", "  ！", "今天天气如何？", "WhatsApp", "今年几月？", "山区旅游天气怎么样？", "珍珠奶茶怎么做", "UNKNOWN_OPERATOR 的技能"} {
		got := index.selectChunks(index.rank(query))
		if len(got) > 0 {
			t.Errorf("%q got %q", query, got[0].Title)
		}
	}
}

func TestParagraphAndClauseBoundaries(t *testing.T) {
	article := Article{Title: "甲", Body: "前言。\r\n\r\n第一段。\r\n## 技能\r\n" + strings.Repeat("一", 230) + "，" + strings.Repeat("二", 100) + "。"}
	got := Split([]Article{article})
	if len(got) != 4 || got[0].Text != "前言。" || got[1].Text != "第一段。" || !strings.HasSuffix(got[2].Text, "，") || strings.Contains(got[3].Text, "一") {
		t.Fatalf("invalid boundary: %+v", got)
	}
	if !strings.HasPrefix(got[2].Text, "技能\n") || strings.Contains(got[3].Text, "技能") {
		t.Fatal("long clauses should not be repeated")
	}
	overlap := passages(strings.Repeat("甲", 220) + "。短句。" + strings.Repeat("乙", 100) + "。")
	if len(overlap) != 2 || !strings.HasPrefix(overlap[1], "短句。\n") {
		t.Fatal("lost short contextual overlap")
	}
}
