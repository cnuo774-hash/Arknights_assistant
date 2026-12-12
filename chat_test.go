package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
)

func TestConcurrentChatsAndCancellation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"第%d条回复\"}}]}\n\n", n)
		w.(http.Flusher).Flush()
		if n == 1 {
			select {
			case <-r.Context().Done():
			case <-time.After(8 * time.Second):
				t.Error("provider stream was not cancelled")
			}
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	t.Setenv("ARK_ASSISTANT_DATA_DIR", t.TempDir())
	a := &App{}
	a.startup(t.Context())
	defer a.shutdown(t.Context())
	events := make(chan ChatEvent, 20)
	a.notify = func(_ string, value any) { events <- value.(ChatEvent) }
	if _, err := a.SaveSettings(provider.Config{
		Chat:      provider.Endpoint{Provider: "auto", URL: server.URL, Model: "smoke"},
		Embedding: provider.Endpoint{Provider: "disabled"}, Vector: provider.Endpoint{Provider: "local"},
	}); err != nil {
		t.Fatal(err)
	}
	first, err := a.CreateConversation()
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.CreateConversation()
	if err != nil {
		t.Fatal(err)
	}
	until := func(id, request, kind string) ChatEvent {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case e := <-events:
				if e.SessionID != id || e.RequestID != request {
					t.Fatalf("crossed streams: %+v", e)
				}
				if e.Type == kind {
					return e
				}
			case <-deadline:
				t.Fatal("missing event", kind)
			}
		}
	}
	if err := a.StartChat(first.ID, "one", "山二技能怎么用"); err != nil {
		t.Fatal(err)
	}
	until(first.ID, "one", "delta")
	if a.StartChat(first.ID, "duplicate", "重复请求") == nil || a.DeleteConversation(first.ID) == nil {
		t.Fatal("busy conversation accepted mutation")
	}
	if err := a.StartChat(second.ID, "two", "夜莺的职业"); err != nil {
		t.Fatal(err)
	}
	reply := until(second.ID, "two", "done")
	if reply.InputTokens == 0 || reply.Session == nil || reply.Session.Messages[1].Content != "第2条回复" {
		t.Fatalf("second stream: %+v", reply)
	}
	a.CancelChat(first.ID)
	stopped := until(first.ID, "one", "done")
	if stopped.Session == nil || stopped.Session.Messages[1].Status != "cancelled" || calls.Load() != 2 {
		t.Fatalf("cancelled stream: %+v", stopped)
	}
	store, err := session.Open(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range store.List() {
		if len(item.Messages) != 2 || item.Messages[1].InputTokens == 0 || len(item.Messages[1].Sources) == 0 {
			t.Fatalf("missing history: %+v", item)
		}
	}
}
