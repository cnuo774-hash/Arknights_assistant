package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/agent"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx     context.Context
	dir     string
	store   *session.Store
	index   *rag.Index
	config  provider.Config
	agent   *agent.Agent
	count   int
	initErr error
	mu      sync.Mutex
	jobs    map[string]context.CancelFunc
	workers sync.WaitGroup
	closing bool
}

type State struct {
	Sessions   []session.Conversation `json:"sessions"`
	Config     provider.Config        `json:"config"`
	Articles   int                    `json:"articles"`
	Configured bool                   `json:"configured"`
}

type ChatEvent struct {
	SessionID string                `json:"sessionId"`
	RequestID string                `json:"requestId"`
	Type      string                `json:"type"`
	Text      string                `json:"text,omitempty"`
	Mode      string                `json:"mode,omitempty"`
	Warning   string                `json:"warning,omitempty"`
	Sources   []session.Source      `json:"sources,omitempty"`
	Session   *session.Conversation `json:"session,omitempty"`
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.jobs = map[string]context.CancelFunc{}
	a.initErr = a.initialize()
}

func (a *App) initialize() error {
	dir, err := os.UserConfigDir()
	if root := os.Getenv("ARK_ASSISTANT_DATA_DIR"); root != "" {
		dir, err = root, nil
	}
	if err != nil {
		return err
	}
	a.dir = filepath.Join(dir, "ArknightsAssistant")
	if a.store, err = session.Open(a.dir); err != nil {
		return err
	}
	articles, err := rag.Load(data.Files)
	if err != nil {
		return err
	}
	a.count = len(articles)
	a.index = rag.NewIndex(rag.Split(articles))
	if a.config, err = readSettings(a.dir); err != nil {
		return err
	}
	if resolved, err := resolveConfig(a.config); err == nil {
		a.agent = a.newAgent(resolved)
	}
	return nil
}

func (a *App) newAgent(config provider.Config) *agent.Agent {
	return &agent.Agent{
		Model:     provider.Model{Endpoint: config.Chat},
		Retrieval: rag.NewRetriever(a.index, config.Embedding, config.Vector, filepath.Join(a.dir, "cache")),
	}
}

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	a.closing = true
	for _, cancel := range a.jobs {
		cancel()
	}
	a.mu.Unlock()
	a.workers.Wait()
}

func (a *App) GetState() (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return State{}, a.initErr
	}
	return State{a.store.List(), maskKeys(a.config), a.count, a.agent != nil}, nil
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
	if err := session.WriteJSON(filepath.Join(a.dir, "config.json"), resolved); err != nil {
		return provider.Config{}, err
	}
	a.config = resolved
	a.agent = a.newAgent(resolved)
	return maskKeys(resolved), nil
}

func (a *App) CreateConversation() (session.Conversation, error) {
	if a.initErr != nil {
		return session.Conversation{}, a.initErr
	}
	return a.store.Create()
}

func (a *App) DeleteConversation(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return a.initErr
	}
	if _, busy := a.jobs[id]; busy {
		return fmt.Errorf("请先停止此对话的回复")
	}
	return a.store.Delete(id)
}

func (a *App) StartChat(id, requestID, question string) error {
	question = strings.TrimSpace(question)
	if question == "" || utf8.RuneCountInString(question) > 4000 || requestID == "" || len(requestID) > 96 {
		return fmt.Errorf("请输入 1–4000 字的有效问题")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return a.initErr
	}
	if a.closing {
		return fmt.Errorf("应用正在关闭")
	}
	if a.agent == nil {
		return fmt.Errorf("请先在设置中配置对话模型")
	}
	if _, busy := a.jobs[id]; busy {
		return fmt.Errorf("此对话正在生成回复")
	}
	item, err := a.store.Append(id, session.Message{Role: "user", Content: question})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobs[id] = cancel
	current := a.agent
	a.workers.Go(func() {
		defer cancel()
		a.runChat(ctx, current, item, requestID, question)
	})
	return nil
}

func (a *App) CancelChat(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if cancel := a.jobs[id]; cancel != nil {
		cancel()
	}
}

func (a *App) runChat(ctx context.Context, current *agent.Agent, item session.Conversation, requestID, question string) {
	emit := func(event ChatEvent) {
		event.SessionID, event.RequestID = item.ID, requestID
		runtime.EventsEmit(a.ctx, "chat:stream", event)
	}
	emit(ChatEvent{Type: "started", Session: &item})
	var text strings.Builder
	var sources []session.Source
	var mode, warning string
	err := current.Answer(ctx, item.Messages[:len(item.Messages)-1], question,
		func(got []session.Source, result rag.Result) {
			sources, mode, warning = got, result.Mode, result.Warning
			emit(ChatEvent{Type: "sources", Sources: got, Mode: mode, Warning: warning})
		}, func(delta string) {
			text.WriteString(delta)
			emit(ChatEvent{Type: "delta", Text: delta})
		})
	final := ChatEvent{Type: "done", Mode: mode, Warning: warning}
	message := session.Message{Role: "assistant", Content: text.String(), Sources: sources}
	if ctx.Err() != nil {
		final.Text, message.Status = "已停止生成", "cancelled"
	} else if err != nil {
		final.Text, message.Status = err.Error(), "error"
	}
	a.mu.Lock()
	if message.Content != "" {
		updated, saveErr := a.store.Append(item.ID, message)
		if saveErr != nil {
			final.Text = "回复未保存：" + saveErr.Error()
		} else {
			item = updated
			final.Session = &item
			if message.Status == "cancelled" {
				final.Text = ""
			}
		}
	} else {
		final.Session = &item
	}
	delete(a.jobs, item.ID)
	// Keep the completion event ordered before another job can start for this session.
	emit(final)
	a.mu.Unlock()
}
