package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	protocol "github.com/arkurl/mallowen-protocol"
)

const (
	maxEmailBody       = 64 << 10
	maxEmailReminders  = 500
	maxEmailAttempts   = 5
	emailVerifyTTL     = 10 * time.Minute
	defaultEmailPoll   = 15 * time.Second
	emailSendTimeout   = 30 * time.Second
	maxEmailTitleRunes = 200
	maxEmailBodyRunes  = 2000
	maxEmailProject    = 120
)

var ErrEmailUnavailable = errors.New("relay: email service is unavailable")
var ErrWxPusherUnavailable = errors.New("relay: WxPusher service is unavailable")

var emailRetryDelays = []time.Duration{
	time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	time.Hour,
}

// SetEmailSender enables the email endpoints and reminder worker. A nil
// sender disables email (server_ready=false). from is the From display
// value shown to clients.
func (s *Server) SetEmailSender(sender EmailSender, from string) {
	s.emailSender = sender
	s.emailFrom = strings.TrimSpace(from)
	if s.emailFrom == "" && sender != nil {
		if f, ok := sender.(interface{ From() string }); ok {
			s.emailFrom = strings.TrimSpace(f.From())
		}
	}
}

// SetEmailInterval sets how often RunEmailWorker polls for due reminders.
func (s *Server) SetEmailInterval(d time.Duration) {
	if d > 0 {
		s.emailInterval = d
	}
}

// RunEmailWorker polls for due reminders until ctx is canceled. It does
// nothing when no email sender is configured.
func (s *Server) RunEmailWorker(ctx context.Context) {
	if s.emailSender == nil && s.wxSender == nil {
		return
	}
	interval := s.emailInterval
	if interval <= 0 {
		interval = defaultEmailPoll
	}
	if err := s.store.ResetSendingEmailDeliveries(ctx); err != nil && ctx.Err() == nil {
		s.logger.Error("reset sending emails", "error", err)
	}
	if _, err := s.ProcessEmailQueue(ctx); err != nil && ctx.Err() == nil {
		s.logger.Error("email worker", "error", err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.ProcessEmailQueue(ctx); err != nil && ctx.Err() == nil {
				s.logger.Error("email worker", "error", err)
			}
		}
	}
}

