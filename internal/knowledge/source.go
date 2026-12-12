package knowledge

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	repository = "https://api.github.com/repos/Kengxxiao/ArknightsGameData"
	directory  = "zh_CN/gamedata/excel"
	timeout    = 90 * time.Second
)

var (
	gitID      = regexp.MustCompile("^[a-f0-9]{40}$")
	tableNames = [...]string{"character_table.json", "skill_table.json", "uniequip_table.json"}
)

type source struct {
	base   string
	client *http.Client
}

func upstream() source {
	return source{repository, &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s source) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.raw+json")
	req.Header.Set("User-Agent", "ArknightsAssistant-Knowledge")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 资料源返回 HTTP %d", res.StatusCode)
	}
	if res.ContentLength > limit {
		return nil, errors.New("资料文件超出大小限制")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit || !utf8.Valid(data) {
		return nil, errors.New("资料文件过大或编码无效")
	}
	return data, nil
}

type commit struct {
	SHA    string
	Commit struct{ Committer struct{ Date time.Time } }
}

func (s source) resolve(ctx context.Context, revision string) (commit, error) {
	path := "/commits?path=" + url.QueryEscape(directory) + "&per_page=1"
	if revision != "" {
		if !gitID.MatchString(revision) {
			return commit{}, errors.New("请指定完整的 40 位 Git 提交 ID")
		}
		path = "/commits/" + revision
	}
	raw, err := s.get(ctx, path, 4<<20)
	if err != nil {
		return commit{}, err
	}
	var current commit
	if revision == "" {
		var commits []commit
		if json.Unmarshal(raw, &commits) != nil || len(commits) != 1 {
			return commit{}, errors.New("无法解析国服资料版本")
		}
		current = commits[0]
	} else if json.Unmarshal(raw, &current) != nil || current.SHA != revision {
		return commit{}, errors.New("资料版本与指定提交不符")
	}
	if !gitID.MatchString(current.SHA) || current.Commit.Committer.Date.IsZero() {
		return commit{}, errors.New("资料版本不完整")
	}
	return current, nil
}

func (s source) tableIDs(ctx context.Context, revision string) (map[string]string, string, error) {
	raw, err := s.get(ctx, "/contents/"+directory+"?ref="+revision, 2<<20)
	if err != nil {
		return nil, "", err
	}
	var files []struct{ Name, SHA string }
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, "", err
	}
	ids := make(map[string]string)
	for _, file := range files {
		ids[file.Name] = file.SHA
	}
	var hashes []string
	for _, name := range tableNames {
		id := ids[name]
		if !gitID.MatchString(id) {
			return nil, "", fmt.Errorf("目录清单缺失 %s", name)
		}
		hashes = append(hashes, id)
	}
	return ids, fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(hashes, "\n")))), nil
}

func (s source) tables(ctx context.Context, revision string, ids map[string]string) (string, error) {
	var characters map[string]character
	var skills map[string]skill
	var classes branches
	outputs := []any{&characters, &skills, &classes}
	for i, name := range tableNames {
		raw, err := s.get(ctx, "/contents/"+directory+"/"+name+"?ref="+revision, 40<<20)
		if err != nil {
			return "", fmt.Errorf("%s：%w", name, err)
		}
		// GitHub's directory listing supplies Git blob IDs for the pinned revision.
		hash := sha1.New()
		fmt.Fprintf(hash, "blob %d\x00", len(raw))
		hash.Write(raw)
		if fmt.Sprintf("%x", hash.Sum(nil)) != ids[name] {
			return "", fmt.Errorf("%s 内容校验失败", name)
		}
		if err := json.Unmarshal(raw, outputs[i]); err != nil {
			return "", fmt.Errorf("%s 格式异常：%w", name, err)
		}
	}
	return buildOperators(characters, skills, classes)
}
