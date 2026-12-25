package relay

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
	protocol "github.com/arkurl/mallowen-protocol"
)

var (
	// ErrEmailNotConfigured means no recipient email has been set.
	ErrEmailNotConfigured = errors.New("relay: email recipient is not configured")
	// ErrEmailNotVerified means email reminders are disabled or the
	// recipient has not verified the address yet.
	ErrEmailNotVerified = errors.New("relay: email is disabled or recipient is not verified")
	// ErrEmailAlreadyVerified means the recipient address is already verified.
	ErrEmailAlreadyVerified = errors.New("relay: email recipient is already verified")
	// ErrEmailInvalidCode means the verification code did not match.
	ErrEmailInvalidCode = errors.New("relay: invalid verification code")
	// ErrEmailCodeExpired means the verification code has expired.
	ErrEmailCodeExpired = errors.New("relay: verification code expired")
	// ErrWxPusherNotConfigured means no SPT token has been stored.
	ErrWxPusherNotConfigured = errors.New("relay: WxPusher SPT is not configured")
	// ErrWxPusherNotEnabled means WxPusher reminders are disabled.
	ErrWxPusherNotEnabled = errors.New("relay: WxPusher reminders are disabled")
)

const (
	channelEmail    = "email"
	channelWxPusher = "wxpusher"
)

// StaleScheduleError means a reminder schedule was computed from an older
// server sequence than the relay currently holds.
type StaleScheduleError struct {
	LatestSeq int64
}

func (e *StaleScheduleError) Error() string {
	return fmt.Sprintf("relay: reminder schedule is behind server seq %d", e.LatestSeq)
}

// EmailConfigRow is the stored workspace email configuration.
type EmailConfigRow struct {
	Enabled         bool
	Recipient       string
	ContentMode     string
	VerifiedAt      int64
	VerifyHash      []byte
	VerifyExpiresAt int64
	UpdatedAt       int64
}

// Verified reports whether the recipient address completed verification.
func (c EmailConfigRow) Verified() bool { return c.Recipient != "" && c.VerifiedAt != 0 }

// EmailDeliveryRow is one queued or delivered notification.
type EmailDeliveryRow struct {
	ID          string
	Channel     string
	ReminderID  string
	FireAt      int64
	Recipient   string
	ContentMode string
	Title       string
	Body        string
	Project     string
	DueAt       int64
	Timezone    string
	Status      string
	Attempts    int64
	LastError   string
	NextAt      int64
	CreatedAt   int64
	SentAt      int64
}

// EmailConfig returns the workspace email configuration, or defaults when
// none has been saved yet.
func (s *Store) EmailConfig(ctx context.Context) (EmailConfigRow, error) {
	rows, err := s.db.Query(ctx,
		"SELECT enabled, recipient, content_mode, verified_at, verify_hash, verify_expires_at, updated_at FROM email_config WHERE workspace_id = ?",
		s.workspace)
	if err != nil {
		return EmailConfigRow{}, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return EmailConfigRow{ContentMode: protocol.EmailContentGeneric}, nil
	}
	r := rows.Values[0]
	if len(r) < 7 {
		return EmailConfigRow{}, errors.New("relay: malformed email config row")
	}
	cfg := EmailConfigRow{
		Enabled:         asInt(r[0]) != 0,
		Recipient:       asString(r[1]),
		ContentMode:     asString(r[2]),
		VerifiedAt:      asInt(r[3]),
		VerifyExpiresAt: asInt(r[5]),
		UpdatedAt:       asInt(r[6]),
	}
	if v, ok := r[4].([]byte); ok {
		cfg.VerifyHash = v
	} else if v, ok := r[4].(string); ok && v != "" {
		cfg.VerifyHash = []byte(v)
	}
	if cfg.ContentMode == "" {
		cfg.ContentMode = protocol.EmailContentGeneric
	}
	return cfg, nil
}