// ProcessEmailQueue sends due reminders and updates their delivery state.
// It is called by RunEmailWorker and can be called directly in tests.
func (s *Server) ProcessEmailQueue(ctx context.Context) (int, error) {
	s.emailMu.Lock()
	defer s.emailMu.Unlock()
	if s.emailSender == nil && s.wxSender == nil {
		return 0, nil
	}
	const batch = 50
	processed := 0
	for {
		if ctx.Err() != nil {
			return processed, nil
		}
		rows, err := s.store.DueEmailDeliveries(ctx, time.Now().UnixMicro(), batch)
		if err != nil {
			return processed, err
		}
		if len(rows) == 0 {
			return processed, nil
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				return processed, nil
			}
			claimed, err := s.store.ClaimEmailDelivery(ctx, row.ID)
			if err != nil {
				return processed, err
			}
			if !claimed {
				continue
			}
			processed++
			var sendErr error
			isWx := row.Channel == channelWxPusher
			if isWx {
				wx, err := s.store.WxPusherConfig(ctx)
				if err != nil {
					return processed, err
				}
				if !wx.Enabled || !wx.Configured() || wxPusherSPTHint(wx.SPT) != row.Recipient {
					if err := s.store.FinishEmailDelivery(ctx, row, "canceled", "WxPusher configuration changed", int(row.Attempts), 0, time.Now().UnixMicro()); err != nil {
						return processed, err
					}
					continue
				}
				summary, content := buildWxPusherMessage(row)
				sendErr = s.sendWxPusher(ctx, wx.SPT, summary, content)
			} else {
				cfg, err := s.store.EmailConfig(ctx)
				if err != nil {
					return processed, err
				}
				if !cfg.Enabled || !cfg.Verified() || cfg.Recipient != row.Recipient {
					if err := s.store.FinishEmailDelivery(ctx, row, "canceled", "email configuration changed", int(row.Attempts), 0, time.Now().UnixMicro()); err != nil {
						return processed, err
					}
					continue
				}
				subject, text := buildReminderEmail(row, cfg)
				sendErr = s.sendEmail(ctx, EmailMessage{
					To: row.Recipient, Subject: subject, Text: text, IdempotencyKey: row.ID,
				})
			}
			now := time.Now().UnixMicro()
			if sendErr == nil {
				if isWx {
					s.metrics.wxpusherSent.Add(1)
				} else {
					s.metrics.emailsSent.Add(1)
				}
				if ferr := s.store.FinishEmailDelivery(ctx, row, "sent", "", int(row.Attempts)+1, 0, now); ferr != nil {
					return processed, ferr
				}
				continue
			}
			if isWx {
				s.metrics.wxpusherFailed.Add(1)
			} else {
				s.metrics.emailsFailed.Add(1)
			}
			attempts := int(row.Attempts) + 1
			errText := truncateEmailError(sendErr.Error())
			status := "failed"
			nextAt := int64(0)
			retryable := true
			var classified *SendError
			if errors.As(sendErr, &classified) {
				retryable = classified.Retryable
			}
			if attempts < maxEmailAttempts && retryable {
				status = "pending"
				delay := emailRetryDelays[min(attempts-1, len(emailRetryDelays)-1)]
				nextAt = now + delay.Microseconds()
			}
			if ferr := s.store.FinishEmailDelivery(ctx, row, status, errText, attempts, nextAt, now); ferr != nil {
				return processed, ferr
			}
			s.logger.Error("reminder delivery failed", "channel", row.Channel, "reminder_id", row.ReminderID, "attempt", attempts, "error", errText)
		}
		if len(rows) < batch {
			return processed, nil
		}
	}
}

func (s *Server) sendEmail(ctx context.Context, msg EmailMessage) error {
	if s.emailSender == nil {
		return ErrEmailUnavailable
	}
	sendCtx, cancel := context.WithTimeout(ctx, emailSendTimeout)
	defer cancel()
	return s.emailSender.Send(sendCtx, msg)
}

func (s *Server) sendWxPusher(ctx context.Context, spt, summary, content string) error {
	if s.wxSender == nil {
		return ErrWxPusherUnavailable
	}
	sendCtx, cancel := context.WithTimeout(ctx, emailSendTimeout)
	defer cancel()
	return s.wxSender.Send(sendCtx, WxPusherMessage{SPT: spt, Summary: summary, Content: content})
}

func buildWxPusherMessage(row EmailDeliveryRow) (summary, content string) {
	loc := time.UTC
	if row.Timezone != "" {
		if l, err := time.LoadLocation(row.Timezone); err == nil {
			loc = l
		}
	}
	when := time.UnixMicro(row.FireAt).In(loc).Format("2006-01-02 15:04 MST")
	if row.ContentMode == protocol.EmailContentFull && row.Title != "" {
		summary = "Mallowen reminder: " + row.Title
		var b strings.Builder
		fmt.Fprintf(&b, "Reminder: %s\n", row.Title)
		if row.Project != "" {
			fmt.Fprintf(&b, "Project: %s\n", row.Project)
		}
		fmt.Fprintf(&b, "Time: %s\n", when)
		if row.DueAt != 0 {
			fmt.Fprintf(&b, "Due: %s\n", time.UnixMicro(row.DueAt).In(loc).Format("2006-01-02 15:04 MST"))
		}
		if strings.TrimSpace(row.Body) != "" {
			fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(row.Body))
		}
		b.WriteString("\n— Mallowen")
		return summary, b.String()
	}
	return "Mallowen reminder",
		fmt.Sprintf("You have a Mallowen reminder scheduled for %s.\n\nOpen Mallowen on your Mac to view the task.\n\n— Mallowen\n", when)
}

