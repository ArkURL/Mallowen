package relay

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	protocol "github.com/arkurl/mallowen-protocol"
)

// SetWxPusherSender enables the WxPusher reminder channel. A nil sender
// disables it (server_ready=false).
func (s *Server) SetWxPusherSender(sender WxPusherSender) {
	s.wxSender = sender
}

func (s *Server) wxPusherConfigResponse(cfg WxPusherConfigRow) protocol.WxPusherConfig {
	return protocol.WxPusherConfig{
		Enabled:       cfg.Enabled,
		SPTConfigured: cfg.Configured(),
		SPTHint:       wxPusherSPTHint(cfg.SPT),
		ContentMode:   cfg.ContentMode,
		ServerReady:   s.wxSender != nil,
		UpdatedAt:     cfg.UpdatedAt,
	}
}

func (s *Server) wxpusherAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/wxpusher")
	switch path {
	case "/config":
		s.wxPusherConfig(w, r)
	case "/test":
		s.wxPusherTest(w, r)
	default:
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
	}
}

func validateWxPusherSPT(raw string) (string, error) {
	spt := strings.TrimSpace(raw)
	if spt == "" {
		return "", nil
	}
	if len(spt) > 256 {
		return "", errors.New("invalid SPT token")
	}
	for _, r := range spt {
		if r < 0x21 || r > 0x7e {
			return "", errors.New("invalid SPT token")
		}
	}
	return spt, nil
}

func (s *Server) wxPusherConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.store.WxPusherConfig(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.wxPusherConfigResponse(cfg))
	case http.MethodPut:
		body := http.MaxBytesReader(w, r.Body, maxEmailBody)
		var update protocol.WxPusherConfigUpdate
		if err := json.NewDecoder(body).Decode(&update); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "WxPusher config body is too large")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		spt, err := validateWxPusherSPT(update.SPT)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		contentMode := strings.ToLower(strings.TrimSpace(update.ContentMode))
		if contentMode == "" {
			contentMode = protocol.EmailContentGeneric
		}
		if contentMode != protocol.EmailContentGeneric && contentMode != protocol.EmailContentFull {
			writeError(w, http.StatusBadRequest, "invalid_request", "content_mode must be generic or full")
			return
		}
		if update.Enabled && s.wxSender == nil {
			writeError(w, http.StatusServiceUnavailable, "wxpusher_unavailable", "WxPusher service is not configured")
			return
		}
		update.SPT = spt
		update.ContentMode = contentMode
		cfg, err := s.store.SaveWxPusherConfig(r.Context(), update)
		if err != nil {
			if errors.Is(err, ErrWxPusherNotConfigured) {
				writeError(w, http.StatusBadRequest, "wxpusher_not_configured", "SPT token is required")
				return
			}
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.wxPusherConfigResponse(cfg))
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func (s *Server) wxPusherTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if s.wxSender == nil {
		writeError(w, http.StatusServiceUnavailable, "wxpusher_unavailable", "WxPusher service is not configured")
		return
	}
	if !s.emailMinute.allow(s.store.WorkspaceID()) {
		writeEmailRateLimited(w)
		return
	}
	cfg, err := s.store.WxPusherConfig(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if !cfg.Configured() {
		writeError(w, http.StatusBadRequest, "wxpusher_not_configured", "SPT token is not configured")
		return
	}
	if !cfg.Enabled {
		writeError(w, http.StatusConflict, "wxpusher_disabled", "WxPusher reminders are disabled")
		return
	}
	summary := "Mallowen test"
	content := "This is a test message from your Mallowen sync server.\n\nIf you received it, WxPusher reminders are configured correctly.\n\n— Mallowen\n"
	if err := s.sendWxPusher(r.Context(), cfg.SPT, summary, content); err != nil {
		s.logger.Error("wxpusher test failed", "error", truncateEmailError(err.Error()))
		writeError(w, http.StatusServiceUnavailable, "wxpusher_unavailable", "could not send test message")
		return
	}
	writeJSON(w, http.StatusOK, protocol.WxPusherTestResult{Sent: true})
}