// SaveEmailConfig stores the configuration. Changing the recipient resets
// verification and cancels pending email reminders; disabling also cancels
// pending email deliveries. Leaving full content mode clears stored task
// content for the email channel.
func (s *Store) SaveEmailConfig(ctx context.Context, update protocol.EmailConfigUpdate) (EmailConfigRow, error) {
	prev, err := s.EmailConfig(ctx)
	if err != nil {
		return EmailConfigRow{}, err
	}
	wx, err := s.WxPusherConfig(ctx)
	if err != nil {
		return EmailConfigRow{}, err
	}
	wxFull := wx.Enabled && wx.Configured() && wx.ContentMode == protocol.EmailContentFull
	recipient := strings.TrimSpace(update.Recipient)
	contentMode := update.ContentMode
	if contentMode == "" {
		contentMode = protocol.EmailContentGeneric
	}
	now := time.Now().UnixMicro()
	recipientChanged := !strings.EqualFold(prev.Recipient, recipient)
	stmts := []mysqlite.Statement{{
		SQL: `INSERT INTO email_config(workspace_id, enabled, recipient, content_mode, verified_at, verify_hash, verify_expires_at, updated_at)
VALUES(?, ?, ?, ?, 0, NULL, 0, ?)
ON CONFLICT(workspace_id) DO UPDATE SET
  enabled = excluded.enabled,
  recipient = excluded.recipient,
  content_mode = excluded.content_mode,
  verified_at = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verified_at ELSE 0 END,
  verify_hash = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verify_hash ELSE NULL END,
  verify_expires_at = CASE WHEN lower(email_config.recipient) = lower(excluded.recipient) THEN email_config.verify_expires_at ELSE 0 END,
  updated_at = excluded.updated_at`,
		Args: []any{s.workspace, boolInt(update.Enabled), recipient, contentMode, now},
	}}
	if recipientChanged || !update.Enabled {
		stmts = append(stmts,
			mysqlite.Statement{SQL: "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND channel = 'email' AND status = 'pending'", Args: []any{s.workspace}},
			cancelEmptyRemindersStatement(s.workspace, now),
		)
	}
	if contentMode != protocol.EmailContentFull || recipientChanged {
		stmts = append(stmts,
			mysqlite.Statement{SQL: "UPDATE email_delivery SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ? AND channel = 'email'", Args: []any{s.workspace}},
		)
		if !wxFull {
			stmts = append(stmts,
				mysqlite.Statement{SQL: "UPDATE email_reminder SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ?", Args: []any{s.workspace}},
			)
		}
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return EmailConfigRow{}, err
	}
	return s.EmailConfig(ctx)
}

// cancelEmptyRemindersStatement marks pending reminder rows canceled when no
// channel still has a pending or in-flight delivery for them.
func cancelEmptyRemindersStatement(workspace string, now int64) mysqlite.Statement {
	return mysqlite.Statement{
		SQL: `UPDATE email_reminder SET status = 'canceled', updated_at = ?
WHERE workspace_id = ? AND status = 'pending'
  AND NOT EXISTS (
    SELECT 1 FROM email_delivery d
    WHERE d.workspace_id = email_reminder.workspace_id
      AND d.reminder_id = email_reminder.reminder_id
      AND d.fire_at = email_reminder.fire_at
      AND d.status IN ('pending', 'sending')
  )`,
		Args: []any{now, workspace},
	}
}

// WxPusherConfigRow is the stored workspace WxPusher configuration.
type WxPusherConfigRow struct {
	Enabled     bool
	SPT         string
	ContentMode string
	UpdatedAt   int64
}

// Configured reports whether an SPT token is stored.
func (c WxPusherConfigRow) Configured() bool { return strings.TrimSpace(c.SPT) != "" }

