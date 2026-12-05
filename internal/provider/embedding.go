package provider

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
)

type Embedder struct{ Endpoint }

func (e Embedder) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	var values [][]float64
	switch e.Provider {
	case "ollama":
		var res struct{ Embeddings [][]float64 }
		err := call(ctx, e.Endpoint, http.MethodPost, "/embed", map[string]any{"model": e.Model, "input": texts}, &res)
		if err != nil {
			return nil, err
		}
		values = res.Embeddings
	case "gemini":
		model := strings.TrimPrefix(e.Model, "models/")
		input := make([]map[string]any, 0, len(texts))
		for _, text := range texts {
			input = append(input, map[string]any{"model": "models/" + model, "content": geminiContent{Parts: []geminiPart{{Text: text}}}})
		}
		var res struct{ Embeddings []struct{ Values []float64 } }
		err := call(ctx, e.Endpoint, http.MethodPost, "/models/"+url.PathEscape(model)+":batchEmbedContents", map[string]any{"requests": input}, &res)
		if err != nil {
			return nil, err
		}
		for _, item := range res.Embeddings {
			values = append(values, item.Values)
		}
	default:
		var res struct {
			Data []struct {
				Index     *int
				Embedding []float64
			}
		}
		err := call(ctx, e.Endpoint, http.MethodPost, "/embeddings", map[string]any{"model": e.Model, "input": texts}, &res)
		if err != nil {
			return nil, err
		}
		if len(res.Data) != len(texts) {
			return nil, fmt.Errorf("嵌入服务返回的向量数量与输入不符")
		}
		values = make([][]float64, len(texts))
		for pos, item := range res.Data {
			index := pos
			if item.Index != nil {
				index = *item.Index
			}
			if index < 0 || index >= len(values) || values[index] != nil {
				return nil, fmt.Errorf("嵌入服务返回了无效的向量序号")
			}
			values[index] = item.Embedding
		}
	}
	if err := ValidateVectors(values, len(texts)); err != nil {
		return nil, err
	}
	return values, nil
}

func ValidateVectors(values [][]float64, count int) error {
	if len(values) != count || len(values) == 0 || len(values[0]) == 0 {
		return fmt.Errorf("嵌入服务返回的向量数量或维度与输入不符")
	}
	for _, vector := range values {
		if len(vector) != len(values[0]) {
			return fmt.Errorf("嵌入服务返回了不一致的向量维度")
		}
		var squaredNorm float64
		for _, value := range vector {
			squaredNorm += value * value
		}
		if squaredNorm == 0 || math.IsNaN(squaredNorm) || math.IsInf(squaredNorm, 0) {
			return fmt.Errorf("嵌入服务返回了无效向量")
		}
	}
	return nil
}
