package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/cnuo774-hash/Arknights_assistant/internal/agent"
	"github.com/cnuo774-hash/Arknights_assistant/internal/knowledge"
	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

type App struct {
	ctx            context.Context
	dir            string
	store          *session.Store
	index          *rag.Index
	config         provider.Config
	agent          *agent.Agent
	source         knowledgeSource
	knowledge      KnowledgeStatus
	updaterStarted bool
	stop           context.CancelFunc
	notify         func(string, any)
	initErr        error
	mu             sync.Mutex
	jobs           map[string]context.CancelFunc
	workers        sync.WaitGroup
	closing        bool
}

type State struct {
	Sessions   []session.Conversation `json:"sessions"`
	Config     provider.Config        `json:"config"`
	Articles   int                    `json:"articles"`
	Configured bool                   `json:"configured"`
}

func (a *App) startup(ctx context.Context) {
	a.ctx, a.stop = context.WithCancel(ctx)
	a.notify = a.emit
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
	a.source = knowledge.New(a.dir)
	if err := a.loadKnowledge(); err != nil {
		return err
	}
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
	a.stop()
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
	return State{a.store.List(), maskKeys(a.config), a.knowledge.Articles, a.agent != nil}, nil
}
