package relay

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// EmailMessage is one outgoing email.
type EmailMessage struct {
	To      string
	Subject string
	Text    string
	// IdempotencyKey is passed to providers that support it (Resend) so a
	// retried send does not deliver the same email twice. SMTP ignores it.
	IdempotencyKey string
}

// EmailSender delivers an email message. Tests can substitute a fake.
type EmailSender interface {
	Send(ctx context.Context, msg EmailMessage) error
}

// SMTPConfig configures the built-in SMTP sender.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	// TLSMode is "starttls" (default), "tls" for implicit TLS (port 465),
	// or "none".
	TLSMode string
}

// SMTPSender sends email through an SMTP server using only the standard
// library.
type SMTPSender struct {
	cfg         SMTPConfig
	fromHeader  string
	fromAddress string
}

// NewSMTPSender validates cfg and returns a sender.
func NewSMTPSender(cfg SMTPConfig) (*SMTPSender, error) {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.From = strings.TrimSpace(cfg.From)
	cfg.TLSMode = strings.ToLower(strings.TrimSpace(cfg.TLSMode))
	if cfg.TLSMode == "" {
		cfg.TLSMode = "starttls"
	}
	switch cfg.TLSMode {
	case "starttls", "tls", "none":
	default:
		return nil, fmt.Errorf("relay: unknown email TLS mode %q", cfg.TLSMode)
	}
	if cfg.Host == "" {
		return nil, errors.New("relay: email SMTP host is empty")
	}
	if strings.ContainsAny(cfg.Host, " \t\r\n/") {
		return nil, errors.New("relay: invalid email SMTP host")
	}
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errors.New("relay: invalid email SMTP port")
	}
	if cfg.From == "" {
		return nil, errors.New("relay: email from address is empty")
	}
	addr, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("relay: invalid email from address: %w", err)
	}
	if strings.ContainsAny(cfg.From, "\r\n") {
		return nil, errors.New("relay: invalid email from address")
	}
	return &SMTPSender{cfg: cfg, fromHeader: addr.String(), fromAddress: addr.Address}, nil
}

// From returns the configured sender display value.
func (s *SMTPSender) From() string { return s.cfg.From }

// Send delivers msg through SMTP.
func (s *SMTPSender) Send(ctx context.Context, msg EmailMessage) error {
	to, err := mail.ParseAddress(strings.TrimSpace(msg.To))
	if err != nil || strings.ContainsAny(msg.To, "\r\n") {
		return errors.New("relay: invalid email recipient")
	}
	raw, err := formatEmailMessage(s.fromHeader, to.String(), msg.Subject, msg.Text)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if s.cfg.TLSMode == "tls" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return err
		}
		conn = tlsConn
	}
	defer conn.Close()
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if s.cfg.TLSMode == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("smtp: server does not support STARTTLS")
		}
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(s.fromAddress); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit()
	return nil
}

// formatEmailMessage builds a UTF-8 plain text MIME message with CRLF line
// endings. Header values are sanitized to prevent header injection.
func formatEmailMessage(from, to, subject, text string) ([]byte, error) {
	if strings.ContainsAny(from, "\r\n") || strings.ContainsAny(to, "\r\n") {
		return nil, errors.New("relay: invalid email header")
	}
	subject = strings.ReplaceAll(subject, "\r\n", " ")
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	var b bytes.Buffer
	b.WriteString("From: ")
	b.WriteString(from)
	b.WriteString("\r\nTo: ")
	b.WriteString(to)
	b.WriteString("\r\nSubject: ")
	b.WriteString(mime.QEncoding.Encode("utf-8", subject))
	b.WriteString("\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76])
		b.WriteString("\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded)
	b.WriteString("\r\n")
	return b.Bytes(), nil
}
