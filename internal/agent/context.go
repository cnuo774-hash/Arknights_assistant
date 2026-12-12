package agent

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/cnuo774-hash/Arknights_assistant/internal/provider"
	"github.com/cnuo774-hash/Arknights_assistant/internal/rag"
	"github.com/cnuo774-hash/Arknights_assistant/internal/session"
	"github.com/tiktoken-go/tokenizer/codec"
)

const (
	evidenceBudget = 768
	historyBudget  = 768
)

var encoding = sync.OnceValue(codec.NewO200kBase)

// We use one offline reference encoding across providers. This measures prompt
// text, excluding provider-specific message framing, thinking and response tokens.
func tokens(text string) int {
	count, err := encoding().Count(text)
	if err != nil {
		return len(text)
	}
	return count
}

func inputTokens(system string, messages []provider.Message) int {
	total := tokens(system)
	for _, message := range messages {
		total += tokens(message.Content)
	}
	return total
}

// Keep full passages and assign numbers only after the passage fits. Sources
// displayed to the user must correspond to the exact text sent to the model.
func Evidence(chunks []rag.Chunk) ([]session.Source, string) {
	var sources []session.Source
	byURL := map[string]int{}
	seen := map[string]bool{}
	var evidence strings.Builder
	remaining := evidenceBudget
	for _, chunk := range chunks {
		if seen[chunk.Text] || strings.TrimSpace(chunk.Text) == "" {
			continue
		}
		number, known := byURL[chunk.URL]
		if !known {
			number = len(sources) + 1
		}
		fragment := fmt.Sprintf("\n[%d] %s\n%s\n", number, chunk.Title, chunk.Text)
		cost := tokens(fragment)
		if cost > remaining {
			continue
		}
		remaining -= cost
		seen[chunk.Text] = true
		if !known {
			sources = append(sources, session.Source{Title: chunk.Title, URL: chunk.URL})
			byURL[chunk.URL] = number
		}
		evidence.WriteString(fragment)
	}
	if len(sources) == 0 {
		return sources, "此次检索未找到可信资料。"
	}
	return sources, evidence.String()
}

// fitText is used only for previous messages. Bound work before tokenizing old
// imports, then trim along token boundaries without splitting a UTF-8 sequence.
func fitText(text string, limit int) string {
	if len(text) > limit*8 {
		text = text[:limit*8]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		text += "…"
	}
	_, pieces, err := encoding().Encode(text)
	if err != nil {
		return ""
	}
	if len(pieces) <= limit {
		return text
	}
	for n := limit - 1; n > 0; n-- {
		head := strings.Join(pieces[:n], "")
		if utf8.ValidString(head) && tokens(head+"…") <= limit {
			return head + "…"
		}
	}
	return ""
}

func modelHistory(history []session.Message, question string) []provider.Message {
	remaining, maxTurns := historyBudget, 3
	if !followup(question) {
		// Keep a short preceding turn for implicit constraints, e.g. a player's roster.
		remaining, maxTurns = 256, 1
	}
	var reversed []provider.Message
	for i := len(history) - 1; i > 0 && len(reversed) < 2*maxTurns && remaining >= 32; i-- {
		reply, user := history[i], history[i-1]
		if reply.Role != "assistant" || user.Role != "user" ||
			reply.Status != "" || user.Status != "" || user.Content == "" || reply.Content == "" {
			continue
		}
		prompt := fitText(user.Content, min(160, remaining/2))
		answer := fitText(reply.Content, min(320, remaining-tokens(prompt)))
		if prompt == "" || answer == "" {
			continue
		}
		reversed = append(reversed,
			provider.Message{Role: "assistant", Content: answer},
			provider.Message{Role: "user", Content: prompt})
		remaining -= tokens(prompt) + tokens(answer)
		i--
	}
	slices.Reverse(reversed)
	return append(reversed, provider.Message{Role: "user", Content: question})
}
