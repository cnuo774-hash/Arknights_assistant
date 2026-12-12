package rag

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

// v2 stored a positional array with no text IDs. This immutable migration
// manifest is gzip -n of json.Marshal(ordered SemanticText() strings) from
// 047ee66. Never regenerate it when updating the live corpus.
//
//go:embed v2-inputs.json.gz
var v2Manifest []byte

var v2Inputs, v2Known = loadV2()

func loadV2() ([]string, map[string]bool) {
	var inputs []string
	r, err := gzip.NewReader(bytes.NewReader(v2Manifest))
	if err != nil {
		return nil, nil
	}
	defer r.Close()
	if err := json.NewDecoder(r).Decode(&inputs); err != nil {
		return nil, nil
	}
	known := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		known[input] = true
	}
	return inputs, known
}

var skillLabel = regexp.MustCompile(`(?m)^([1-3]技能「[^\n]+?」)(专三|7级)`)

// Embed a stable identity and skill list. Changes to numeric stats and talents
// still update the lexical index and evidence without re-embedding the profile.
func (c Chunk) SemanticText() string {
	if c.Title == "" {
		return c.Text
	}
	first, detail, _ := strings.Cut(c.Text, "\n")
	if !strings.HasPrefix(first, c.Title+"（") || !strings.HasPrefix(detail, "精英0") {
		return c.summary(c.Text)
	}
	var labels []string
	for _, match := range skillLabel.FindAllStringSubmatch(detail, -1) {
		labels = append(labels, match[1])
	}
	var extra string
	if len(labels) > 0 {
		extra = "\n技能顺序为" + strings.Join(labels, "、") + "。"
	}
	if c.Title == "12F" {
		if _, note, ok := strings.Cut(detail, "\n"); ok {
			extra = "\n" + note
		}
	}
	// Some v2 profiles did not include a branch. Keep their exact projection
	// only if the operator identity and all skill names are still unchanged.
	if core, _, ok := strings.Cut(first, "，分支为"); ok {
		if short := c.summary(core + "。" + extra); v2Known[short] {
			return short
		}
	}
	return c.summary(first + extra)
}

func (c Chunk) summary(text string) string {
	// v2 joined sentence units with line breaks, including skill punctuation.
	return c.Title + "。 " + strings.Join(sentences.FindAllString(text, -1), "\n")
}
