package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Telegram Bot API message limit (text mode).
const telegramMaxRunes = 4096

const defaultTelegramBaseURL = "https://api.telegram.org"

// Telegram sends notifications via the Bot API sendMessage method.
type Telegram struct {
	BotToken string
	ChatID   string
	// BaseURL is injectable for tests; production uses the
	// official api.telegram.org endpoint.
	BaseURL    string
	HTTPClient interface {
		Do(*http.Request) (*http.Response, error)
	}
}

func (t *Telegram) Type() string { return ChannelTelegram }

func (t *Telegram) Validate() error {
	if strings.TrimSpace(t.BotToken) == "" {
		return errors.New("telegram bot token is empty")
	}
	if strings.TrimSpace(t.ChatID) == "" {
		return errors.New("telegram chat id is empty")
	}
	return nil
}

func (t *Telegram) Test(ctx context.Context) error {
	return t.sendText(ctx, "CoreView test notification\nTelegram delivery from CoreView works.")
}

func (t *Telegram) Send(ctx context.Context, msg Message) error {
	return t.sendText(ctx, msg.Text())
}

type telegramRequest struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

type telegramErrorResponse struct {
	OK          bool   `json:"ok"`
	ErrorCode   int    `json:"error_code"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (t *Telegram) sendText(ctx context.Context, text string) error {
	if err := t.Validate(); err != nil {
		return err
	}
	base := t.BaseURL
	if base == "" {
		base = defaultTelegramBaseURL
	}
	url := strings.TrimRight(base, "/") + "/bot" + t.BotToken + "/sendMessage"
	client := t.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	for _, chunk := range chunkText(text, telegramMaxRunes) {
		payload, err := json.Marshal(telegramRequest{ChatID: t.ChatID, Text: chunk})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		var apiErr telegramErrorResponse
		_ = json.Unmarshal(body, &apiErr)
		if resp.StatusCode == http.StatusTooManyRequests || apiErr.Parameters.RetryAfter > 0 {
			retryAfter := time.Duration(apiErr.Parameters.RetryAfter) * time.Second
			desc := apiErr.Description
			if desc == "" {
				desc = "telegram rate limited"
			}
			return &RateLimitedError{RetryAfter: retryAfter, Err: errors.New(desc)}
		}
		if resp.StatusCode != http.StatusOK || (len(body) > 0 && !apiErr.OK && apiErr.ErrorCode != 0) {
			desc := apiErr.Description
			if desc == "" {
				desc = fmt.Sprintf("telegram HTTP %d", resp.StatusCode)
			}
			return errors.New(desc)
		}
	}
	return nil
}

// chunkText splits s into chunks of at most max runes, preferring
// newline then space boundaries past the halfway point.
func chunkText(s string, max int) []string {
	runes := []rune(s)
	if len(runes) <= max {
		return []string{s}
	}
	var out []string
	for len(runes) > max {
		cut := max
		for i := max - 1; i > max/2; i-- {
			if runes[i] == '\n' || runes[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, string(runes[:cut]))
		rest := runes[cut:]
		if len(rest) > 0 && (rest[0] == '\n' || rest[0] == ' ') {
			rest = rest[1:]
		}
		runes = rest
	}
	if len(runes) > 0 {
		out = append(out, string(runes))
	}
	return out
}
