package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

const (
	defaultResendBaseURL = "https://api.resend.com"
	maxResendResponse    = 64 << 10
	maxIdempotencyKeyLen = 256
)

// ResendConfig configures the Resend HTTP API sender.
type ResendConfig struct {
	APIKey  string
	From    string
	BaseURL string
	Client  *http.Client
}

// ResendSender sends email through the Resend HTTP API. It needs no SMTP
// credentials and supports idempotency keys for safe retries.
type ResendSender struct {
	apiKey     string
	fromHeader string
	baseURL    string
	client     *http.Client
}

// EmailSendError classifies a provider send failure so callers can decide
// whether a retry can help.
type EmailSendError struct {
	Provider   string
	StatusCode int
	Code       string
	Message    string
	Retryable  bool
}

func (e *EmailSendError) Error() string {
	provider := e.Provider
	if provider == "" {
		provider = "email"
	}
	if e.StatusCode > 0 {
		if e.Code != "" {
			return fmt.Sprintf("%s: %d %s: %s", provider, e.StatusCode, e.Code, e.Message)
		}
		return fmt.Sprintf("%s: %d: %s", provider, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("%s: %s", provider, e.Message)
}

// NewResendSender validates cfg and returns a sender.
func NewResendSender(cfg ResendConfig) (*ResendSender, error) {
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.From = strings.TrimSpace(cfg.From)
	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)
	if cfg.APIKey == "" {
		return nil, errors.New("relay: Resend API key is empty")
	}
	if strings.ContainsAny(cfg.APIKey, " \t\r\n") {
		return nil, errors.New("relay: invalid Resend API key")
	}
	if cfg.From == "" {
		return nil, errors.New("relay: email from address is empty")
	}
	if strings.ContainsAny(cfg.From, "\r\n") {
		return nil, errors.New("relay: invalid email from address")
	}
	if _, err := mail.ParseAddress(cfg.From); err != nil {
		return nil, fmt.Errorf("relay: invalid email from address: %w", err)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultResendBaseURL
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("relay: invalid Resend API base URL")
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &ResendSender{
		apiKey:     cfg.APIKey,
		fromHeader: cfg.From,
		baseURL:    cfg.BaseURL,
		client:     client,
	}, nil
}

// From returns the configured sender display value.
func (s *ResendSender) From() string { return s.fromHeader }

type resendEmailRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

type resendErrorBody struct {
	Name       string `json:"name"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
}

// Send delivers msg through POST /emails on the Resend API.
func (s *ResendSender) Send(ctx context.Context, msg EmailMessage) error {
	to, err := mail.ParseAddress(strings.TrimSpace(msg.To))
	if err != nil || strings.ContainsAny(msg.To, "\r\n") {
		return errors.New("relay: invalid email recipient")
	}
	payload, err := json.Marshal(resendEmailRequest{
		From:    s.fromHeader,
		To:      []string{to.Address},
		Subject: msg.Subject,
		Text:    msg.Text,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mallowen-Relay")
	if key := validIdempotencyKey(msg.IdempotencyKey); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return &EmailSendError{
			Provider:  "resend",
			Message:   err.Error(),
			Retryable: ctx.Err() == nil,
		}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResendResponse))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return resendAPIError(resp.StatusCode, body)
}

func resendAPIError(status int, body []byte) *EmailSendError {
	e := &EmailSendError{
		Provider:   "resend",
		StatusCode: status,
		Retryable:  status == http.StatusRequestTimeout || status == http.StatusTooEarly || status == http.StatusTooManyRequests || status >= 500,
	}
	var parsed resendErrorBody
	if json.Unmarshal(body, &parsed) == nil {
		e.Code = strings.TrimSpace(parsed.Code)
		if e.Code == "" {
			e.Code = strings.TrimSpace(parsed.Name)
		}
		e.Message = strings.TrimSpace(parsed.Message)
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(body))
	}
	if e.Message == "" {
		e.Message = http.StatusText(status)
	}
	if len(e.Message) > 300 {
		e.Message = e.Message[:300]
	}
	return e
}

func validIdempotencyKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > maxIdempotencyKeyLen || strings.ContainsAny(key, "\r\n") {
		return ""
	}
	return key
}
