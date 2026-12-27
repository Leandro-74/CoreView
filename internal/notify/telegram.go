package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Telegram Bot API message limit (text mode).
const telegramMaxRunes = 4096

const defaultTelegramBaseURL = "https://api.telegram.org"

var noRedirectClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func redactURLError(channel string, err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s %s failed: %w", channel, ue.Op, ue.Err)
	}
	return err
}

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
	tok := strings.TrimSpace(t.BotToken)
	if tok == "" {
		return errors.New("telegram bot token is empty")
	}
	if tok != t.BotToken || strings.ContainsAny(tok, " \t\r\n/?#@\\") {
		return errors.New("telegram bot token contains invalid characters")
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
	endpoint := strings.TrimRight(base, "/") + "/bot" + t.BotToken + "/sendMessage"
	client := t.HTTPClient
	if client == nil {
		client = noRedirectClient
	}
	for _, chunk := range chunkText(text, telegramMaxRunes) {
		payload, err := json.Marshal(telegramRequest{ChatID: t.ChatID, Text: chunk})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return redactURLError("telegram", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return redactURLError("telegram", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		var apiErr telegramErrorResponse
		decodeErr := json.Unmarshal(body, &apiErr)
		if resp.StatusCode == http.StatusTooManyRequests || apiErr.Parameters.RetryAfter > 0 {
			retryAfter := time.Duration(apiErr.Parameters.RetryAfter) * time.Second
			desc := apiErr.Description
			if desc == "" {
				desc = "telegram rate limited"
			}
			return &RateLimitedError{RetryAfter: retryAfter, Err: errors.New(desc)}
		}
		if resp.StatusCode != http.StatusOK || decodeErr != nil || !apiErr.OK {
			desc := apiErr.Description
			if desc == "" {
				if resp.StatusCode != http.StatusOK {
					desc = fmt.Sprintf("telegram HTTP %d", resp.StatusCode)
				} else {
					desc = "telegram invalid response"
				}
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
