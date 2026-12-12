package knowledge

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Use the real parser with synthetic Git blobs. No network access or live game
// tables are needed to exercise the entire update path.
func fixtures(count int) map[string][]byte {
	const phase = `{"attributesKeyFrames":[{"data":{"cost":14,"blockCnt":2}}]}`
	characters := map[string]json.RawMessage{}
	add := func(name, alias, profession string, star int) {
		stages := strings.TrimSuffix(strings.Repeat(phase+",", min(3, max(1, star-1))), ",")
		skills := ""
		if star > 2 {
			skills = `{"skillId":"A"},{"skillId":"B"}`
		}
		characters["char_"+name] = json.RawMessage(fmt.Sprintf(`{"name":%q,"appellation":%q,"isNotObtainable":false,"profession":%q,"subProfessionId":"caster","rarity":"TIER_%d","phases":[%s],"skills":[%s]}`, name, alias, profession, star, stages, skills))
	}
	add("12F", "12F", "CASTER", 2)
	add("山", "Mountain", "WARRIOR", 6)
	add("阿米娅", "Amiya", "CASTER", 5)
	for n := 3; n < count; n++ {
		add(fmt.Sprintf("样例%d", n), "Example", "CASTER", 2)
	}
	chars, _ := json.Marshal(characters)
	level := `{"name":"样本","skillType":"MANUAL","spData":{"spType":"INCREASE_WITH_TIME","spCost":30,"initSp":10}}`
	skill := `{"levels":[` + strings.TrimSuffix(strings.Repeat(level+",", 10), ",") + `]}`
	return map[string][]byte{
		"character_table.json": chars,
		"skill_table.json":     []byte(`{"A":` + skill + `,"B":` + skill + `}`),
		"uniequip_table.json":  []byte(`{"subProfDict":{"caster":{"subProfessionName":"中坚术师"}}}`),
	}
}

func serve(t *testing.T, sha string, date time.Time, tables map[string][]byte, corrupt bool) (source, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/commits" {
			if r.URL.Query().Get("path") != directory {
				t.Error("wrong region")
			}
			fmt.Fprintf(w, `[{"sha":%q,"commit":{"committer":{"date":%q}}}]`, sha, date.Format(time.RFC3339))
			return
		}
		if r.URL.Query().Get("ref") != sha {
			t.Error("unversioned request")
		}
		if r.URL.Path == "/contents/"+directory {
			var files []map[string]string
			for name, raw := range tables {
				hash := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(raw))), raw...))
				files = append(files, map[string]string{"name": name, "sha": fmt.Sprintf("%x", hash)})
			}
			json.NewEncoder(w).Encode(files)
			return
		}
		if corrupt {
			fmt.Fprint(w, "truncated")
			return
		}
		w.Write(tables[filepath.Base(r.URL.Path)])
	}))
	t.Cleanup(server.Close)
	return source{server.URL, server.Client()}, &calls
}

func TestRefreshAndFallback(t *testing.T) {
	dir := t.TempDir()
	m := New(dir)
	items, err := m.Load()
	if err != nil {
		t.Fatal(err)
	}
	builtin := m.Revision()
	date := m.active.Date.Add(time.Hour)
	tables := fixtures(len(items))
	s, calls := serve(t, strings.Repeat("a", 40), date, tables, false)
	m.source = s
	if ok, err := m.Refresh(t.Context()); !ok || err != nil || calls.Load() != 5 {
		t.Fatal(err, ok, calls.Load())
	}
	if !bytes.Contains(m.active.body, []byte("初始10/消耗30技力")) {
		t.Fatal("lost skill stats")
	}
	loaded := New(dir)
	updated, err := loaded.Load()
	if err != nil || loaded.Revision() != m.Revision() || len(updated) <= len(items) {
		t.Fatal(err, "did not reload snapshot or guides")
	}
	if ok, err := m.Refresh(t.Context()); ok || err != nil || calls.Load() != 6 {
		t.Fatal(err, "unchanged version must fetch only commit")
	}
	s, calls = serve(t, strings.Repeat("b", 40), date.Add(time.Hour), tables, false)
	m.source = s
	if changed, err := m.Refresh(t.Context()); changed || err != nil || calls.Load() != 2 {
		t.Fatal(err, "unrelated commit downloaded tables")
	}
	active := m.Revision()
	raw, err := os.ReadFile(m.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		date    time.Time
		tables  map[string][]byte
		corrupt bool
	}{
		{"older", date, tables, false},
		{"bad blob", date.Add(2 * time.Hour), fixtures(450), true},
		{"missing table", date.Add(2 * time.Hour), nil, false},
		{"unexpected loss", date.Add(2 * time.Hour), fixtures(401), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m.source, _ = serve(t, strings.Repeat("c", 40), test.date, test.tables, test.corrupt)
			ok, err := m.Refresh(t.Context())
			after, readErr := os.ReadFile(m.path)
			if err == nil || ok || m.Revision() != active || readErr != nil || !bytes.Equal(raw, after) {
				t.Fatalf("invalid data published: %v %v", ok, err)
			}
		})
	}
	if err := os.WriteFile(m.path, raw[:len(raw)-2], 0600); err != nil {
		t.Fatal(err)
	}
	fallback := New(dir)
	if _, err := fallback.Load(); err != nil || fallback.Revision() != builtin {
		t.Fatal("corrupt snapshot must fall back to embedded copy", err)
	}
}

func TestRejectMalformedInput(t *testing.T) {
	for _, s := range []string{"", "</tag>", "技能\n# 伪造条目", "名\x00称", "\uFFFD"} {
		if validLabel(s) {
			t.Errorf("accepted %q", s)
		}
	}
	if _, err := Build(t.Context(), "main"); err == nil {
		t.Fatal("mutable ref accepted")
	}
}
