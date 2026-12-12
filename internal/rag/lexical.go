package rag

import (
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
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
	// Entries for the same subject share a title prefix. Alternate forms may
	// contain the entire name of the original operator, in both languages.
	names     map[rune][]string
	subjects  map[string]string
	bySubject map[string][]int
}

func NewIndex(chunks []Chunk) *Index {
	index := &Index{
		chunks: chunks, terms: map[string][]posting{},
		names: map[rune][]string{}, subjects: map[string]string{}, bySubject: map[string][]int{},
	}
	for id, chunk := range chunks {
		if chunk.Title != "" {
			title, _, _ := strings.Cut(chunk.Title, "：")
			subject := normalize(title)
			index.bySubject[subject] = append(index.bySubject[subject], id)
			index.addName(subject, subject)
			// Operator profiles begin with "姓名（English name）是...".
			if rest, ok := strings.CutPrefix(chunk.Text, title+"（"); ok {
				if alias, _, found := strings.Cut(rest, "）是"); found {
					index.addName(normalize(alias), subject)
				}
			}
		}
		terms := tokenize(normalize(chunk.Context() + " " + chunk.Title))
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
	for _, names := range index.names {
		sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	}
	if len(chunks) != 0 {
		index.average /= float64(len(chunks))
	}
	return index
}

func normalize(text string) string {
	return strings.ToLower(norm.NFKC.String(text))
}

func (i *Index) addName(name, subject string) {
	if name == "" || i.subjects[name] != "" {
		return
	}
	first, _ := utf8.DecodeRuneInString(name)
	i.names[first] = append(i.names[first], name)
	i.subjects[name] = subject
	if strings.Contains(name, "-") {
		i.addName(strings.ReplaceAll(name, "-", ""), subject)
	}
}

func (i *Index) mentions(query string) map[int]bool {
	found := map[int]bool{}
	end := 0
	for start, first := range query {
		if start < end {
			continue
		}
		for _, name := range i.names[first] {
			if !strings.HasPrefix(query[start:], name) {
				continue
			}
			before, after := query[:start], query[start+len(name):]
			left, _ := utf8.DecodeLastRuneInString(before)
			right, _ := utf8.DecodeRuneInString(after)
			last, _ := utf8.DecodeLastRuneInString(name)
			if isWordPart(first) && isWordPart(left) || isWordPart(last) && isWordPart(right) {
				continue
			}
			if first == last && utf8.RuneCountInString(name) == 1 && unicode.Is(unicode.Han, first) && !singleName(before, after, left, right) {
				continue
			}
			for _, id := range i.bySubject[i.subjects[name]] {
				found[id] = true
			}
			end = start + len(name)
			break
		}
	}
	return found
}

func isWordPart(r rune) bool {
	return !unicode.Is(unicode.Han, r) && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_')
}

// A single Han character also occurs inside ordinary words. Require boundaries
// or a grammatical cue on both sides, e.g. 练山吗 versus 今年 and 山区.
func singleName(before, after string, left, right rune) bool {
	if unicode.Is(unicode.Han, left) && !strings.ContainsRune("练养换抽用给带和与或及比跟选看", left) &&
		!strings.HasSuffix(before, "干员") && !strings.HasSuffix(before, "请问") {
		return false
	}
	if !unicode.Is(unicode.Han, right) || strings.ContainsRune("的呀呢啊吗是几和与或及比跟", right) {
		return true
	}
	for _, cue := range []string{"推荐", "怎么", "值不值", "值得", "能不能", "可以", "适合", "技能", "一技", "二技", "三技", "专精", "星级", "职业", "部署", "阻挡", "练度", "需要", "有什么", "用哪", "带哪", "哪个", "怎么样", "多少", "要不要", "精二", "天赋", "属性"} {
		if strings.HasPrefix(after, cue) {
			return true
		}
	}
	return false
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
	for _, r := range text {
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
	query = normalize(query)
	named := i.mentions(query)
	scores, seen := map[int]float64{}, map[string]bool{}
	specific := map[int]bool{}
	for _, token := range tokenize(query) {
		// Bigrams crossing a possessive particle (e.g. “的技”) can
		// spuriously identify a rare skill from a completely generic query.
		if seen[token] || strings.ContainsRune(token, '的') {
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
			if weight == 1 && (len(docs) < 4 || idf >= 0.5) {
				specific[hit.doc] = true
			}
		}
	}
	for id := range scores {
		if !specific[id] && !named[id] {
			delete(scores, id)
		}
	}
	for id := range named {
		// Keep shorter names competitive in comparisons with long proper names.
		scores[id] += 16
	}
	return sorted(scores)
}

func sorted(scores map[int]float64) []scored {
	ranked := make([]scored, 0, len(scores))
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

// Use lexical score margins as well as rank. An equally ranked weak match
// should not crowd out an exact subject or fill the prompt with generic hits.
func fuse(lexical, dense []scored) []scored {
	if len(lexical) == 0 {
		return dense[:min(2, len(dense))]
	}
	if len(dense) == 0 {
		return lexical
	}
	scores := map[int]float64{}
	for rank, hit := range lexical[:min(len(lexical), 15)] {
		scores[hit.Doc] = (hit.Score / lexical[0].Score) * 3 / float64(rank+12)
	}
	for rank, hit := range dense[:min(len(dense), 15)] {
		scores[hit.Doc] += 1 / float64(rank+12)
	}
	return sorted(scores)
}

func (i *Index) selectChunks(ranked []scored) []Chunk {
	var selected []Chunk
	seen := map[string]bool{}
	perSource := map[string]int{}
	for _, hit := range ranked {
		if hit.Score < ranked[0].Score*0.38 {
			break
		}
		chunk := i.chunks[hit.Doc]
		if seen[chunk.Text] || perSource[chunk.URL] >= 2 {
			continue
		}
		selected = append(selected, chunk)
		seen[chunk.Text] = true
		perSource[chunk.URL]++
		if len(selected) == 5 {
			break
		}
	}
	return selected
}
