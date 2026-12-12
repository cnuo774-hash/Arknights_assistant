package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
)

type testSource struct {
	calls    atomic.Int32
	gate     chan struct{}
	revision string
	fail     bool
}

func (s *testSource) Revision() string { return s.revision }
func (s *testSource) Load() ([]rag.Article, error) {
	return []rag.Article{{Title: s.revision, Body: "干员资料", URL: "https://example.org"}}, nil
}
func (s *testSource) Refresh(ctx context.Context) (bool, error) {
	s.calls.Add(1)
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.gate:
	}
	if s.fail {
		return false, errors.New("离线")
	}
	s.revision = "新版本"
	return true, nil
}

func TestKnowledgeUpdateLifecycle(t *testing.T) {
	src := &testSource{gate: make(chan struct{}), revision: "旧版本"}
	a := &App{dir: t.TempDir(), source: src, ctx: t.Context(), config: provider.Config{
		Chat: provider.Endpoint{Provider: "openai", Model: "test"}, Embedding: provider.Endpoint{Provider: "disabled"}, Vector: provider.Endpoint{Provider: "local"},
	}}
	if err := a.loadKnowledge(); err != nil {
		t.Fatal(err)
	}
	old := a.index
	for range 4 {
		if status, err := a.CheckKnowledgeUpdate(); err != nil || !status.Checking {
			t.Fatal(status, err)
		}
	}
	if _, err := a.SetKnowledgeAutoUpdate(false); err != nil {
		t.Fatal(err)
	}
	close(src.gate)
	a.workers.Wait()
	status, err := a.GetKnowledgeStatus()
	if err != nil || status.Revision != "新版本" || status.Auto || status.Checking || a.agent == nil || a.index == old || src.calls.Load() != 1 {
		t.Fatal(status, err, src.calls.Load())
	}
	src.fail = true
	current := a.index
	a.CheckKnowledgeUpdate()
	a.workers.Wait()
	status, err = a.GetKnowledgeStatus()
	if err != nil || status.Error != "离线" || a.index != current {
		t.Fatal(status, err)
	}
	reopened := &App{dir: a.dir, source: src}
	if err := reopened.loadKnowledge(); err != nil || reopened.knowledge.Auto || reopened.knowledge.Checking {
		t.Fatal(err, reopened.knowledge)
	}
}

func TestKnowledgeCheckSchedule(t *testing.T) {
	now := time.Now()
	status := KnowledgeStatus{Auto: true, CheckedAt: now.Format(time.RFC3339)}
	if status.due(now.Add(23*time.Hour)) || !status.due(now.Add(24*time.Hour)) {
		t.Fatal("daily check")
	}
	status.Error = "网络不可用"
	if status.due(now.Add(time.Hour)) || !status.due(now.Add(2*time.Hour)) {
		t.Fatal("retry delay")
	}
	status.Auto = false
	if status.due(now.Add(48 * time.Hour)) {
		t.Fatal("user opted out")
	}
}

func TestShutdownCancelsUpdate(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	src := &testSource{gate: make(chan struct{}), revision: "未更新"}
	a := &App{ctx: ctx, stop: stop, source: src, knowledge: KnowledgeStatus{Auto: true}}
	a.startUpdater(ctx)
	a.shutdown(ctx)
	if src.calls.Load() != 1 || a.knowledge.Checking || src.revision != "未更新" {
		t.Fatal("shutdown failed")
	}
}
