package rag

import (
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type posting struct {
	doc  int
	freq int
}

type Index struct {
	chunks  []Chunk
	terms   map[string][]posting
	lengths []int
	average float64
}

func NewIndex(chunks []Chunk) *Index {
	index := &Index{chunks: chunks, terms: map[string][]posting{}}
	for id, chunk := range chunks {
		terms := tokenize(chunk.Context() + " " + chunk.Title)
		index.lengths = append(index.lengths, len(terms))
		index.average += float64(len(terms))
		freq := map[string]int{}
		for _, token := range terms {
			freq[token]++
		}
		for term, count := range freq {
			index.terms[term] = append(index.terms[term], posting{id, count})
		}
	}
	if len(chunks) != 0 {
		index.average /= float64(len(chunks))
	}
	return index
}

func tokenize(text string) []string {
	var terms []string
	var prev rune
	var word strings.Builder
	flush := func() {
		if word.Len() == 0 {
			return
		}
		token := word.String()
		terms = append(terms, token)
		if strings.Contains(token, "-") {
			terms = append(terms, strings.ReplaceAll(token, "-", ""))
		}
		word.Reset()
	}
	for _, r := range strings.ToLower(strings.ReplaceAll(text, "－", "-")) {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			terms = append(terms, string(r))
			if prev != 0 {
				terms = append(terms, string([]rune{prev, r}))
			}
			prev = r
		case unicode.IsLetter(r) || unicode.IsNumber(r) || (r == '-' && word.Len() > 0):
			word.WriteRune(r)
			prev = 0
		default:
			flush()
			prev = 0
		}
	}
	flush()
	return terms
}

type scored struct {
	Doc   int
	Score float64
}

func (i *Index) rank(query string) []scored {
	const k1, b = 1.2, 0.66
	n := float64(len(i.chunks))
	scores, seen := map[int]float64{}, map[string]bool{}
	evidence := map[int]float64{}
	for _, token := range tokenize(query) {
		if seen[token] {
			continue
		}
		seen[token] = true
		docs := i.terms[token]
		idf := math.Log1p((n - float64(len(docs)) + 0.5) / (float64(len(docs)) + 0.5))
		weight := 1.0
		if utf8.RuneCountInString(token) == 1 {
			weight = 0.12
		}
		for _, hit := range docs {
			tf := float64(hit.freq)
			normal := k1 * (1 - b + b*float64(i.lengths[hit.doc])/i.average)
			scores[hit.doc] += weight * idf * tf * (k1 + 1) / (tf + normal)
			evidence[hit.doc] += weight
		}
	}
	for pos, score := range scores {
		title, _, _ := strings.Cut(i.chunks[pos].Title, "：")
		title = strings.ToLower(title)
		queryLower := strings.ToLower(query)
		length := utf8.RuneCountInString(title)
		if title != "" && ((length > 1 && strings.Contains(queryLower, title)) ||
			(length == 1 && evidence[pos] >= 0.24 &&
				(queryLower == title || strings.HasPrefix(queryLower, title) || strings.Contains(queryLower, "干员"+title)))) {
			scores[pos] = score + 3
		}
		if evidence[pos] < 0.95 && scores[pos] < 3 {
			delete(scores, pos)
		}
	}
	return sorted(scores)
}

func sorted(scores map[int]float64) []scored {
	var ranked []scored
	for doc, score := range scores {
		ranked = append(ranked, scored{doc, score})
	}
	sort.Slice(ranked, func(a, b int) bool {
		if ranked[a].Score == ranked[b].Score {
			return ranked[a].Doc < ranked[b].Doc
		}
		return ranked[a].Score > ranked[b].Score
	})
	return ranked
}
