package rag

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxRunes = 280

var (
	paragraphBreak = regexp.MustCompile(`\n[ \t]*\n+|\n[ \t]*#{2,6}[ \t]+`)
	sentences      = regexp.MustCompile(`[^。！？；\n]+[。！？；]*|[。！？；]+`)
)

// Split keeps small operator records intact. A blank line or subheading starts
// an independent passage. Only adjacent chunks in the same paragraph overlap.
func Split(articles []Article) []Chunk {
	var chunks []Chunk
	for _, article := range articles {
		body := strings.ReplaceAll(article.Body, "\r\n", "\n")
		for _, paragraph := range paragraphBreak.Split(body, -1) {
			for _, text := range passages(strings.TrimSpace(paragraph)) {
				chunks = append(chunks, newChunk(article, text))
			}
		}
	}
	return chunks
}

func passages(paragraph string) []string {
	if paragraph == "" {
		return nil
	}
	if utf8.RuneCountInString(paragraph) <= maxRunes {
		return []string{paragraph}
	}
	var result, parts []string
	size := 0
	for _, sentence := range sentences.FindAllString(paragraph, -1) {
		rest := []rune(strings.TrimSpace(sentence))
		for len(rest) > 0 {
			end := min(len(rest), maxRunes)
			if len(rest) > maxRunes {
				// Prefer a nearby clause boundary for very long sentences.
				for i := maxRunes - 1; i >= maxRunes*3/4; i-- {
					if strings.ContainsRune("，、：, ", rest[i]) {
						end = i + 1
						break
					}
				}
			}
			if size > 0 && size+1+end > maxRunes {
				result = append(result, strings.Join(parts, "\n"))
				last := parts[len(parts)-1]
				n := utf8.RuneCountInString(last)
				if len(parts) > 1 && n <= 48 && n+1+end <= maxRunes {
					parts, size = []string{last}, n
				} else {
					parts, size = nil, 0
				}
			}
			if size > 0 {
				size++
			}
			parts = append(parts, string(rest[:end]))
			size += end
			rest = rest[end:]
		}
	}
	if size > 0 {
		result = append(result, strings.Join(parts, "\n"))
	}
	return result
}
