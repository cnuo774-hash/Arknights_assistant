package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestResolveProtocols(t *testing.T) {
	cases := []struct{ kind, selected, input, want, base string }{
		{"chat", "auto", "https://api.anthropic.com/v1/messages/", "anthropic", "https://api.anthropic.com/v1"},
		{"chat", "auto", "https://generativelanguage.googleapis.com/v1beta/models/gemini:streamGenerateContent?alt=sse", "gemini", "https://generativelanguage.googleapis.com/v1beta"},
		{"chat", "auto", "http://[::1]:11434/api/chat", "ollama", "http://[::1]:11434/api"},
		{"chat", "auto", "http://localhost:11434/v1/chat/completions", "openai", "http://localhost:11434/v1"},
		{"embedding", "auto", "https://dashscope.aliyuncs.com/compatible-mode/", "dashscope", "https://dashscope.aliyuncs.com/compatible-mode/v1"},
		{"chat", "auto", "https://dashscope-intl.aliyuncs.com", "dashscope", "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
		{"chat", "auto", "https://api.deepseek.com", "deepseek", "https://api.deepseek.com/v1"},
		{"chat", "auto", "https://api.siliconflow.cn/v1", "siliconflow", "https://api.siliconflow.cn/v1"},
		{"chat", "auto", "https://openrouter.ai/api/v1", "openrouter", "https://openrouter.ai/api/v1"},
		{"chat", "auto", "https://api.groq.com/openai/v1", "groq", "https://api.groq.com/openai/v1"},
		{"chat", "anthropic", "https://gateway.example/proxy/v1/messages", "anthropic", "https://gateway.example/proxy/v1"},
		{"embedding", "auto", "https://gateway.example/proxy/v2/embeddings", "openai", "https://gateway.example/proxy/v2"},
		{"vector", "auto", "https://host.eu.cloud.qdrant.io/collections/example/points/query", "qdrant", "https://host.eu.cloud.qdrant.io"},
		{"vector", "auto", "https://example.svc.pinecone.io/query", "pinecone", "https://example.svc.pinecone.io"},
		{"vector", "auto", "https://api.trychroma.com/api/v2/tenants/t/databases/d/collections", "chroma", "https://api.trychroma.com/api/v2/tenants/t/databases/d"},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, err := Resolve(tc.kind, Endpoint{Provider: tc.selected, URL: tc.input, Model: "test"})
			if err != nil || got.Provider != tc.want || got.URL != tc.base {
				t.Fatalf("got %+v, err %v", got, err)
			}
		})
	}
	for _, input := range []string{"javascript:foo", "https://name:secret@example.com", "https://example.com/?secret=key", "http://example.com"} {
		if _, err := Resolve("chat", Endpoint{URL: input, Model: "model", APIKey: "secret"}); err == nil {
			t.Errorf("should reject URL %q with key", input)
		}
	}
}

func TestChatProtocols(t *testing.T) {
	for _, variant := range []struct {
		protocol, path, auth, fixture string
	}{
		{"openai", "/chat/completions", "Authorization", "data: {\"choices\":[{\"delta\":{\"content\":\"山\"}}]}\n\ndata: [DONE]\n\n"},
		{"anthropic", "/messages", "x-api-key", "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\ndata: \"delta\":{\"type\":\"text_delta\",\"text\":\"山\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{"gemini", "/models/test:streamGenerateContent", "x-goog-api-key", "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hidden\",\"thought\":true},{\"text\":\"山\"}]},\"finishReason\":\"STOP\"}]}\n\n"},
		{"ollama", "/chat", "Authorization", "{\"message\":{\"content\":\"山\"},\"done\":false}\n{\"done\":true}\n"},
	} {
		t.Run(variant.protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if req.URL.Path != variant.path || !strings.Contains(req.Header.Get(variant.auth), "secret") {
					t.Errorf("unexpected request %s", req.URL.Path)
				}
				if variant.protocol == "gemini" && (req.URL.Query().Get("alt") != "sse" || body["systemInstruction"] == nil) {
					t.Error("missing Gemini stream/system configuration")
				}
				fmt.Fprint(w, variant.fixture)
			}))
			defer srv.Close()
			model := Model{Endpoint{Provider: variant.protocol, URL: srv.URL, Model: "test", APIKey: "secret"}}
			var received strings.Builder
			err := model.Stream(t.Context(), "rules", []Message{{Role: "user", Content: "question"}}, func(delta string) { received.WriteString(delta) })
			if err != nil || received.String() != "山" {
				t.Fatalf("stream %q, %v", received.String(), err)
			}
		})
	}
}

