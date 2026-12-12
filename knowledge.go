package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// KnowledgeStatus describes the active index. An unsuccessful check never
// replaces its revision or its last successful update time.
type KnowledgeStatus struct {
	Auto      bool   `json:"auto"`
	Checking  bool   `json:"checking"`
	CheckedAt string `json:"checkedAt"`
	UpdatedAt string `json:"updatedAt"`
	Revision  string `json:"revision"`
	Articles  int    `json:"articles"`
	Error     string `json:"error"`
}

type knowledgeSource interface {
	Load() ([]rag.Article, error)
	Refresh(context.Context) (bool, error)
	Revision() string
}

func (a *App) loadKnowledge() error {
	articles, err := a.source.Load()
	if err != nil {
		return err
	}
	status := KnowledgeStatus{Auto: true}
	raw, err := os.ReadFile(a.statusPath())
	if err == nil {
		if json.Unmarshal(raw, &status) != nil {
			status = KnowledgeStatus{Error: "更新设置已损坏，请手动重新开启自动更新"}
		}
	} else if !os.IsNotExist(err) {
		status = KnowledgeStatus{Error: "无法读取更新设置：" + err.Error()}
	}
	if status.Revision != a.source.Revision() {
		status.CheckedAt, status.UpdatedAt = "", ""
	}
	status.Revision = a.source.Revision()
	status.Checking = false
	status.Articles = len(articles)
	a.knowledge = status
	a.index = rag.NewIndex(rag.Split(articles))
	return nil
}

func (a *App) statusPath() string {
	return filepath.Join(a.dir, "knowledge-status.json")
}

func (a *App) GetKnowledgeStatus() (KnowledgeStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.knowledge, a.initErr
}

func (a *App) SetKnowledgeAutoUpdate(enabled bool) (KnowledgeStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return KnowledgeStatus{}, a.initErr
	}
	next := a.knowledge
	next.Auto = enabled
	if err := storage.WriteJSON(a.statusPath(), next); err != nil {
		return a.knowledge, err
	}
	a.knowledge = next
	if enabled {
		a.startCheckLocked(false)
	}
	return a.knowledge, nil
}

func (a *App) CheckKnowledgeUpdate() (KnowledgeStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil {
		return KnowledgeStatus{}, a.initErr
	}
	a.startCheckLocked(true)
	return a.knowledge, nil
}

func (s KnowledgeStatus) due(now time.Time) bool {
	checked, err := time.Parse(time.RFC3339, s.CheckedAt)
	period := 24 * time.Hour
	if s.Error != "" {
		period = 2 * time.Hour
	}
	return s.Auto && (err != nil || checked.After(now) || now.Sub(checked) >= period)
}

func (a *App) startUpdater(context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initErr != nil || a.closing || a.updaterStarted {
		return
	}
	a.updaterStarted = true
	a.startCheckLocked(false)
	a.workers.Go(func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
				a.mu.Lock()
				a.startCheckLocked(false)
				a.mu.Unlock()
			}
		}
	})
}

func (a *App) startCheckLocked(manual bool) {
	if a.closing || a.knowledge.Checking || (!manual && !a.knowledge.due(time.Now())) {
		return
	}
	a.knowledge.Checking = true
	a.workers.Go(a.refreshKnowledge)
}

func (a *App) refreshKnowledge() {
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	changed, err := a.source.Refresh(ctx)
	var index *rag.Index
	var articles []rag.Article
	if err == nil && changed {
		articles, err = a.source.Load()
		if err == nil {
			index = rag.NewIndex(rag.Split(articles))
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.knowledge.Checking = false
	if a.closing {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	a.knowledge.CheckedAt = now
	a.knowledge.Error = ""
	if err != nil {
		a.knowledge.Error = err.Error()
	} else {
		a.knowledge.Revision = a.source.Revision()
	}
	if index != nil {
		// Running requests retain their original immutable index and configuration.
		// New requests immediately see the new revision without restarting Wails.
		a.index = index
		a.knowledge.Articles = len(articles)
		a.knowledge.UpdatedAt = now
		if cfg, err := resolveConfig(a.config); err == nil {
			a.agent = a.newAgent(cfg)
		}
	}
	if err := storage.WriteJSON(a.statusPath(), a.knowledge); err != nil {
		a.knowledge.Error = fmt.Sprintf("无法保存更新状态：%v", err)
	}
	if a.notify != nil {
		a.notify("knowledge:status", a.knowledge)
	}
}

func (a *App) emit(name string, value any) {
	runtime.EventsEmit(a.ctx, name, value)
}
