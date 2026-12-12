package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var professions = map[string]string{
	"CASTER": "术师", "MEDIC": "医疗", "PIONEER": "先锋", "SNIPER": "狙击",
	"SPECIAL": "特种", "SUPPORT": "辅助", "TANK": "重装", "WARRIOR": "近卫",
}

type character struct {
	Name, Appellation, Rarity, Profession, SubProfessionID string
	IsNotObtainable                                        *bool
	Phases                                                 []struct {
		AttributesKeyFrames []struct {
			Data struct{ Cost, BlockCnt *int }
		}
	}
	Skills  []struct{ SkillID string }
	Talents []struct{ Candidates []struct{ Name string } }
}

type skill struct {
	Levels []struct {
		Name, SkillType string
		SPData          struct {
			// Passive skills may have an integer enum instead of a string.
			SPType         json.RawMessage
			SPCost, InitSP *int
		}
	}
}

type branches struct {
	SubProfDict map[string]struct{ SubProfessionName string }
}

// Extract only typed game facts. Never ingest markup, descriptions or arbitrary
// links from the remote tables into an article or its source URL.
func buildOperators(characters map[string]character, skills map[string]skill, classes branches) (string, error) {
	var entries []string
	for code, c := range characters {
		if !strings.HasPrefix(code, "char_") {
			continue
		}
		if c.IsNotObtainable == nil {
			return "", fmt.Errorf("干员 %s 缺失可获取标记", code)
		}
		if *c.IsNotObtainable {
			continue
		}
		branch := classes.SubProfDict[c.SubProfessionID].SubProfessionName
		entry, err := c.article(branch, skills)
		if err != nil {
			return "", fmt.Errorf("干员 %s 的数据不完整：%w", code, err)
		}
		entries = append(entries, entry)
	}
	slices.Sort(entries)
	return strings.Join(entries, "\n\n") + "\n", nil
}

func validLabel(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 80 &&
		!strings.ContainsAny(s, "<>{}\uFFFD\u2028\u2029") && !strings.ContainsFunc(s, unicode.IsControl)
}

func (c character) article(branch string, skills map[string]skill) (string, error) {
	profession := professions[c.Profession]
	star, err := strconv.Atoi(strings.TrimPrefix(c.Rarity, "TIER_"))
	if err != nil || star < 1 || star > 6 || profession == "" || !validLabel(c.Name) || !validLabel(c.Appellation) || !validLabel(branch) {
		return "", errors.New("名称、职业、分支或星级无效")
	}
	if len(c.Phases) != min(3, max(star-1, 1)) || len(c.Skills) < max(0, min(2, star-2)) || len(c.Skills) > 3 {
		return "", errors.New("精英阶段或技能数异常")
	}
	page := c.Name
	if c.Name == "阿米娅" {
		page = "Amiya"
	}
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n来源 https://prts.wiki/w/%s\n关键词 %s %s %d星\n", c.Name, url.PathEscape(page), c.Appellation, profession, star)
	fmt.Fprintf(&text, "%s（%s）是%d星%s干员，分支为%s。", c.Name, c.Appellation, star, profession, branch)
	var costs, blocks []string
	for _, phase := range c.Phases {
		if len(phase.AttributesKeyFrames) == 0 {
			return "", errors.New("缺失属性")
		}
		stats := phase.AttributesKeyFrames[0].Data
		if stats.Cost == nil || *stats.Cost <= 0 || *stats.Cost > 99 || stats.BlockCnt == nil || *stats.BlockCnt < 0 || *stats.BlockCnt > 9 {
			return "", errors.New("部署费用或阻挡数无效")
		}
		costs = append(costs, strconv.Itoa(*stats.Cost))
		blocks = append(blocks, strconv.Itoa(*stats.BlockCnt))
	}
	stages := []string{"0", "0/1", "0/1/2"}[len(c.Phases)-1]
	fmt.Fprintf(&text, "\n精英%s 基础部署费%s，面板阻挡%s。", stages, strings.Join(costs, "/"), strings.Join(blocks, "/"))
	for pos, ref := range c.Skills {
		line, err := skills[ref.SkillID].summary(pos + 1)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&text, "\n%s", line)
	}
	var names []string
	for _, talent := range c.Talents {
		if len(talent.Candidates) == 0 {
			continue
		}
		name := talent.Candidates[len(talent.Candidates)-1].Name
		if name == "" || name == "？？？" || slices.Contains(names, name) {
			continue
		}
		if !validLabel(name) {
			return "", errors.New("天赋名称无效")
		}
		names = append(names, name)
	}
	if c.Name == "12F" && slices.Contains(names, "闪避率提升") {
		text.WriteString("\n12F 无主动技能，天赋「闪避率提升」提供物理闪避。")
	} else if len(names) > 0 {
		fmt.Fprintf(&text, "\n天赋：%s。", strings.Join(names, "、"))
	}
	return text.String(), nil
}

func (s skill) summary(number int) (string, error) {
	rank := map[int]string{7: "7级", 10: "专三"}[len(s.Levels)]
	if rank == "" {
		return "", errors.New("技能等级数据缺失")
	}
	level := s.Levels[len(s.Levels)-1]
	if !validLabel(level.Name) {
		return "", errors.New("技能名称无效")
	}
	label := fmt.Sprintf("%d技能「%s」%s", number, level.Name, rank)
	if level.SkillType == "PASSIVE" {
		return label + "，被动。", nil
	}
	trigger := map[string]string{"MANUAL": "手动开启", "AUTO": "自动开启"}[level.SkillType]
	var kind string
	sp := level.SPData
	if err := json.Unmarshal(sp.SPType, &kind); err != nil {
		return "", errors.New("技能回复方式无效")
	}
	recovery := map[string]string{
		"INCREASE_WITH_TIME": "自动回复", "INCREASE_WHEN_ATTACK": "攻击回复", "INCREASE_WHEN_TAKEN_DAMAGE": "受击回复",
	}[kind]
	if trigger == "" || recovery == "" || sp.InitSP == nil || *sp.InitSP < 0 || sp.SPCost == nil || *sp.SPCost <= 0 {
		return "", errors.New("技能触发条件或技力无效")
	}
	return fmt.Sprintf("%s，%s，%s，初始%d/消耗%d技力。", label, recovery, trigger, *sp.InitSP, *sp.SPCost), nil
}
