package notify

import (
	"context"
	"net"
	"net/smtp"
	"strings"
	"testing"
	"time"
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

func TestSMTPHeaderAndMIMEInjectionPreventionAndContextCancel(t *testing.T) {
	badHeader := &SMTP{Host: "smtp.example.com", From: "a@b.c\r\nBcc: evil@x.y", To: []string{"ops@example.com"}}
	if err := badHeader.Validate(); err == nil {
		t.Fatal("CRLF in From accepted")
	}
	badTo := &SMTP{Host: "smtp.example.com", From: "a@b.c", To: []string{"ops@example.com\nBcc: evil@x.y"}}
	if err := badTo.Validate(); err == nil {
		t.Fatal("LF in To accepted")
	}

	var gotA, gotB []byte
	ch := &SMTP{
		Host: "smtp.example.com", From: "coreview@example.com", To: []string{"ops@example.com"},
		SendMail: func(addr string, auth smtp.Auth, from string, to []string, msg []byte) error {
			if gotA == nil {
				gotA = msg
			} else {
				gotB = msg
			}
			return nil
		},
	}
	err := ch.Send(context.Background(), Message{
		Title: "Alert\r\nBcc: evil@example.com",
		Body:  "dev\r\n--coreview-boundary\r\nContent-Type: text/html\r\n\r\n<script>1</script>",
		HTML:  "<p>safe</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(context.Background(), Message{Title: "second", Body: "b", HTML: "<p>h</p>"}); err != nil {
		t.Fatal(err)
	}
	headers, _, _ := strings.Cut(string(gotA), "\r\n\r\n")
	if strings.Contains(headers, "\nBcc:") || strings.Contains(headers, "\rBcc:") {
		t.Fatalf("header injection in Subject:\n%s", headers)
	}
	if strings.Contains(headers, "coreview-boundary") || headers == strings.SplitN(string(gotB), "\r\n\r\n", 2)[0] {
		t.Fatalf("MIME boundary is static instead of random:\n%s", headers)
	}

	// Verify real dialer respects context cancellation when relay hangs.
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			defer conn.Close()
			<-time.After(2 * time.Second)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	hanging := &SMTP{Host: "127.0.0.1", Port: port, From: "a@b.c", To: []string{"d@e.f"}}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := hanging.Send(ctx, Message{Title: "t", Body: "b"}); err == nil {
		t.Fatal("hanging SMTP relay succeeded")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("SMTP Send did not honor context deadline (took %v)", time.Since(start))
	}
}
