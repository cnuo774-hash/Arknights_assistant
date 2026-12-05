package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type VectorPoint struct {
	ID     string
	Values []float64
}

type VectorDB struct {
	Endpoint
	Scope    string
	chromaID string
}

func (v *VectorDB) collection() string {
	prefix := v.Model
	if prefix == "" {
		prefix = "arkrag"
	}
	return url.PathEscape(prefix + "_" + v.Scope)
}

func (v *VectorDB) Prepare(ctx context.Context, size int) error {
	if v.Provider == "chroma" {
		var result struct {
			ID        string
			Dimension int
		}
		config := map[string]any{
			"name": "arkrag-" + v.Scope, "get_or_create": true,
			"configuration": map[string]any{"hnsw": map[string]string{"space": "cosine"}},
		}
		if err := call(ctx, v.Endpoint, http.MethodPost, "/collections", config, &result); err != nil {
			return err
		}
		if result.ID == "" || (result.Dimension != 0 && result.Dimension != size) {
			return fmt.Errorf("Chroma 返回的集合或向量维度无效")
		}
		v.chromaID = url.PathEscape(result.ID)
		return nil
	}
	if v.Provider != "qdrant" {
		return nil
	}
	path := "/collections/" + v.collection()
	var result struct {
		Result struct {
			Config struct {
				Params struct {
					Vectors struct{ Size int }
				}
			}
		}
	}
	err := call(ctx, v.Endpoint, http.MethodGet, path, nil, &result)
	if err == nil {
		if result.Result.Config.Params.Vectors.Size != size {
			return fmt.Errorf("Qdrant 集合的向量维度不符")
		}
		return nil
	}
	if !errors.Is(err, statusError(http.StatusNotFound)) {
		return err
	}
	config := map[string]any{"vectors": map[string]any{"size": size, "distance": "Cosine"}}
	err = call(ctx, v.Endpoint, http.MethodPut, path, config, nil)
	if errors.Is(err, statusError(http.StatusConflict)) {
		if err := call(ctx, v.Endpoint, http.MethodGet, path, nil, &result); err != nil {
			return err
		}
		if result.Result.Config.Params.Vectors.Size != size {
			return fmt.Errorf("Qdrant 集合的向量维度不符")
		}
		return nil
	}
	return err
}

func (v *VectorDB) Upsert(ctx context.Context, points []VectorPoint) error {
	if v.Provider == "chroma" {
		ids, embeddings := make([]string, len(points)), make([][]float64, len(points))
		for i, point := range points {
			ids[i], embeddings[i] = point.ID, point.Values
		}
		return call(ctx, v.Endpoint, http.MethodPost, "/collections/"+v.chromaID+"/upsert",
			map[string]any{"ids": ids, "embeddings": embeddings}, nil)
	}
	if v.Provider == "qdrant" {
		rows := make([]map[string]any, 0, len(points))
		for _, point := range points {
			rows = append(rows, map[string]any{"id": point.ID, "vector": point.Values})
		}
		return call(ctx, v.Endpoint, http.MethodPut, "/collections/"+v.collection()+"/points?wait=true",
			map[string]any{"points": rows}, nil)
	}
	rows := make([]map[string]any, 0, len(points))
	for _, point := range points {
		rows = append(rows, map[string]any{"id": point.ID, "values": point.Values})
	}
	return call(ctx, v.Endpoint, http.MethodPost, "/vectors/upsert", map[string]any{"namespace": v.Scope, "vectors": rows}, nil)
}

func (v *VectorDB) Search(ctx context.Context, embedding []float64, limit int) ([]string, error) {
	if v.Provider == "chroma" {
		var result struct{ IDs [][]string }
		err := call(ctx, v.Endpoint, http.MethodPost, "/collections/"+v.chromaID+"/query",
			map[string]any{"query_embeddings": [][]float64{embedding}, "n_results": limit, "include": []string{}}, &result)
		if err != nil || len(result.IDs) == 0 {
			return nil, err
		}
		return result.IDs[0], nil
	}
	type match struct{ ID string }
	var matches []match
	if v.Provider == "qdrant" {
		var result struct{ Result struct{ Points []match } }
		err := call(ctx, v.Endpoint, http.MethodPost, "/collections/"+v.collection()+"/points/query",
			map[string]any{"query": embedding, "limit": limit}, &result)
		if err != nil {
			return nil, err
		}
		matches = result.Result.Points
	} else {
		var result struct{ Matches []match }
		err := call(ctx, v.Endpoint, http.MethodPost, "/query",
			map[string]any{"namespace": v.Scope, "vector": embedding, "topK": limit}, &result)
		if err != nil {
			return nil, err
		}
		matches = result.Matches
	}
	ids := make([]string, len(matches))
	for i, hit := range matches {
		ids[i] = strings.ToLower(hit.ID)
	}
	return ids, nil
}

// AwaitVisibility accounts for Pinecone's eventually consistent query endpoint.
func (v *VectorDB) AwaitVisibility(ctx context.Context, first VectorPoint) error {
	if v.Provider != "pinecone" {
		return nil
	}
	for range 6 {
		ids, err := v.Search(ctx, first.Values, 1)
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return fmt.Errorf("Pinecone 尚未返回索引结果")
}
