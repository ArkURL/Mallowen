package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultWxPusherBaseURL = "https://wxpusher.zjiecode.com"
	maxWxPusherResponse    = 64 << 10
)

// WxPusherSenderConfig configures the WxPusher HTTP sender. Mode defaults to
// "spt" (simple push token stored per workspace); "app" is reserved for the
// standard appToken API.
type WxPusherSenderConfig struct {
	BaseURL  string
	Client   *http.Client
	Mode     string
	AppToken string
}

// WxPusherMessage is one outgoing WxPusher push.
type WxPusherMessage struct {
	SPT     string
	UID     string
	Summary string
	Content string
	URL     string
}

// WxPusherSender delivers a WxPusher push. Tests can substitute a fake.
type WxPusherSender interface {
	Send(ctx context.Context, msg WxPusherMessage) error
	Mode() string
}

// HTTPWxPusherSender sends pushes through the WxPusher HTTP API.
type HTTPWxPusherSender struct {
	baseURL  string
	client   *http.Client
	mode     string
	appToken string
}

// NewWxPusherSender validates cfg and returns a sender.
func NewWxPusherSender(cfg WxPusherSenderConfig) (*HTTPWxPusherSender, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = defaultWxPusherBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("relay: invalid WxPusher base URL")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = "spt"
	}
	if mode != "spt" && mode != "app" {
		return nil, fmt.Errorf("relay: unknown WxPusher mode %q", mode)
	}
	appToken := strings.TrimSpace(cfg.AppToken)
	if mode == "app" && appToken == "" {
		return nil, errors.New("relay: WxPusher app token is empty")
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPWxPusherSender{
		baseURL:  strings.TrimRight(base, "/"),
		client:   client,
		mode:     mode,
		appToken: appToken,
	}, nil
}

// Mode returns "spt" or "app".
func (s *HTTPWxPusherSender) Mode() string { return s.mode }

type wxPusherPayload struct {
	SPT         string   `json:"spt,omitempty"`
	AppToken    string   `json:"appToken,omitempty"`
	UIDs        []string `json:"uids,omitempty"`
	Summary     string   `json:"summary"`
	Content     string   `json:"content"`
	ContentType int      `json:"contentType"`
	URL         string   `json:"url,omitempty"`
}

type wxPusherResponse struct {
	Code    int    `json:"code"`
	Msg     string `json:"msg"`
	Success bool   `json:"success"`
}

// Send delivers msg through WxPusher. In spt mode it uses simple-push; in app
// mode it uses the standard appToken endpoint with msg.UID.
func (s *HTTPWxPusherSender) Send(ctx context.Context, msg WxPusherMessage) error {
	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return errors.New("relay: WxPusher content is empty")
	}
	summary := strings.TrimSpace(msg.Summary)
	if summary == "" {
		summary = "Mallowen reminder"
	}
	payload := wxPusherPayload{
		Summary:     summary,
		Content:     content,
		ContentType: 1,
		URL:         strings.TrimSpace(msg.URL),
	}
	endpoint := s.baseURL + "/api/send/message/simple-push"
	if s.mode == "app" {
		uid := strings.TrimSpace(msg.UID)
		if uid == "" {
			return errors.New("relay: WxPusher UID is empty")
		}
		payload.AppToken = s.appToken
		payload.UIDs = []string{uid}
		endpoint = s.baseURL + "/api/send/message"
	} else {
		spt := strings.TrimSpace(msg.SPT)
		if spt == "" {
			return errors.New("relay: WxPusher SPT is empty")
		}
		if strings.ContainsAny(spt, " \t\r\n") {
			return errors.New("relay: invalid WxPusher SPT")
		}
		payload.SPT = spt
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mallowen-Relay")
	resp, err := s.client.Do(req)
	if err != nil {
		return &SendError{
			Provider:  "wxpusher",
			Message:   err.Error(),
			Retryable: ctx.Err() == nil,
		}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxWxPusherResponse))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return wxPusherHTTPError(resp.StatusCode, body)
	}
	var parsed wxPusherResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = "invalid WxPusher response"
		}
		return &SendError{Provider: "wxpusher", StatusCode: resp.StatusCode, Message: truncateErrorText(message), Retryable: false}
	}
	if parsed.Code == 1000 && parsed.Success {
		return nil
	}
	message := strings.TrimSpace(parsed.Msg)
	if message == "" {
		message = "WxPusher rejected the message"
	}
	return &SendError{
		Provider:   "wxpusher",
		StatusCode: resp.StatusCode,
		Code:       fmt.Sprintf("%d", parsed.Code),
		Message:    truncateErrorText(message),
		Retryable:  false,
	}
}

func wxPusherHTTPError(status int, body []byte) *SendError {
	e := &SendError{
		Provider:   "wxpusher",
		StatusCode: status,
		Retryable:  status == http.StatusRequestTimeout || status == http.StatusTooEarly || status == http.StatusTooManyRequests || status >= 500,
	}
	var parsed wxPusherResponse
	if json.Unmarshal(body, &parsed) == nil {
		if parsed.Code != 0 {
			e.Code = fmt.Sprintf("%d", parsed.Code)
		}
		e.Message = strings.TrimSpace(parsed.Msg)
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(body))
	}
	if e.Message == "" {
		e.Message = http.StatusText(status)
	}
	e.Message = truncateErrorText(e.Message)
	return e
}

func truncateErrorText(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}