// WxPusherConfig returns the workspace WxPusher configuration, or defaults
// when none has been saved yet.
func (s *Store) WxPusherConfig(ctx context.Context) (WxPusherConfigRow, error) {
	rows, err := s.db.Query(ctx,
		"SELECT enabled, spt, content_mode, updated_at FROM wxpusher_config WHERE workspace_id = ?",
		s.workspace)
	if err != nil {
		return WxPusherConfigRow{}, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return WxPusherConfigRow{ContentMode: protocol.EmailContentGeneric}, nil
	}
	r := rows.Values[0]
	if len(r) < 4 {
		return WxPusherConfigRow{}, errors.New("relay: malformed wxpusher config row")
	}
	cfg := WxPusherConfigRow{
		Enabled:     asInt(r[0]) != 0,
		SPT:         asString(r[1]),
		ContentMode: asString(r[2]),
		UpdatedAt:   asInt(r[3]),
	}
	if cfg.ContentMode == "" {
		cfg.ContentMode = protocol.EmailContentGeneric
	}
	return cfg, nil
}

// SaveWxPusherConfig stores the configuration. An empty SPT keeps the stored
// token. Changing the token or disabling cancels pending WxPusher deliveries
// and reminder rows with no remaining deliveries. Leaving full content mode
// clears stored task content for the WxPusher channel.
func (s *Store) SaveWxPusherConfig(ctx context.Context, update protocol.WxPusherConfigUpdate) (WxPusherConfigRow, error) {
	prev, err := s.WxPusherConfig(ctx)
	if err != nil {
		return WxPusherConfigRow{}, err
	}
	emailCfg, err := s.EmailConfig(ctx)
	if err != nil {
		return WxPusherConfigRow{}, err
	}
	emailFull := emailCfg.Enabled && emailCfg.Verified() && emailCfg.ContentMode == protocol.EmailContentFull
	spt := strings.TrimSpace(update.SPT)
	if spt == "" {
		spt = prev.SPT
	}
	if update.Enabled && spt == "" {
		return WxPusherConfigRow{}, ErrWxPusherNotConfigured
	}
	contentMode := update.ContentMode
	if contentMode == "" {
		contentMode = protocol.EmailContentGeneric
	}
	now := time.Now().UnixMicro()
	sptChanged := spt != prev.SPT
	stmts := []mysqlite.Statement{{
		SQL: `INSERT INTO wxpusher_config(workspace_id, enabled, spt, content_mode, updated_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(workspace_id) DO UPDATE SET
  enabled = excluded.enabled,
  spt = excluded.spt,
  content_mode = excluded.content_mode,
  updated_at = excluded.updated_at`,
		Args: []any{s.workspace, boolInt(update.Enabled), spt, contentMode, now},
	}}
	if sptChanged || !update.Enabled {
		stmts = append(stmts,
			mysqlite.Statement{SQL: "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND channel = 'wxpusher' AND status = 'pending'", Args: []any{s.workspace}},
			cancelEmptyRemindersStatement(s.workspace, now),
		)
	}
	if contentMode != protocol.EmailContentFull {
		stmts = append(stmts,
			mysqlite.Statement{SQL: "UPDATE email_delivery SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ? AND channel = 'wxpusher'", Args: []any{s.workspace}},
		)
		if !emailFull {
			stmts = append(stmts,
				mysqlite.Statement{SQL: "UPDATE email_reminder SET title = '', body = '', project = '', due_at = 0 WHERE workspace_id = ?", Args: []any{s.workspace}},
			)
		}
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return WxPusherConfigRow{}, err
	}
	return s.WxPusherConfig(ctx)
}

// wxPusherSPTHint returns a short non-secret hint for delivery records and
// configuration responses.
func wxPusherSPTHint(spt string) string {
	spt = strings.TrimSpace(spt)
	if spt == "" {
		return ""
	}
	if len(spt) <= 4 {
		return "••••"
	}
	return "…" + spt[len(spt)-4:]
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// SetEmailVerifyCode stores the hash and expiry of a pending verification
// code. The configuration row must already exist.
func (s *Store) SetEmailVerifyCode(ctx context.Context, hash []byte, expiresAt, now int64) error {
	res, err := s.db.Execute(ctx,
		"UPDATE email_config SET verify_hash = ?, verify_expires_at = ?, updated_at = ? WHERE workspace_id = ?",
		hash, expiresAt, now, s.workspace)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrEmailNotConfigured
	}
	return nil
}

