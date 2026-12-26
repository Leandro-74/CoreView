package notify

import (
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadRegistryFromEnv(t *testing.T) {
	r, err := LoadRegistry(envFrom(nil))
	if err != nil || len(r.Types()) != 0 {
		t.Fatalf("empty env registry = %v, %v", r.Types(), err)
	}
	r, err = LoadRegistry(envFrom(map[string]string{
		"COREVIEW_TELEGRAM_BOT_TOKEN": "tok",
		"COREVIEW_TELEGRAM_CHAT_ID":   "42",
		"COREVIEW_SMTP_HOST":          "smtp.example.com",
		"COREVIEW_SMTP_FROM":          "coreview@example.com",
		"COREVIEW_SMTP_TO":            "ops@example.com, oncall@example.com",
		"COREVIEW_WEBHOOK_URL":        "https://hooks.example.com/coreview",
		"COREVIEW_WEBHOOK_SECRET":     "s3cr3t",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(r.Types(), ",")
	if want != "telegram,smtp,webhook" {
		t.Fatalf("types = %s", want)
	}
	smtpCh, _ := r.Get(ChannelSMTP)
	if got := smtpCh.(*SMTP).To; len(got) != 2 {
		t.Fatalf("smtp recipients = %v, want split list", got)
	}
}

func TestLoadRegistryRejectsPartialConfig(t *testing.T) {
	if _, err := LoadRegistry(envFrom(map[string]string{
		"COREVIEW_TELEGRAM_BOT_TOKEN": "tok",
	})); err == nil {
		t.Fatal("telegram token without chat id accepted")
	}
	if _, err := LoadRegistry(envFrom(map[string]string{
		"COREVIEW_SMTP_HOST": "smtp.example.com",
	})); err == nil {
		t.Fatal("smtp host without from/to accepted")
	}
	if _, err := LoadRegistry(envFrom(map[string]string{
		"COREVIEW_SMTP_PORT": "not-a-port",
		"COREVIEW_SMTP_HOST": "h", "COREVIEW_SMTP_FROM": "a@b.c", "COREVIEW_SMTP_TO": "d@e.f",
	})); err == nil {
		t.Fatal("bogus smtp port accepted")
	}
	if _, err := LoadRegistry(envFrom(map[string]string{
		"COREVIEW_WEBHOOK_URL": "https://hooks.example.com/x",
	})); err == nil {
		t.Fatal("webhook without secret accepted")
	}
	if _, err := LoadRegistry(envFrom(map[string]string{
		"COREVIEW_WEBHOOK_SECRET": "s3cr3t",
	})); err == nil {
		t.Fatal("webhook secret without url accepted")
	}
}
