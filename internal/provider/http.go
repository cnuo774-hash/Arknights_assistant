package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

var client = &http.Client{
	Timeout: 100 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type statusError int

func (s statusError) Error() string { return fmt.Sprintf("服务返回 HTTP %d", s) }

func request(ctx context.Context, cfg Endpoint, method, path string, input any) (*http.Response, error) {
	var body io.Reader
	if input != nil {
		payload, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.URL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch cfg.Provider {
	case "anthropic":
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", cfg.APIKey)
	case "gemini":
		req.Header.Set("x-goog-api-key", cfg.APIKey)
	case "chroma":
		if cfg.APIKey != "" {
			req.Header.Set("x-chroma-token", cfg.APIKey)
		}
	case "qdrant", "pinecone":
		if cfg.APIKey != "" {
			req.Header.Set("api-key", cfg.APIKey)
		}
		if cfg.Provider == "pinecone" {
			req.Header.Set("X-Pinecone-Api-Version", "2025-10")
		}
	default:
		if cfg.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		// Transport errors can include the request URL. Keep provider request details local.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("无法连接 %s 服务：%w", cfg.Provider, unwrapTransport(err))
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		return nil, statusError(res.StatusCode)
	}
	return res, nil
}

func unwrapTransport(err error) error {
	if wrapped, ok := err.(interface{ Unwrap() error }); ok && wrapped.Unwrap() != nil {
		return wrapped.Unwrap()
	}
	return err
}

func call(ctx context.Context, cfg Endpoint, method, path string, input, output any) error {
	res, err := request(ctx, cfg, method, path, input)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if output == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(output)
}