func buildReminderEmail(row EmailDeliveryRow, cfg EmailConfigRow) (subject, text string) {
	loc := time.UTC
	if row.Timezone != "" {
		if l, err := time.LoadLocation(row.Timezone); err == nil {
			loc = l
		}
	}
	when := time.UnixMicro(row.FireAt).In(loc).Format("2006-01-02 15:04 MST")
	if cfg.ContentMode == protocol.EmailContentFull && row.Title != "" {
		subject = "Mallowen reminder: " + row.Title
		var b strings.Builder
		fmt.Fprintf(&b, "Reminder: %s\n", row.Title)
		if row.Project != "" {
			fmt.Fprintf(&b, "Project: %s\n", row.Project)
		}
		fmt.Fprintf(&b, "Time: %s\n", when)
		if row.DueAt != 0 {
			fmt.Fprintf(&b, "Due: %s\n", time.UnixMicro(row.DueAt).In(loc).Format("2006-01-02 15:04 MST"))
		}
		if strings.TrimSpace(row.Body) != "" {
			fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(row.Body))
		}
		b.WriteString("\n— Mallowen")
		return subject, b.String()
	}
	return "Mallowen reminder",
		fmt.Sprintf("You have a Mallowen reminder scheduled for %s.\n\nOpen Mallowen on your Mac to view the task.\n\n— Mallowen\n", when)
}

func truncateEmailError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return msg
}

func (s *Server) email(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/email")
	switch path {
	case "/config":
		s.emailConfig(w, r)
	case "/verify":
		s.emailVerify(w, r)
	case "/verify/confirm":
		s.emailVerifyConfirm(w, r)
	case "/reminders":
		s.emailReminders(w, r)
	case "/deliveries":
		s.emailDeliveries(w, r)
	case "/test":
		s.emailTest(w, r)
	default:
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
	}
}

func (s *Server) emailConfigResponse(cfg EmailConfigRow) protocol.EmailConfig {
	return protocol.EmailConfig{
		Enabled:     cfg.Enabled,
		Recipient:   cfg.Recipient,
		ContentMode: cfg.ContentMode,
		Verified:    cfg.Verified(),
		ServerReady: s.emailSender != nil,
		From:        s.emailFrom,
		UpdatedAt:   cfg.UpdatedAt,
	}
}

func (s *Server) emailConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.store.EmailConfig(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.emailConfigResponse(cfg))
	case http.MethodPut:
		body := http.MaxBytesReader(w, r.Body, maxEmailBody)
		var update protocol.EmailConfigUpdate
		if err := json.NewDecoder(body).Decode(&update); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "email config body is too large")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		recipient, err := validateEmailRecipient(update.Recipient)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid recipient email")
			return
		}
		if update.Enabled && recipient == "" {
			writeError(w, http.StatusBadRequest, "email_not_configured", "recipient email is required")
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
		if update.Enabled && s.emailSender == nil {
			writeError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
			return
		}
		cfg, err := s.store.SaveEmailConfig(r.Context(), protocol.EmailConfigUpdate{
			Enabled: update.Enabled, Recipient: recipient, ContentMode: contentMode,
		})
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.emailConfigResponse(cfg))
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func validateEmailRecipient(raw string) (string, error) {
	recipient := strings.TrimSpace(raw)
	if recipient == "" {
		return "", nil
	}
	if len(recipient) > 254 || strings.ContainsAny(recipient, "\r\n") {
		return "", errors.New("invalid email address")
	}
	addr, err := mail.ParseAddress(recipient)
	if err != nil || addr.Address != recipient || !strings.Contains(addr.Address, "@") {
		return "", errors.New("invalid email address")
	}
	return recipient, nil
}

