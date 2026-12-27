package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
)

// SMTP sends notifications through an operator-provided external
// relay (STARTTLS or port 465 implicit TLS expected). CoreView is
// only an SMTP client — never an embedded mail server.
type SMTP struct {
	Host     string
	Port     int // 0 means 587
	Username string
	Password string
	From     string
	To       []string
	// SendMail is injectable for tests; production dials with ctx.
	SendMail func(addr string, auth smtp.Auth, from string, to []string, msg []byte) error
}

func (s *SMTP) Type() string { return ChannelSMTP }

func (s *SMTP) port() int {
	if s.Port == 0 {
		return 587
	}
	return s.Port
}

func hasHeaderControl(v string) bool {
	return strings.ContainsAny(v, "\r\n\x00")
}

func sanitizeHeaderValue(v string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, v)
}

func (s *SMTP) Validate() error {
	if strings.TrimSpace(s.Host) == "" || hasHeaderControl(s.Host) {
		return errors.New("smtp host is invalid")
	}
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("smtp port %d out of range", s.Port)
	}
	if strings.TrimSpace(s.From) == "" || !strings.Contains(s.From, "@") || hasHeaderControl(s.From) {
		return errors.New("smtp from must be a valid email address")
	}
	if len(s.To) == 0 {
		return errors.New("smtp to is empty")
	}
	for _, to := range s.To {
		if strings.TrimSpace(to) == "" || !strings.Contains(to, "@") || hasHeaderControl(to) {
			return errors.New("smtp to must contain valid email addresses")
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

func buildSMTPMessage(from string, to []string, title, body, htmlBody string) ([]byte, error) {
	subject := mime.QEncoding.Encode("utf-8", sanitizeHeaderValue(title))
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n",
		strings.TrimSpace(from), strings.Join(to, ", "), subject)

	if htmlBody == "" {
		buf.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n\r\n")
		buf.WriteString(body)
		return buf.Bytes(), nil
	}

	mw := multipart.NewWriter(&buf)
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", mw.Boundary())

	textHdr := textproto.MIMEHeader{"Content-Type": {`text/plain; charset="utf-8"`}}
	tp, err := mw.CreatePart(textHdr)
	if err != nil {
		return nil, err
	}
	if _, err := tp.Write([]byte(body)); err != nil {
		return nil, err
	}

	htmlHdr := textproto.MIMEHeader{"Content-Type": {`text/html; charset="utf-8"`}}
	hp, err := mw.CreatePart(htmlHdr)
	if err != nil {
		return nil, err
	}
	if _, err := hp.Write([]byte(htmlBody)); err != nil {
		return nil, err
	}

	if err := mw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *SMTP) dialAndSend(ctx context.Context, addr string, auth smtp.Auth, raw []byte) error {
	tlsCfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	var err error
	implicitTLS := s.port() == 465
	if implicitTLS {
		conn, err = (&tls.Dialer{Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stopWatch := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopWatch()

	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()

	if err := c.Hello("localhost"); err != nil {
		return err
	}
	usingTLS := implicitTLS
	if !implicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return err
			}
			usingTLS = true
		}
	}
	if !usingTLS && !isLoopbackHost(s.Host) && os.Getenv("COREVIEW_SMTP_ALLOW_INSECURE") != "1" {
		return errors.New("smtp relay does not support STARTTLS; refusing plaintext connection to non-loopback host")
	}
	if auth != nil {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(auth); err != nil {
				return err
			}
		} else {
			return errors.New("smtp relay does not advertise AUTH")
		}
	}
	if err := c.Mail(strings.TrimSpace(s.From)); err != nil {
		return err
	}
	for _, rcpt := range s.To {
		if err := c.Rcpt(strings.TrimSpace(rcpt)); err != nil {
			return err
		}
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(raw); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (s *SMTP) Send(ctx context.Context, msg Message) error {
	if err := s.Validate(); err != nil {
		return err
	}
	body := msg.Body
	if body == "" {
		body = msg.Title
	}
	raw, err := buildSMTPMessage(s.From, s.To, msg.Title, body, msg.HTML)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(s.Host, fmt.Sprint(s.port()))
	if s.SendMail != nil {
		return s.SendMail(addr, s.auth(), s.From, s.To, raw)
	}
	return s.dialAndSend(ctx, addr, s.auth(), raw)
}
