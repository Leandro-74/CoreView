package notify

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
)

// SMTP sends notifications through an operator-provided external
// relay (STARTTLS expected). CoreView is only an SMTP client —
// never an embedded mail server.
type SMTP struct {
	Host     string
	Port     int // 0 means 587
	Username string
	Password string
	From     string
	To       []string
	// SendMail is injectable for tests; production uses net/smtp.
	SendMail func(addr string, auth smtp.Auth, from string, to []string, msg []byte) error
}

func (s *SMTP) Type() string { return ChannelSMTP }

func (s *SMTP) port() int {
	if s.Port == 0 {
		return 587
	}
	return s.Port
}

func (s *SMTP) Validate() error {
	if strings.TrimSpace(s.Host) == "" {
		return errors.New("smtp host is empty")
	}
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("smtp port %d out of range", s.Port)
	}
	if strings.TrimSpace(s.From) == "" || !strings.Contains(s.From, "@") {
		return errors.New("smtp from must be an email address")
	}
	if len(s.To) == 0 {
		return errors.New("smtp to is empty")
	}
	for _, to := range s.To {
		if strings.TrimSpace(to) == "" || !strings.Contains(to, "@") {
			return errors.New("smtp to must contain email addresses")
		}
	}
	if s.Username != "" && s.Password == "" {
		return errors.New("smtp username set without password")
	}
	return nil
}

func (s *SMTP) auth() smtp.Auth {
	if s.Username == "" {
		return nil
	}
	return smtp.PlainAuth("", s.Username, s.Password, s.Host)
}

func (s *SMTP) Test(ctx context.Context) error {
	return s.Send(ctx, Message{Title: "CoreView test notification", Body: "SMTP delivery from CoreView works."})
}

func (s *SMTP) Send(ctx context.Context, msg Message) error {
	if err := s.Validate(); err != nil {
		return err
	}
	body := msg.Body
	if body == "" {
		body = msg.Title
	}
	var raw string
	if msg.HTML != "" {
		boundary := "coreview-boundary"
		raw = fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n"+
			"MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n"+
			"--%s\r\nContent-Type: text/plain; charset=\"utf-8\"\r\n\r\n%s\r\n"+
			"--%s\r\nContent-Type: text/html; charset=\"utf-8\"\r\n\r\n%s\r\n--%s--\r\n",
			s.From, strings.Join(s.To, ", "), msg.Title, boundary,
			boundary, body, boundary, msg.HTML, boundary)
	} else {
		raw = fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n"+
			"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=\"utf-8\"\r\n\r\n%s",
			s.From, strings.Join(s.To, ", "), msg.Title, body)
	}
	send := s.SendMail
	if send == nil {
		send = smtp.SendMail
	}
	addr := net.JoinHostPort(s.Host, fmt.Sprint(s.port()))
	return send(addr, s.auth(), s.From, s.To, []byte(raw))
}
