package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"mime"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNewSMTPSenderValidation(t *testing.T) {
	if _, err := NewSMTPSender(SMTPConfig{}); err == nil {
		t.Fatal("empty config accepted")
	}
	if _, err := NewSMTPSender(SMTPConfig{Host: "smtp.example.com", From: "bad"}); err == nil {
		t.Fatal("bad from accepted")
	}
	if _, err := NewSMTPSender(SMTPConfig{Host: "smtp.example.com", From: "a@example.com", TLSMode: "bogus"}); err == nil {
		t.Fatal("bad TLS mode accepted")
	}
	if _, err := NewSMTPSender(SMTPConfig{Host: "smtp.example.com", Port: 70000, From: "a@example.com"}); err == nil {
		t.Fatal("bad port accepted")
	}
	s, err := NewSMTPSender(SMTPConfig{Host: "smtp.example.com", From: "Mallowen <a@example.com>"})
	if err != nil {
		t.Fatal(err)
	}
	if s.cfg.Port != 587 || s.cfg.TLSMode != "starttls" || s.From() != "Mallowen <a@example.com>" {
		t.Fatalf("defaults = %+v", s.cfg)
	}
}

func TestFormatEmailMessage(t *testing.T) {
	raw, err := formatEmailMessage("Mallowen <a@example.com>", "me@example.com", "提醒\r\nBcc: evil", "你好\nMallowen\n")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Fatalf("header injection: %q", raw)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	if subject != "提醒 Bcc: evil" {
		t.Fatalf("subject = %q", subject)
	}
	body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(readAll(t, msg.Body)), "\r\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "你好\nMallowen\n" {
		t.Fatalf("body = %q", body)
	}
}

func readAll(t *testing.T, r interface{ Read([]byte) (int, error) }) string {
	t.Helper()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			b.Write(buf[:n])
		}
		if err != nil {
			return b.String()
		}
	}
}

func startFakeSMTP(t *testing.T) (host string, port int, received <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	host, portText, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err = strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		reply := func(line string) {
			_, _ = w.WriteString(line + "\r\n")
			_ = w.Flush()
		}
		reply("220 localhost ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					reply("250 OK")
					select {
					case ch <- data.String():
					default:
					}
					continue
				}
				if strings.HasPrefix(line, "..") {
					line = line[1:]
				}
				data.WriteString(line)
				continue
			}
			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"):
				reply("250-localhost")
				reply("250 OK")
			case strings.HasPrefix(upper, "HELO"):
				reply("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM"), strings.HasPrefix(upper, "RCPT TO"):
				reply("250 OK")
			case upper == "DATA":
				inData = true
				reply("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				reply("221 Bye")
				return
			default:
				reply("250 OK")
			}
		}
	}()
	return host, port, ch
}

func TestSMTPSenderSendsThroughSMTP(t *testing.T) {
	host, port, received := startFakeSMTP(t)
	sender, err := NewSMTPSender(SMTPConfig{
		Host: host, Port: port, From: "Mallowen <no-reply@example.com>", TLSMode: "none",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sender.Send(ctx, EmailMessage{To: "me@example.com", Subject: "提醒", Text: "hello\n"}); err != nil {
		t.Fatal(err)
	}
	var raw string
	select {
	case raw = <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("fake SMTP server received no message")
	}
	if !strings.Contains(raw, "no-reply@example.com>") || !strings.Contains(raw, "<me@example.com>") {
		t.Fatalf("message headers = %q", raw)
	}
	parts := strings.SplitN(raw, "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("message = %q", raw)
	}
	body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(parts[1]), "\r\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "hello\n" {
		t.Fatalf("body = %q", body)
	}
}