// ClearEmailVerifyCode drops any pending verification code.
func (s *Store) ClearEmailVerifyCode(ctx context.Context) error {
	_, err := s.db.Execute(ctx,
		"UPDATE email_config SET verify_hash = NULL, verify_expires_at = 0 WHERE workspace_id = ?",
		s.workspace)
	return err
}

// ConfirmEmailVerify checks the code hash and marks the recipient verified.
func (s *Store) ConfirmEmailVerify(ctx context.Context, hash []byte, now int64) error {
	cfg, err := s.EmailConfig(ctx)
	if err != nil {
		return err
	}
	if cfg.Recipient == "" {
		return ErrEmailNotConfigured
	}
	if cfg.Verified() {
		return ErrEmailAlreadyVerified
	}
	if len(cfg.VerifyHash) == 0 {
		return ErrEmailInvalidCode
	}
	if cfg.VerifyExpiresAt <= now {
		return ErrEmailCodeExpired
	}
	if subtle.ConstantTimeCompare(cfg.VerifyHash, hash) != 1 {
		return ErrEmailInvalidCode
	}
	_, err = s.db.Execute(ctx,
		"UPDATE email_config SET verified_at = ?, verify_hash = NULL, verify_expires_at = 0, updated_at = ? WHERE workspace_id = ?",
		now, now, s.workspace)
	return err
}

