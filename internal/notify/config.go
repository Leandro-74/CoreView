package notify

import (
	"fmt"
	"strconv"
	"strings"
)

// LoadRegistry builds the configured channels from environment
// variables (secrets live only in the operator's local env/.env,
// never in the database or logs):
//
//	COREVIEW_TELEGRAM_BOT_TOKEN + COREVIEW_TELEGRAM_CHAT_ID
//	COREVIEW_SMTP_HOST/PORT/USERNAME/PASSWORD/FROM/TO
//	COREVIEW_WEBHOOK_URL + COREVIEW_WEBHOOK_SECRET
//	COREVIEW_WEBHOOK_ALLOW_PRIVATE=1  (trusted LAN receivers only)
//
// A channel is enabled only when fully configured; a partially
// configured channel is a startup error, not a silent skip.
func LoadRegistry(getenv func(string) string) (*Registry, error) {
	var channels []Channel

	token := getenv("COREVIEW_TELEGRAM_BOT_TOKEN")
	chatID := getenv("COREVIEW_TELEGRAM_CHAT_ID")
	if token != "" || chatID != "" {
		if token == "" || chatID == "" {
			return nil, fmt.Errorf("COREVIEW_TELEGRAM_BOT_TOKEN and COREVIEW_TELEGRAM_CHAT_ID must be set together")
		}
		channels = append(channels, &Telegram{BotToken: token, ChatID: chatID})
	}

	smtpVars := []string{"COREVIEW_SMTP_HOST", "COREVIEW_SMTP_PORT",
		"COREVIEW_SMTP_USERNAME", "COREVIEW_SMTP_PASSWORD",
		"COREVIEW_SMTP_FROM", "COREVIEW_SMTP_TO"}
	anySMTP := false
	for _, name := range smtpVars {
		if getenv(name) != "" {
			anySMTP = true
		}
	}
	if anySMTP {
		var tos []string
		for _, part := range strings.Split(getenv("COREVIEW_SMTP_TO"), ",") {
			if v := strings.TrimSpace(part); v != "" {
				tos = append(tos, v)
			}
		}
		port := 0
		if raw := getenv("COREVIEW_SMTP_PORT"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("COREVIEW_SMTP_PORT: %w", err)
			}
			port = n
		}
		channels = append(channels, &SMTP{
			Host: getenv("COREVIEW_SMTP_HOST"), Port: port,
			Username: getenv("COREVIEW_SMTP_USERNAME"),
			Password: getenv("COREVIEW_SMTP_PASSWORD"),
			From:     getenv("COREVIEW_SMTP_FROM"), To: tos,
		})
	}

	whURL := getenv("COREVIEW_WEBHOOK_URL")
	whSecret := getenv("COREVIEW_WEBHOOK_SECRET")
	whPrivate := getenv("COREVIEW_WEBHOOK_ALLOW_PRIVATE")
	if whURL != "" || whSecret != "" || whPrivate != "" {
		channels = append(channels, &Webhook{
			URL:          whURL,
			Secret:       whSecret,
			AllowPrivate: whPrivate == "1",
		})
	}

	registry := NewRegistry(channels...)
	if err := registry.Validate(); err != nil {
		return nil, err
	}
	return registry, nil
}