func (s *Server) emailVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if s.emailSender == nil {
		writeError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
		return
	}
	if !s.emailMinute.allow(s.store.WorkspaceID()) || !s.emailHour.allow(s.store.WorkspaceID()) {
		writeEmailRateLimited(w)
		return
	}
	cfg, err := s.store.EmailConfig(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if cfg.Recipient == "" {
		writeError(w, http.StatusBadRequest, "email_not_configured", "recipient email is not configured")
		return
	}
	if cfg.Verified() {
		writeError(w, http.StatusConflict, "already_verified", "email recipient is already verified")
		return
	}
	code, err := newEmailCode()
	if err != nil {
		s.fail(w, err)
		return
	}
	now := time.Now().UnixMicro()
	expiresAt := time.UnixMicro(now).Add(emailVerifyTTL).UnixMicro()
	hash := emailCodeHash(s.store.WorkspaceID(), code)
	if err := s.store.SetEmailVerifyCode(r.Context(), hash, expiresAt, now); err != nil {
		if errors.Is(err, ErrEmailNotConfigured) {
			writeError(w, http.StatusBadRequest, "email_not_configured", "recipient email is not configured")
			return
		}
		s.fail(w, err)
		return
	}
	subject := "Mallowen verification code"
	text := fmt.Sprintf("Your Mallowen verification code is %s.\n\nIt expires in 10 minutes.\n\n— Mallowen\n", code)
	if err := s.sendEmail(r.Context(), EmailMessage{To: cfg.Recipient, Subject: subject, Text: text}); err != nil {
		_ = s.store.ClearEmailVerifyCode(r.Context())
		s.logger.Error("email verification send failed", "error", truncateEmailError(err.Error()))
		writeError(w, http.StatusServiceUnavailable, "email_unavailable", "could not send verification email")
		return
	}
	writeJSON(w, http.StatusOK, protocol.EmailVerifyResult{Sent: true, ExpiresAt: expiresAt})
}

func (s *Server) emailVerifyConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if !s.emailConfirm.allow(s.store.WorkspaceID()) {
		writeEmailRateLimited(w)
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxEmailBody)
	var req protocol.EmailVerifyConfirm
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	code := strings.TrimSpace(req.Code)
	if len(code) != 6 {
		writeError(w, http.StatusBadRequest, "invalid_code", "invalid verification code")
		return
	}
	now := time.Now().UnixMicro()
	err := s.store.ConfirmEmailVerify(r.Context(), emailCodeHash(s.store.WorkspaceID(), code), now)
	if err != nil {
		s.emailError(w, err)
		return
	}
	cfg, err := s.store.EmailConfig(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.emailConfigResponse(cfg))
}

func newEmailCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func emailCodeHash(workspace, code string) []byte {
	sum := sha256.Sum256([]byte(workspace + ":" + code))
	return sum[:]
}

