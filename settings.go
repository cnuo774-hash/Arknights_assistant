package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
)

const savedKey = "••••••••"

func readSettings(dir string) (provider.Config, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if os.IsNotExist(err) {
		initial := provider.Config{Chat: provider.Endpoint{Provider: "auto"}, Embedding: provider.Endpoint{Provider: "disabled"}, Vector: provider.Endpoint{Provider: "local"}}
		if key := dashScopeKey(); key != "" {
			initial.Chat = provider.Endpoint{Provider: "dashscope", Model: "qwen3-max", APIKey: key}
		}
		return initial, nil
	}
	if err != nil {
		return provider.Config{}, err
	}
	var config provider.Config
	err = json.Unmarshal(raw, &config)
	return config, err
}

func dashScopeKey() string {
	if key := strings.TrimSpace(os.Getenv("DASHSCOPE_API_KEY")); key != "" {
		return key
	}
	raw, _ := os.ReadFile(".env")
	for _, line := range strings.Split(string(raw), "\n") {
		if key, ok := strings.CutPrefix(strings.TrimSpace(line), "DASHSCOPE_API_KEY="); ok {
			return strings.Trim(strings.TrimSpace(key), "\"'")
		}
	}
	return ""
}

func maskKeys(cfg provider.Config) provider.Config {
	for _, endpoint := range []*provider.Endpoint{&cfg.Chat, &cfg.Embedding, &cfg.Vector} {
		if endpoint.APIKey != "" {
			endpoint.APIKey = savedKey
		}
	}
	return cfg
}

func restoreKeys(submitted *provider.Config, previous provider.Config) error {
	for _, pair := range [][2]*provider.Endpoint{{&submitted.Chat, &previous.Chat}, {&submitted.Embedding, &previous.Embedding}, {&submitted.Vector, &previous.Vector}} {
		endpoint, old := pair[0], pair[1]
		if endpoint.APIKey != savedKey {
			continue
		}
		if endpoint.URL != old.URL || endpoint.Provider != old.Provider {
			return fmt.Errorf("供应商或地址已变更，请重新填写 API 密钥")
		}
		endpoint.APIKey = old.APIKey
	}
	return nil
}

func resolveConfig(config provider.Config) (provider.Config, error) {
	var err error
	if config.Chat, err = provider.Resolve("chat", config.Chat); err != nil {
		return config, err
	}
	if config.Embedding, err = provider.Resolve("embedding", config.Embedding); err != nil {
		return config, err
	}
	if config.Vector, err = provider.Resolve("vector", config.Vector); err != nil {
		return config, err
	}
	if config.Vector.Provider != "local" && config.Embedding.Provider == "disabled" {
		return config, fmt.Errorf("使用远程向量库前，请配置嵌入模型")
	}
	return config, nil
}

func (a *App) DetectProvider(kind string, endpoint provider.Endpoint) (provider.Endpoint, error) {
	if endpoint.Model == "" && (kind == "chat" || (kind == "embedding" && endpoint.URL != "")) {
		endpoint.Model = "preview"
	}
	endpoint.APIKey = ""
	return provider.Resolve(kind, endpoint)
}

func (a *App) SaveSettings(config provider.Config) (provider.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return provider.Config{}, a.initErr
	}
	if err := restoreKeys(&config, a.config); err != nil {
		return provider.Config{}, err
	}
	resolved, err := resolveConfig(config)
	if err != nil {
		return provider.Config{}, err
	}
	if err := storage.WriteJSON(filepath.Join(a.dir, "config.json"), resolved); err != nil {
		return provider.Config{}, err
	}
	a.config = resolved
	a.agent = a.newAgent(resolved)
	return maskKeys(resolved), nil
}
