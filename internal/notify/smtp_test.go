package notify

import (
	"context"
	"net/smtp"
	"strings"
	"testing"
)

func TestSMTPValidateAndSendViaFakeRelay(t *testing.T) {
	var gotAddr, gotFrom string
	var gotTo []string
	var gotMsg []byte
	var gotAuth smtp.Auth
	ch := &SMTP{
		Host: "smtp.example.com", Username: "u", Password: "p",
		From: "coreview@example.com", To: []string{"ops@example.com"},
		SendMail: func(addr string, auth smtp.Auth, from string, to []string, msg []byte) error {
			gotAddr, gotFrom, gotTo, gotMsg, gotAuth = addr, from, to, msg, auth
			return nil
		},
	}
	if err := ch.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(context.Background(), Message{Title: "[CRITICAL] down", Body: "silent"}); err != nil {
		t.Fatal(err)
	}
	if gotAddr != "smtp.example.com:587" || gotFrom != "coreview@example.com" ||
		len(gotTo) != 1 || gotAuth == nil {
		t.Fatalf("addr=%q from=%q to=%v auth nil=%v", gotAddr, gotFrom, gotTo, gotAuth == nil)
	}
	text := string(gotMsg)
	if !strings.Contains(text, "Subject: [CRITICAL] down") || !strings.Contains(text, "silent") {
		t.Fatalf("message = %q", text)
	}

	invalid := []*SMTP{
		{From: "a@b.c", To: []string{"d@e.f"}},                           // no host
		{Host: "h", To: []string{"d@e.f"}},                               // no from
		{Host: "h", From: "a@b.c"},                                       // no to
		{Host: "h", From: "a@b.c", To: []string{"d@e.f"}, Username: "u"}, // no password
		{Host: "h", Port: 70000, From: "a@b.c", To: []string{"d@e.f"}},   // bad port
	}
	for i, bad := range invalid {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid config %d validated", i)
		}
	}
}

func TestSMTPMultipartAlternative(t *testing.T) {
	var gotMsg []byte
	ch := &SMTP{Host: "smtp.example.com", From: "coreview@example.com",
		To: []string{"ops@example.com"},
		SendMail: func(addr string, auth smtp.Auth, from string, to []string, msg []byte) error {
			gotMsg = msg
			return nil
		}}
	err := ch.Send(context.Background(), Message{Title: "digest", Body: "plain body", HTML: "<p>html body</p>"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(gotMsg)
	for _, want := range []string{"multipart/alternative", "text/plain", "plain body", "text/html", "<p>html body</p>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("multipart missing %q:\n%s", want, text)
		}
	}
}