func (s *Server) emailReminders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.store.EmailReminders(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodPut:
		body := http.MaxBytesReader(w, r.Body, maxEmailBody)
		var req protocol.EmailScheduleRequest
		if err := json.NewDecoder(body).Decode(&req); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "reminder schedule body is too large")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		if len(req.Reminders) > maxEmailReminders {
			writeError(w, http.StatusBadRequest, "too_many_reminders", "at most 500 reminders per request")
			return
		}
		if s.emailSender == nil && s.wxSender == nil && len(req.Reminders) > 0 {
			writeError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
			return
		}
		seen := make(map[string]bool, len(req.Reminders))
		for i := range req.Reminders {
			r := &req.Reminders[i]
			if err := validateEmailReminder(*r); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("reminders[%d]: %v", i, err))
				return
			}
			if seen[r.ReminderID] {
				writeError(w, http.StatusBadRequest, "invalid_request", "duplicate reminder_id")
				return
			}
			seen[r.ReminderID] = true
		}
		result, err := s.store.ReplaceEmailSchedule(r.Context(), req.BaseSeq, req.Reminders, time.Now().UnixMicro())
		if err != nil {
			s.emailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func validateEmailReminder(r protocol.EmailReminder) error {
	if r.ReminderID == "" || len(r.ReminderID) > 128 {
		return errors.New("invalid reminder_id")
	}
	if r.TodoID == "" || len(r.TodoID) > 128 {
		return errors.New("invalid todo_id")
	}
	if r.FireAt <= 0 {
		return errors.New("invalid fire_at")
	}
	if r.DueAt < 0 {
		return errors.New("invalid due_at")
	}
	if r.Timezone != "" {
		if len(r.Timezone) > 64 {
			return errors.New("invalid timezone")
		}
		if _, err := time.LoadLocation(r.Timezone); err != nil {
			return errors.New("invalid timezone")
		}
	}
	if utf8.RuneCountInString(r.Title) > maxEmailTitleRunes {
		return errors.New("title is too long")
	}
	if utf8.RuneCountInString(r.Body) > maxEmailBodyRunes {
		return errors.New("body is too long")
	}
	if utf8.RuneCountInString(r.Project) > maxEmailProject {
		return errors.New("project is too long")
	}
	return nil
}

func (s *Server) emailDeliveries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	list, err := s.store.EmailDeliveries(r.Context(), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// testEmail sends a test message to the configured verified recipient.
func (s *Server) testEmail(ctx context.Context) error {
	if s.emailSender == nil {
		return ErrEmailUnavailable
	}
	cfg, err := s.store.EmailConfig(ctx)
	if err != nil {
		return err
	}
	if cfg.Recipient == "" {
		return ErrEmailNotConfigured
	}
	if !cfg.Enabled || !cfg.Verified() {
		return ErrEmailNotVerified
	}
	subject := "Mallowen test email"
	text := "This is a test email from your Mallowen sync server.\n\nIf you received it, email reminders are configured correctly.\n\n— Mallowen\n"
	if err := s.sendEmail(ctx, EmailMessage{To: cfg.Recipient, Subject: subject, Text: text}); err != nil {
		s.logger.Error("test email failed", "error", truncateEmailError(err.Error()))
		return ErrEmailUnavailable
	}
	return nil
}

func (s *Server) emailTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if s.emailSender == nil {
		writeError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
		return
	}
	if !s.emailMinute.allow(s.store.WorkspaceID()) {
		writeEmailRateLimited(w)
		return
	}
	if err := s.testEmail(r.Context()); err != nil {
		s.emailError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, protocol.EmailTestResult{Sent: true})
}

func (s *Server) emailError(w http.ResponseWriter, err error) {
	var stale *StaleScheduleError
	switch {
	case errors.As(err, &stale):
		writeErrorDetails(w, http.StatusConflict, "stale_schedule", "reminder schedule is behind the server; sync first", map[string]any{"latest_seq": stale.LatestSeq})
	case errors.Is(err, ErrEmailNotConfigured):
		writeError(w, http.StatusBadRequest, "email_not_configured", "recipient email is not configured")
	case errors.Is(err, ErrEmailNotVerified):
		writeError(w, http.StatusConflict, "email_not_verified", "email is disabled or recipient is not verified")
	case errors.Is(err, ErrEmailAlreadyVerified):
		writeError(w, http.StatusConflict, "already_verified", "email recipient is already verified")
	case errors.Is(err, ErrEmailInvalidCode):
		writeError(w, http.StatusBadRequest, "invalid_code", "invalid verification code")
	case errors.Is(err, ErrEmailCodeExpired):
		writeError(w, http.StatusGone, "code_expired", "verification code expired")
	case errors.Is(err, ErrEmailUnavailable):
		writeError(w, http.StatusServiceUnavailable, "email_unavailable", "email service is not configured")
	default:
		s.fail(w, err)
	}
}

func writeEmailRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many email requests")
}
