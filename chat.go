package main

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cnuo774-hash/Arknights_assistant/internal/agent"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

type ChatEvent struct {
	InputTokens int                   `json:"inputTokens,omitempty"`
	SessionID   string                `json:"sessionId"`
	RequestID   string                `json:"requestId"`
	Type        string                `json:"type"`
	Text        string                `json:"text,omitempty"`
	Mode        string                `json:"mode,omitempty"`
	Warning     string                `json:"warning,omitempty"`
	Sources     []session.Source      `json:"sources,omitempty"`
	Session     *session.Conversation `json:"session,omitempty"`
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
		a.notify("chat:stream", event)
	}
	emit(ChatEvent{Type: "started", Session: &item})
	var text strings.Builder
	var sources []session.Source
	var mode, warning string
	var inputTokens int
	err := current.Answer(ctx, item.Messages[:len(item.Messages)-1], question,
		func(got []session.Source, result rag.Result, tokens int) {
			inputTokens = tokens
			sources, mode, warning = got, result.Mode, result.Warning
			emit(ChatEvent{Type: "sources", InputTokens: inputTokens, Sources: got, Mode: mode, Warning: warning})
		}, func(delta string) {
			text.WriteString(delta)
			emit(ChatEvent{Type: "delta", Text: delta})
		})
	final := ChatEvent{Type: "done", InputTokens: inputTokens, Mode: mode, Warning: warning}
	message := session.Message{Role: "assistant", Content: text.String(), Sources: sources, InputTokens: inputTokens}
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
