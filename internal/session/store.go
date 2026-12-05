package session

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type Message struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Sources []Source `json:"sources,omitempty"`
	Status  string   `json:"status,omitempty"`
}

type Conversation struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
	Messages  []Message `json:"messages"`
}

type Store struct {
	path string
	mu   sync.Mutex
	all  []Conversation
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "conversations.json"), all: []Conversation{}}
	raw, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.all); err != nil {
		return nil, fmt.Errorf("对话文件无法读取：%w", err)
	}
	return s, nil
}

func (s *Store) List() []Conversation {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := append([]Conversation{}, s.all...)
	slices.SortStableFunc(items, func(a, b Conversation) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return items
}

func (s *Store) Create() (Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := Conversation{
		ID: rand.Text(), Title: "新对话", UpdatedAt: time.Now(),
		Messages: []Message{},
	}
	return item, s.save(append(slices.Clone(s.all), item))
}

func (s *Store) Append(id string, message Message) (Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.all)
	for i, item := range next {
		if item.ID != id {
			continue
		}
		if len(item.Messages) == 0 && message.Role == "user" {
			item.Title = Title(message.Content)
		}
		item.Messages = append(slices.Clone(item.Messages), message)
		item.UpdatedAt = time.Now()
		next[i] = item
		return item, s.save(next)
	}
	return Conversation{}, fmt.Errorf("找不到该对话")
}

func Title(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > 24 {
		return string(runes[:24]) + "…"
	}
	return text
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.all), func(item Conversation) bool { return item.ID == id })
	return s.save(next)
}

func (s *Store) save(next []Conversation) error {
	if err := WriteJSON(s.path, next); err != nil {
		return err
	}
	s.all = next
	return nil
}

func WriteJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(value)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