func TestStreamInterrupted(t *testing.T) {
	err := readStream(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"部分\"}}]}\n\n"),
		true, func(data string) (bool, error) { _, done, err := openAIDelta(data); return done, err })
	if err == nil {
		t.Fatal("truncated stream should fail")
	}
}

func TestEmbeddingProtocols(t *testing.T) {
	for _, variant := range []struct{ protocol, path, body string }{
		{"openai", "/embeddings", `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`},
		{"gemini", "/models/test:batchEmbedContents", `{"embeddings":[{"values":[1,0]},{"values":[0,1]}]}`},
		{"ollama", "/embed", `{"embeddings":[[1,0],[0,1]]}`},
	} {
		t.Run(variant.protocol, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "POST" || req.URL.Path != variant.path {
					t.Error(req.URL)
				}
				fmt.Fprint(w, variant.body)
			}))
			defer srv.Close()
			embedder := Embedder{Endpoint{Provider: variant.protocol, URL: srv.URL, Model: "test"}}
			res, err := embedder.Embed(t.Context(), []string{"甲", "乙"})
			if err != nil || !reflect.DeepEqual(res, [][]float64{{1, 0}, {0, 1}}) {
				t.Fatalf("embeddings = %v, %v", res, err)
			}
		})
	}
}

func TestVectorProtocols(t *testing.T) {
	for _, variant := range []struct {
		service, auth string
		routes        map[string]string
	}{
		{"qdrant", "api-key", map[string]string{
			"GET /collections/arkrag_test":               `{"result":{"config":{"params":{"vectors":{"size":2}}}}}`,
			"PUT /collections/arkrag_test/points":        `{}`,
			"POST /collections/arkrag_test/points/query": `{"result":{"points":[{"id":"first"}]}}`,
		}},
		{"pinecone", "api-key", map[string]string{
			"POST /vectors/upsert": `{}`, "POST /query": `{"matches":[{"id":"first"}]}`,
		}},
		{"chroma", "x-chroma-token", map[string]string{
			"POST /collections":                      `{"id":"collection-id","dimension":null}`,
			"POST /collections/collection-id/upsert": `{}`,
			"POST /collections/collection-id/query":  `{"ids":[["first"]]}`,
		}},
	} {
		t.Run(variant.service, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get(variant.auth) != "secret" {
					t.Error("missing service credential")
				}
				key := req.Method + " " + req.URL.Path
				if body, ok := variant.routes[key]; ok {
					fmt.Fprint(w, body)
				} else {
					http.Error(w, "unexpected route", 400)
					t.Error(key)
				}
			}))
			defer srv.Close()
			db := VectorDB{Endpoint: Endpoint{Provider: variant.service, URL: srv.URL, APIKey: "secret"}, Scope: "test"}
			if err := db.Prepare(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
			points := []VectorPoint{{ID: "first", Values: []float64{1, 0}}}
			if err := db.Upsert(t.Context(), points); err != nil {
				t.Fatal(err)
			}
			got, err := db.Search(t.Context(), points[0].Values, 5)
			if err != nil || !reflect.DeepEqual(got, []string{"first"}) {
				t.Fatalf("vectors = %v, %v", got, err)
			}
		})
	}
}
