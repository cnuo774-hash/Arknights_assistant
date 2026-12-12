package provider

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

type Endpoint struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey"`
}

type Config struct {
	Chat      Endpoint `json:"chat"`
	Embedding Endpoint `json:"embedding"`
	Vector    Endpoint `json:"vector"`
}

var defaultURLs = map[string]string{
	"openai": "https://api.openai.com/v1", "dashscope": "https://dashscope.aliyuncs.com/compatible-mode/v1",
	"deepseek": "https://api.deepseek.com/v1", "siliconflow": "https://api.siliconflow.cn/v1",
	"openrouter": "https://openrouter.ai/api/v1", "groq": "https://api.groq.com/openai/v1",
	"anthropic": "https://api.anthropic.com/v1", "gemini": "https://generativelanguage.googleapis.com/v1beta",
	"ollama": "http://localhost:11434/api", "qdrant": "http://localhost:6333", "chroma": "http://localhost:8000",
}

// Resolve detects the protocol from known hosts or local service ports, then normalizes
// operation URLs to their common API root. Unknown custom URLs allow an explicit override.
func Resolve(kind string, cfg Endpoint) (Endpoint, error) {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)

	if kind == "embedding" && cfg.URL == "" && (cfg.Provider == "" || cfg.Provider == "auto") && cfg.Model == "" && cfg.APIKey == "" {
		return Endpoint{Provider: "disabled"}, nil
	}
	if cfg.URL != "" {
		u, err := url.Parse(cfg.URL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") ||
			u.User != nil || u.Fragment != "" {
			return Endpoint{}, fmt.Errorf("API 地址须为 HTTP(S) URL，且不含凭据、查询参数或锚点")
		}
		if cfg.Provider == "" || cfg.Provider == "auto" {
			cfg.Provider = detect(kind, u)
		}
		if (u.RawQuery != "" || u.ForceQuery) && !(kind == "chat" && cfg.Provider == "gemini" && u.RawQuery == "alt=sse") {
			return Endpoint{}, fmt.Errorf("API 地址不能包含查询参数")
		}
		if cfg.APIKey != "" && u.Scheme == "http" && !isLoopback(u.Hostname()) {
			return Endpoint{}, fmt.Errorf("带密钥的远程 API 地址须使用 HTTPS")
		}
	} else if cfg.Provider == "" || cfg.Provider == "auto" {
		if kind == "vector" {
			cfg.Provider = "local"
		} else {
			cfg.Provider = "openai"
		}
	}

	supported := map[string]string{
		"chat":      "|openai|dashscope|deepseek|siliconflow|openrouter|groq|anthropic|gemini|ollama|",
		"embedding": "|disabled|openai|dashscope|siliconflow|openrouter|gemini|ollama|",
		"vector":    "|local|qdrant|pinecone|chroma|",
	}
	if strings.Contains(cfg.Provider, "|") || !strings.Contains(supported[kind], "|"+cfg.Provider+"|") {
		return Endpoint{}, fmt.Errorf("无法识别 %s 服务协议，请手动选择支持的供应商", kind)
	}
	if cfg.Provider == "disabled" || cfg.Provider == "local" {
		return Endpoint{Provider: cfg.Provider}, nil
	}
	if cfg.URL == "" {
		cfg.URL = defaultURLs[cfg.Provider]
		if cfg.URL == "" {
			return Endpoint{}, fmt.Errorf("请输入 %s 服务的 API 地址", cfg.Provider)
		}
	}
	u, _ := url.Parse(cfg.URL)
	path := strings.TrimRight(u.EscapedPath(), "/")
	switch cfg.Provider {
	case "ollama":
		path = stripSuffix(path, "/api/chat", "/api/embed", "/api/embeddings")
		if !strings.HasSuffix(path, "/api") {
			path += "/api"
		}
	case "anthropic":
		path = stripSuffix(path, "/messages")
		if !strings.HasSuffix(path, "/v1") {
			path += "/v1"
		}
	case "gemini":
		if i := strings.Index(path, "/models/"); i >= 0 {
			path = path[:i]
		}
		if !strings.HasSuffix(path, "/v1") && !strings.HasSuffix(path, "/v1beta") {
			path += "/v1beta"
		}
	case "qdrant":
		if before, rest, ok := strings.Cut(path, "/collections"); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
			path = before
		}
	case "chroma":
		if before, rest, ok := strings.Cut(path, "/collections"); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
			path = before
		}
		path = stripSuffix(path, "/heartbeat")
		if strings.HasSuffix(path, "/api/v2") {
			path = strings.TrimSuffix(path, "/api/v2")
		}
		if !strings.Contains(path, "/api/v2/tenants/") {
			path += "/api/v2/tenants/default_tenant/databases/default_database"
		}
	case "pinecone":
		path = stripSuffix(path, "/query", "/vectors/upsert")
	default:
		path = stripSuffix(path, "/chat/completions", "/embeddings", "/models")
		if cfg.Provider == "dashscope" && strings.HasSuffix(path, "/compatible-mode") {
			path += "/v1"
		}
		if path == "" {
			base, _ := url.Parse(defaultURLs[cfg.Provider])
			path = base.Path
		}
	}
	cfg.URL = u.Scheme + "://" + u.Host + path
	if kind != "vector" && cfg.Model == "" {
		return Endpoint{}, fmt.Errorf("请输入 %s 模型名称", kind)
	}
	return cfg, nil
}

func stripSuffix(path string, candidates ...string) string {
	for _, suffix := range candidates {
		if strings.HasSuffix(path, suffix) {
			return strings.TrimSuffix(path, suffix)
		}
	}
	return path
}

func isLoopback(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func detect(kind string, u *url.URL) string {
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if kind == "vector" {
		switch {
		case host == "api.trychroma.com", strings.HasSuffix(host, ".trychroma.com"),
			(isLoopback(host) && u.Port() == "8000"), strings.Contains(u.Path, "/api/v2/tenants/"):
			return "chroma"
		case host == "qdrant.io", strings.HasSuffix(host, ".qdrant.io"), u.Port() == "6333",
			strings.Contains(u.Path, "/collections"):
			return "qdrant"
		case strings.HasSuffix(host, ".pinecone.io"):
			return "pinecone"
		default:
			return "unknown"
		}
	}
	switch {
	case host == "api.anthropic.com":
		return "anthropic"
	case host == "generativelanguage.googleapis.com":
		return "gemini"
	case host == "api.deepseek.com":
		return "deepseek"
	case host == "openrouter.ai":
		return "openrouter"
	case host == "api.groq.com":
		return "groq"
	case host == "api.siliconflow.cn" || host == "api.siliconflow.com":
		return "siliconflow"
	case strings.HasPrefix(host, "dashscope") && strings.HasSuffix(host, ".aliyuncs.com"):
		return "dashscope"
	case u.Port() == "11434" && !strings.Contains(u.Path, "/v1"):
		return "ollama"
	default:
		return "openai"
	}
}
