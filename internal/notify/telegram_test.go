package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type telegramFake struct {
	texts []string
	mode  string // ok | rate | error
}

func (f *telegramFake) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req telegramRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.texts = append(f.texts, req.Text)
		switch f.mode {
		case "rate":
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":7}}`)
		case "error":
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"ok":false,"error_code":500,"description":"Internal Server Error"}`)
		default:
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
		}
	})
}

func TestTelegramChunkingAndRetryAfter(t *testing.T) {
	fake := &telegramFake{mode: "ok"}
	ts := httptest.NewServer(fake.handler())
	defer ts.Close()
	tg := &Telegram{BotToken: "tok", ChatID: "123", BaseURL: ts.URL}
	long := strings.Repeat("word ", 1200) // ~6000 runes, forces 2 chunks
	if err := tg.Send(context.Background(), Message{Title: "T", Body: long}); err != nil {
		t.Fatal(err)
	}
	if len(fake.texts) < 2 {
		t.Fatalf("chunks = %d, want >= 2", len(fake.texts))
	}
	for _, text := range fake.texts {
		if len([]rune(text)) > telegramMaxRunes {
			t.Fatalf("chunk runes = %d over limit", len([]rune(text)))
		}
	}

	fake.mode = "rate"
	err := tg.Send(context.Background(), Message{Title: "x"})
	var rl *RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != 7*time.Second {
		t.Fatalf("rate limit err = %v, want RateLimitedError 7s", err)
	}

	fake.mode = "error"
	err = tg.Send(context.Background(), Message{Title: "x"})
	if err == nil {
		t.Fatal("server error accepted")
	}
	var notRL *RateLimitedError
	if errors.As(err, &notRL) {
		t.Fatalf("500 mapped to rate limited: %v", err)
	}
	if err := (&Telegram{}).Validate(); err == nil {
		t.Fatal("empty telegram config validated")
	}
}

func TestChunkTextBoundaries(t *testing.T) {
	s := strings.Repeat("a", 4000) + "\n" + strings.Repeat("b", 500)
	chunks := chunkText(s, telegramMaxRunes)
	if len(chunks) != 2 || strings.Contains(chunks[0], "\n") {
		t.Fatalf("chunks = %d first len=%d", len(chunks), len([]rune(chunks[0])))
	}
	if got := chunkText("short", telegramMaxRunes); len(got) != 1 || got[0] != "short" {
		t.Fatalf("short chunks = %v", got)
	}
}

func TestTelegramRedactsTokenAndRejectsNonJSON200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `<html>proxy page</html>`)
	}))
	defer ts.Close()

	tg := &Telegram{BotToken: "123456:SUPERSECRET_BOT_TOKEN", ChatID: "123", BaseURL: ts.URL}
	if err := tg.Send(context.Background(), Message{Title: "T"}); err == nil {
		t.Fatal("non-JSON HTTP 200 accepted as Telegram success")
	}

	dead := &Telegram{BotToken: "123456:SUPERSECRET_BOT_TOKEN", ChatID: "123", BaseURL: "http://127.0.0.1:1"}
	err := dead.Send(context.Background(), Message{Title: "T"})
	if err == nil {
		t.Fatal("expected dial error")
	}
	if strings.Contains(err.Error(), "SUPERSECRET_BOT_TOKEN") {
		t.Fatalf("telegram error leaked bot token: %v", err)
	}
}
