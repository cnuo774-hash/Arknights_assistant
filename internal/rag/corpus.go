package rag

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Article struct {
	Title    string
	URL      string
	Keywords string
	Body     string
}

type Chunk struct {
	ID       string
	Title    string
	URL      string
	Keywords string
	Text     string
}

func (c Chunk) Context() string {
	return c.Title + "\n" + c.Keywords + "\n" + c.Text
}

func Load(fsys fs.FS) ([]Article, error) {
	files, err := fs.Glob(fsys, "*.txt")
	if err != nil {
		return nil, err
	}
	var articles []Article
	titles := map[string]bool{}
	for _, file := range files {
		payload, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(payload) {
			return nil, fmt.Errorf("%s 不是 UTF-8 文本", filepath.Base(file))
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(payload), "\ufeff"), "\r\n", "\n")
		for _, entry := range strings.Split("\n"+text, "\n# ")[1:] {
			lines := strings.SplitN(strings.TrimSpace(entry), "\n", 4)
			if len(lines) != 4 {
				return nil, fmt.Errorf("%s 有空词条或缺失元数据", file)
			}
			title := strings.TrimSpace(lines[0])
			rawURL, hasSource := strings.CutPrefix(lines[1], "来源 ")
			keywords, hasKeywords := strings.CutPrefix(lines[2], "关键词 ")
			source, sourceErr := url.Parse(rawURL)
			if title == "" || titles[title] || !hasSource || sourceErr != nil ||
				source.Scheme != "https" || source.Host == "" || source.User != nil ||
				!hasKeywords || strings.TrimSpace(lines[3]) == "" {
				return nil, fmt.Errorf("%s 的词条 %q 标题重复或元数据无效", file, title)
			}
			titles[title] = true
			source.RawPath = ""
			articles = append(articles, Article{title, source.String(), keywords, strings.TrimSpace(lines[3])})
		}
	}
	if len(articles) == 0 {
		return nil, fmt.Errorf("缺少内置知识库条目")
	}
	return articles, nil
}

func newChunk(article Article, text string) Chunk {
	sum := sha256.Sum256([]byte(article.Title + "\x00" + text))
	id := fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
	return Chunk{ID: id, Title: article.Title, URL: article.URL, Keywords: article.Keywords, Text: text}
}
