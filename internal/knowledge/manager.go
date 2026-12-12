// Package knowledge builds and refreshes the curated CN operator snapshot.
package knowledge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cnuo774-hash/Arknights_assistant/data"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/storage"
)

const Filename = "arknights_real_kb.txt"

type metadata struct {
	Revision string    `json:"revision"`
	Date     time.Time `json:"date"`
	Tables   string    `json:"tables"`
	Digest   string    `json:"digest"`
}

type snapshot struct {
	metadata
	articles []rag.Article
	body     []byte
}

// Replace just the operator file. Local strategy guides stay bundled with the
// application, and are included in the same duplicate-title validation pass.
type corpus struct {
	fs.FS
	body []byte
}

func (c corpus) ReadFile(name string) ([]byte, error) {
	if name == Filename {
		return c.body, nil
	}
	return fs.ReadFile(c.FS, name)
}

var digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func decode(raw []byte) (snapshot, error) {
	header, body, ok := bytes.Cut(raw, []byte("\n"))
	var m metadata
	if !ok || json.Unmarshal(header, &m) != nil || !gitID.MatchString(m.Revision) || m.Date.IsZero() ||
		!digestPattern.MatchString(m.Tables) || fmt.Sprintf("%x", sha256.Sum256(body)) != m.Digest {
		return snapshot{}, errors.New("干员资料版本或校验和无效")
	}
	articles, err := rag.Load(corpus{data.Files, body})
	if err != nil {
		return snapshot{}, err
	}
	if bytes.Count(body, []byte("\n# "))+1 < 400 || !bytes.HasPrefix(body, []byte("# ")) {
		return snapshot{}, errors.New("干员资料条目过少")
	}
	for _, marker := range []string{"12F（12F）是2星术师", "山（Mountain）是6星近卫", "阿米娅（Amiya）是5星术师"} {
		if !bytes.Contains(body, []byte(marker)) {
			return snapshot{}, fmt.Errorf("缺少预期的干员资料 %s", marker)
		}
	}
	return snapshot{m, articles, body}, nil
}

func (s source) build(ctx context.Context, revision string, previous snapshot) ([]byte, snapshot, error) {
	up, err := s.resolve(ctx, revision)
	if err != nil {
		return nil, snapshot{}, err
	}
	if up.SHA == previous.Revision {
		return nil, previous, nil
	}
	date := up.Commit.Committer.Date
	if !date.After(previous.Date) {
		return nil, snapshot{}, errors.New("远程资料的版本较旧，保留当前知识库")
	}
	ids, hash, err := s.tableIDs(ctx, up.SHA)
	if err != nil {
		return nil, snapshot{}, err
	}
	body := previous.body
	if hash != previous.Tables {
		text, err := s.tables(ctx, up.SHA, ids)
		if err != nil {
			return nil, snapshot{}, err
		}
		body = []byte(text)
	}
	m := metadata{up.SHA, date, hash, fmt.Sprintf("%x", sha256.Sum256(body))}
	header, err := json.Marshal(m)
	if err != nil {
		return nil, snapshot{}, err
	}
	raw := append(append(header, '\n'), body...)
	next, err := decode(raw)
	if err != nil {
		return nil, snapshot{}, err
	}
	if len(next.articles)*100 < len(previous.articles)*95 {
		return nil, snapshot{}, errors.New("干员数量异常减少，保留当前知识库")
	}
	return raw, next, nil
}

// Build also supports a pinned revision for reproducible release builds.
func Build(ctx context.Context, revision string) ([]byte, error) {
	raw, _, err := upstream().build(ctx, strings.TrimSpace(revision), snapshot{})
	return raw, err
}

// Manager is used serially by the app's single background updater.
type Manager struct {
	path   string
	source source
	active snapshot
}

func New(dir string) *Manager {
	return &Manager{path: filepath.Join(dir, "knowledge", Filename), source: upstream()}
}

func (m *Manager) Load() ([]rag.Article, error) {
	if m.active.articles != nil {
		return m.active.articles, nil
	}
	raw, err := data.Files.ReadFile(Filename)
	if err != nil {
		return nil, err
	}
	builtin, err := decode(raw)
	if err != nil {
		return nil, err
	}
	m.active = builtin
	if cached, err := os.ReadFile(m.path); err == nil {
		if latest, err := decode(cached); err == nil && latest.Date.After(builtin.Date) {
			m.active = latest
		}
	}
	return m.active.articles, nil
}

func (m *Manager) Revision() string { return m.active.Revision }

func (m *Manager) Refresh(ctx context.Context) (bool, error) {
	if _, err := m.Load(); err != nil {
		return false, err
	}
	raw, next, err := m.source.build(ctx, "", m.active)
	if err != nil || raw == nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := storage.WriteFile(m.path, raw); err != nil {
		return false, err
	}
	changed := next.Digest != m.active.Digest
	m.active = next
	return changed, nil
}
