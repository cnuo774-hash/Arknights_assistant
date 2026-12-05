package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Model struct{ Endpoint }

func (m Model) Stream(ctx context.Context, system string, messages []Message, emit func(string)) error {
	var path string
	var body any
	switch m.Provider {
	case "anthropic":
		path = "/messages"
		body = map[string]any{"model": m.Model, "system": system, "messages": messages, "max_tokens": 4096, "stream": true}
	case "gemini":
		path = "/models/" + url.PathEscape(strings.TrimPrefix(m.Model, "models/")) + ":streamGenerateContent?alt=sse"
		contents := make([]geminiContent, 0, len(messages))
		for _, msg := range messages {
			role := "user"
			if msg.Role == "assistant" {
				role = "model"
			}
			contents = append(contents, geminiContent{Role: role, Parts: []geminiPart{{Text: msg.Content}}})
		}
		body = map[string]any{"systemInstruction": geminiContent{Parts: []geminiPart{{Text: system}}}, "contents": contents}
	default:
		path = "/chat/completions"
		if m.Provider == "ollama" {
			path = "/chat"
		}
		full := append([]Message{{Role: "system", Content: system}}, messages...)
		body = map[string]any{"model": m.Model, "messages": full, "stream": true}
	}
	res, err := request(ctx, m.Endpoint, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	hasText := false
	consume := func(data string) (bool, error) {
		var text string
		var done bool
		var err error
		switch m.Provider {
		case "anthropic":
			text, done, err = anthropicDelta(data)
		case "gemini":
			text, done, err = geminiDelta(data)
		case "ollama":
			text, done, err = ollamaDelta(data)
		default:
			text, done, err = openAIDelta(data)
		}
		if text != "" {
			hasText = true
			emit(text)
		}
		return done, err
	}
	if err := readStream(res.Body, m.Provider != "ollama", consume); err != nil {
		return err
	}
	if !hasText {
		return errors.New("模型没有返回可显示的内容")
	}
	return nil
}

func readStream(body io.Reader, sse bool, consume func(string) (bool, error)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 32<<10), 4<<20)
	var parts []string
	for scanner.Scan() {
		line := scanner.Text()
		if !sse && strings.TrimSpace(line) == "" {
			continue
		}
		if sse {
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				parts = append(parts, strings.TrimPrefix(value, " "))
			}
			if line != "" || len(parts) == 0 {
				continue
			}
			line = strings.Join(parts, "\n")
			parts = parts[:0]
		}
		done, err := consume(line)
		if err != nil || done {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(parts) > 0 {
		if done, err := consume(strings.Join(parts, "\n")); done || err != nil {
			return err
		}
	}
	return errors.New("模型输出流意外中断")
}

func openAIDelta(data string) (string, bool, error) {
	if strings.TrimSpace(data) == "[DONE]" {
		return "", true, nil
	}
	var item struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Delta        Message `json:"delta"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := decodeEvent(data, &item); err != nil {
		return "", false, err
	}
	if hasError(item.Error) {
		return "", false, errors.New("模型服务报告流式请求失败")
	}
	if len(item.Choices) == 0 {
		return "", false, nil
	}
	first := item.Choices[0]
	if first.FinishReason == "content_filter" {
		return "", false, errors.New("模型过滤了生成内容")
	}
	return first.Delta.Content, first.FinishReason != "", nil
}

func anthropicDelta(data string) (string, bool, error) {
	var item struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	}
	if err := decodeEvent(data, &item); err != nil {
		return "", false, err
	}
	switch item.Type {
	case "error":
		return "", false, errors.New("Anthropic 报告流式请求失败")
	case "message_stop":
		return "", true, nil
	case "content_block_delta":
		if item.Delta.Type == "text_delta" {
			return item.Delta.Text, false, nil
		}
	}
	return "", false, nil
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

func geminiDelta(data string) (string, bool, error) {
	var item struct {
		Error          json.RawMessage `json:"error"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			Content      geminiContent `json:"content"`
			FinishReason string        `json:"finishReason"`
		} `json:"candidates"`
	}
	if err := decodeEvent(data, &item); err != nil {
		return "", false, err
	}
	if hasError(item.Error) || item.PromptFeedback.BlockReason != "" {
		return "", false, errors.New("Gemini 无法生成这条回复")
	}
	if len(item.Candidates) == 0 {
		return "", false, nil
	}
	first := item.Candidates[0]
	if first.FinishReason == "SAFETY" || first.FinishReason == "RECITATION" {
		return "", false, errors.New("Gemini 过滤了生成内容")
	}
	var text strings.Builder
	for _, part := range first.Content.Parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	return text.String(), first.FinishReason != "" && first.FinishReason != "FINISH_REASON_UNSPECIFIED", nil
}

func ollamaDelta(data string) (string, bool, error) {
	var item struct {
		Error   json.RawMessage `json:"error"`
		Message Message         `json:"message"`
		Done    bool            `json:"done"`
	}
	if err := decodeEvent(data, &item); err != nil {
		return "", false, err
	}
	if hasError(item.Error) {
		return "", false, errors.New("Ollama 报告流式请求失败")
	}
	return item.Message.Content, item.Done, nil
}

func decodeEvent(data string, target any) error {
	if err := json.Unmarshal([]byte(data), target); err != nil {
		return fmt.Errorf("无法解析模型流事件：%w", err)
	}
	return nil
}

func hasError(data json.RawMessage) bool { return len(data) != 0 && string(data) != "null" }