// latestSeq is the newest sequence the relay has assigned, including a
// snapshot sequence that survived operation compaction.
func (s *Store) latestSeq(ctx context.Context) (int64, error) {
	max, err := s.MaxOpSeq(ctx)
	if err != nil {
		return 0, err
	}
	info, err := s.LatestSnapshot(ctx)
	if err == nil && info.Seq > max {
		max = info.Seq
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	return max, nil
}

type emailJobKey struct {
	reminderID string
	fireAt     int64
}

// ReplaceEmailSchedule atomically replaces the workspace's future reminder
// schedule and its pending deliveries for every enabled channel. The request
// must be based on the current server sequence.
func (s *Store) ReplaceEmailSchedule(ctx context.Context, baseSeq int64, reminders []protocol.EmailReminder, now int64) (protocol.EmailScheduleResult, error) {
	s.seqMu.Lock()
	defer s.seqMu.Unlock()

	latest, err := s.latestSeq(ctx)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	if baseSeq < latest {
		return protocol.EmailScheduleResult{}, &StaleScheduleError{LatestSeq: latest}
	}
	emailCfg, err := s.EmailConfig(ctx)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	wxCfg, err := s.WxPusherConfig(ctx)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	emailUsable := emailCfg.Enabled && emailCfg.Verified()
	wxUsable := wxCfg.Enabled && wxCfg.Configured()
	desired := make([]protocol.EmailReminder, 0, len(reminders))
	var nextFire int64
	skipped := 0
	for _, r := range reminders {
		if r.FireAt <= now {
			skipped++
			continue
		}
		desired = append(desired, r)
		if nextFire == 0 || r.FireAt < nextFire {
			nextFire = r.FireAt
		}
	}
	if len(desired) > 0 && !emailUsable && !wxUsable {
		if emailCfg.Recipient == "" && !wxCfg.Configured() {
			return protocol.EmailScheduleResult{}, ErrEmailNotConfigured
		}
		return protocol.EmailScheduleResult{}, ErrEmailNotVerified
	}

	pendingRows, err := s.db.Query(ctx,
		"SELECT reminder_id, fire_at FROM email_delivery WHERE workspace_id = ? AND status = 'pending'",
		s.workspace)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	pending := make(map[emailJobKey]bool, len(pendingRows.Values))
	for _, r := range pendingRows.Values {
		if len(r) >= 2 {
			pending[emailJobKey{asString(r[0]), asInt(r[1])}] = true
		}
	}
	desiredKeys := make(map[emailJobKey]bool, len(desired))
	for _, r := range desired {
		desiredKeys[emailJobKey{r.ReminderID, r.FireAt}] = true
	}
	cancelled := 0
	for k := range pending {
		if !desiredKeys[k] {
			cancelled++
		}
	}

	stmts := []mysqlite.Statement{
		{SQL: "UPDATE email_delivery SET status = 'canceled' WHERE workspace_id = ? AND status = 'pending'", Args: []any{s.workspace}},
		{SQL: "DELETE FROM email_reminder WHERE workspace_id = ?", Args: []any{s.workspace}},
		{SQL: "DELETE FROM email_delivery WHERE workspace_id = ? AND status IN ('sent', 'failed', 'canceled') AND fire_at < ?",
			Args: []any{s.workspace, now - int64((90*24*time.Hour)/time.Microsecond)}},
	}
	for _, r := range desired {
		reminderTitle, reminderBody, reminderProject, reminderDueAt := "", "", "", int64(0)
		if (emailUsable && emailCfg.ContentMode == protocol.EmailContentFull) ||
			(wxUsable && wxCfg.ContentMode == protocol.EmailContentFull) {
			reminderTitle, reminderBody, reminderProject, reminderDueAt = r.Title, r.Body, r.Project, r.DueAt
		}
		if emailUsable {
			title, body, project, dueAt := "", "", "", int64(0)
			if emailCfg.ContentMode == protocol.EmailContentFull {
				title, body, project, dueAt = r.Title, r.Body, r.Project, r.DueAt
			}
			stmts = append(stmts, deliveryUpsertStatement(s.workspace, channelEmail, r, emailCfg.Recipient, emailCfg.ContentMode, title, body, project, dueAt, now))
		}
		if wxUsable {
			title, body, project, dueAt := "", "", "", int64(0)
			if wxCfg.ContentMode == protocol.EmailContentFull {
				title, body, project, dueAt = r.Title, r.Body, r.Project, r.DueAt
			}
			stmts = append(stmts, deliveryUpsertStatement(s.workspace, channelWxPusher, r, wxPusherSPTHint(wxCfg.SPT), wxCfg.ContentMode, title, body, project, dueAt, now))
		}
		stmts = append(stmts, mysqlite.Statement{
			SQL: `INSERT INTO email_reminder(workspace_id, reminder_id, todo_id, fire_at, due_at, timezone, title, body, project, status, updated_at)
SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?
WHERE NOT EXISTS (SELECT 1 FROM email_delivery WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ? AND status IN ('sent', 'sending'))
   OR EXISTS (SELECT 1 FROM email_delivery WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ? AND status = 'pending')`,
			Args: []any{
				s.workspace, r.ReminderID, r.TodoID, r.FireAt, reminderDueAt, r.Timezone,
				reminderTitle, reminderBody, reminderProject, now,
				s.workspace, r.ReminderID, r.FireAt,
				s.workspace, r.ReminderID, r.FireAt,
			},
		})
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	return protocol.EmailScheduleResult{
		Scheduled:   len(desired),
		SkippedPast: skipped,
		Cancelled:   cancelled,
		NextFireAt:  nextFire,
		ServerTime:  now,
	}, nil
}

func deliveryUpsertStatement(workspace, channel string, r protocol.EmailReminder, recipient, contentMode, title, body, project string, dueAt, now int64) mysqlite.Statement {
	return mysqlite.Statement{
		SQL: `INSERT INTO email_delivery(id, workspace_id, channel, reminder_id, fire_at, recipient, content_mode, title, body, project, due_at, timezone, status, attempts, last_error, next_attempt_at, created_at, sent_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 0, '', ?, ?, 0)
ON CONFLICT(workspace_id, reminder_id, fire_at, channel) DO UPDATE SET
  recipient = excluded.recipient,
  content_mode = excluded.content_mode,
  title = excluded.title,
  body = excluded.body,
  project = excluded.project,
  due_at = excluded.due_at,
  timezone = excluded.timezone,
  status = 'pending',
  attempts = 0,
  last_error = '',
  next_attempt_at = excluded.next_attempt_at,
  sent_at = 0
WHERE email_delivery.status NOT IN ('sent', 'sending')`,
		Args: []any{domain.NewID(), workspace, channel, r.ReminderID, r.FireAt, recipient, contentMode, title, body, project, dueAt, r.Timezone, r.FireAt, now},
	}
}

// EmailReminders returns the pending email reminders in fire time order.
func (s *Store) EmailReminders(ctx context.Context) (protocol.EmailReminderList, error) {
	rows, err := s.db.Query(ctx,
		"SELECT reminder_id, todo_id, fire_at, title, status, updated_at FROM email_reminder WHERE workspace_id = ? AND status = 'pending' ORDER BY fire_at ASC, reminder_id ASC",
		s.workspace)
	if err != nil {
		return protocol.EmailReminderList{}, err
	}
	out := protocol.EmailReminderList{Reminders: make([]protocol.EmailReminderInfo, 0, len(rows.Values))}
	for _, r := range rows.Values {
		if len(r) < 6 {
			return protocol.EmailReminderList{}, errors.New("relay: malformed email reminder row")
		}
		info := protocol.EmailReminderInfo{
			ReminderID: asString(r[0]),
			TodoID:     asString(r[1]),
			FireAt:     asInt(r[2]),
			Title:      asString(r[3]),
			Status:     asString(r[4]),
		}
		out.Reminders = append(out.Reminders, info)
		if out.NextFireAt == 0 || info.FireAt < out.NextFireAt {
			out.NextFireAt = info.FireAt
		}
		if u := asInt(r[5]); u > out.UpdatedAt {
			out.UpdatedAt = u
		}
	}
	return out, nil
}

// PendingDeliverySummary returns the number of pending or in-flight
// deliveries for a channel and the earliest fire time among them.
func (s *Store) PendingDeliverySummary(ctx context.Context, channel string) (int, int64, error) {
	rows, err := s.db.Query(ctx,
		"SELECT COUNT(*), MIN(fire_at) FROM email_delivery WHERE workspace_id = ? AND channel = ? AND status IN ('pending', 'sending')",
		s.workspace, channel)
	if err != nil {
		return 0, 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) < 2 {
		return 0, 0, nil
	}
	return int(asInt(rows.Values[0][0])), asInt(rows.Values[0][1]), nil
}

// EmailDeliveries returns recent delivery records, newest first.
func (s *Store) EmailDeliveries(ctx context.Context, limit int) (protocol.EmailDeliveryList, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.db.Query(ctx,
		"SELECT id, channel, reminder_id, fire_at, recipient, status, attempts, last_error, sent_at FROM email_delivery WHERE workspace_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?",
		s.workspace, limit)
	if err != nil {
		return protocol.EmailDeliveryList{}, err
	}
	out := protocol.EmailDeliveryList{Deliveries: make([]protocol.EmailDelivery, 0, len(rows.Values))}
	for _, r := range rows.Values {
		if len(r) < 9 {
			return protocol.EmailDeliveryList{}, errors.New("relay: malformed email delivery row")
		}
		out.Deliveries = append(out.Deliveries, protocol.EmailDelivery{
			ID:         asString(r[0]),
			Channel:    asString(r[1]),
			ReminderID: asString(r[2]),
			FireAt:     asInt(r[3]),
			Recipient:  asString(r[4]),
			Status:     asString(r[5]),
			Attempts:   int(asInt(r[6])),
			LastError:  asString(r[7]),
			SentAt:     asInt(r[8]),
		})
	}
	return out, nil
}

// DueEmailDeliveries lists pending deliveries whose next attempt is due.
func (s *Store) DueEmailDeliveries(ctx context.Context, now int64, limit int) ([]EmailDeliveryRow, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(ctx,
		`SELECT id, channel, reminder_id, fire_at, recipient, content_mode, title, body, project, due_at, timezone, status, attempts, last_error, next_attempt_at, created_at, sent_at
FROM email_delivery WHERE workspace_id = ? AND status = 'pending' AND next_attempt_at <= ?
ORDER BY next_attempt_at ASC, fire_at ASC LIMIT ?`,
		s.workspace, now, limit)
	if err != nil {
		return nil, err
	}
	out := make([]EmailDeliveryRow, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 17 {
			return nil, errors.New("relay: malformed email delivery row")
		}
		out = append(out, EmailDeliveryRow{
			ID:          asString(r[0]),
			Channel:     asString(r[1]),
			ReminderID:  asString(r[2]),
			FireAt:      asInt(r[3]),
			Recipient:   asString(r[4]),
			ContentMode: asString(r[5]),
			Title:       asString(r[6]),
			Body:        asString(r[7]),
			Project:     asString(r[8]),
			DueAt:       asInt(r[9]),
			Timezone:    asString(r[10]),
			Status:      asString(r[11]),
			Attempts:    asInt(r[12]),
			LastError:   asString(r[13]),
			NextAt:      asInt(r[14]),
			CreatedAt:   asInt(r[15]),
			SentAt:      asInt(r[16]),
		})
	}
	return out, nil
}

// ResetSendingEmailDeliveries puts deliveries left in sending by a stopped
// process back into the pending queue. The relay runs a single worker.
func (s *Store) ResetSendingEmailDeliveries(ctx context.Context) error {
	_, err := s.db.Execute(ctx,
		"UPDATE email_delivery SET status = 'pending' WHERE workspace_id = ? AND status = 'sending'",
		s.workspace)
	return err
}

// ClaimEmailDelivery moves a due delivery from pending to sending. It
// reports false when another worker or schedule change already took it.
func (s *Store) ClaimEmailDelivery(ctx context.Context, id string) (bool, error) {
	res, err := s.db.Execute(ctx,
		"UPDATE email_delivery SET status = 'sending' WHERE id = ? AND workspace_id = ? AND status = 'pending'",
		id, s.workspace)
	if err != nil {
		return false, err
	}
	return res.Changes > 0, nil
}

// FinishEmailDelivery records the outcome of one delivery attempt.
func (s *Store) FinishEmailDelivery(ctx context.Context, row EmailDeliveryRow, status, lastError string, attempts int, nextAttemptAt, now int64) error {
	var delivery mysqlite.Statement
	switch status {
	case "sent":
		delivery = mysqlite.Statement{
			SQL:  "UPDATE email_delivery SET status = 'sent', attempts = ?, last_error = '', sent_at = ? WHERE id = ? AND workspace_id = ?",
			Args: []any{attempts, now, row.ID, s.workspace},
		}
	case "pending":
		delivery = mysqlite.Statement{
			SQL:  "UPDATE email_delivery SET status = 'pending', attempts = ?, last_error = ?, next_attempt_at = ? WHERE id = ? AND workspace_id = ?",
			Args: []any{attempts, lastError, nextAttemptAt, row.ID, s.workspace},
		}
	case "canceled":
		delivery = mysqlite.Statement{
			SQL:  "UPDATE email_delivery SET status = 'canceled', last_error = ? WHERE id = ? AND workspace_id = ?",
			Args: []any{lastError, row.ID, s.workspace},
		}
	default:
		status = "failed"
		delivery = mysqlite.Statement{
			SQL:  "UPDATE email_delivery SET status = 'failed', attempts = ?, last_error = ?, next_attempt_at = 0 WHERE id = ? AND workspace_id = ?",
			Args: []any{attempts, lastError, row.ID, s.workspace},
		}
	}
	stmts := []mysqlite.Statement{delivery}
	if status != "pending" {
		stmts = append(stmts, mysqlite.Statement{
			SQL: `UPDATE email_reminder SET status = CASE
  WHEN EXISTS (SELECT 1 FROM email_delivery d WHERE d.workspace_id = ? AND d.reminder_id = ? AND d.fire_at = ? AND d.status IN ('pending', 'sending')) THEN 'pending'
  ELSE ?
END, updated_at = ?
WHERE workspace_id = ? AND reminder_id = ? AND fire_at = ?`,
			Args: []any{s.workspace, row.ReminderID, row.FireAt, status, now, s.workspace, row.ReminderID, row.FireAt},
		})
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}
