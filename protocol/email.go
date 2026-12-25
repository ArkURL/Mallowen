package protocol

// Email content modes. Generic sends no task content to the server; full
// sends the title and note so the email can include them.
const (
	EmailContentGeneric = "generic"
	EmailContentFull    = "full"
)

// EmailConfig is the workspace email reminder configuration returned by
// GET /v1/email/config and PUT /v1/email/config.
type EmailConfig struct {
	Enabled     bool   `json:"enabled"`
	Recipient   string `json:"recipient"`
	ContentMode string `json:"content_mode"`
	Verified    bool   `json:"verified"`
	ServerReady bool   `json:"server_ready"`
	From        string `json:"from,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

// EmailConfigUpdate is the body of PUT /v1/email/config.
type EmailConfigUpdate struct {
	Enabled     bool   `json:"enabled"`
	Recipient   string `json:"recipient"`
	ContentMode string `json:"content_mode"`
}

// EmailVerifyResult is the response to POST /v1/email/verify.
type EmailVerifyResult struct {
	Sent      bool  `json:"sent"`
	ExpiresAt int64 `json:"expires_at,omitempty"`
}

// EmailVerifyConfirm is the body of POST /v1/email/verify/confirm.
type EmailVerifyConfirm struct {
	Code string `json:"code"`
}

// EmailReminder is one desired email reminder sent in a schedule update.
type EmailReminder struct {
	ReminderID string `json:"reminder_id"`
	TodoID     string `json:"todo_id"`
	FireAt     int64  `json:"fire_at"`
	DueAt      int64  `json:"due_at,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
	Title      string `json:"title,omitempty"`
	Body       string `json:"body,omitempty"`
	Project    string `json:"project,omitempty"`
}

// EmailScheduleRequest is the body of PUT /v1/email/reminders.
type EmailScheduleRequest struct {
	BaseSeq   int64           `json:"base_seq"`
	Reminders []EmailReminder `json:"reminders"`
}

// EmailScheduleResult is the response to PUT /v1/email/reminders.
type EmailScheduleResult struct {
	Scheduled   int   `json:"scheduled"`
	SkippedPast int   `json:"skipped_past"`
	Cancelled   int   `json:"cancelled"`
	NextFireAt  int64 `json:"next_fire_at,omitempty"`
	ServerTime  int64 `json:"server_time"`
}

// EmailReminderInfo is a pending reminder shown by GET /v1/email/reminders.
type EmailReminderInfo struct {
	ReminderID string `json:"reminder_id"`
	TodoID     string `json:"todo_id"`
	FireAt     int64  `json:"fire_at"`
	Title      string `json:"title"`
	Status     string `json:"status"`
}

// EmailReminderList is the response to GET /v1/email/reminders.
type EmailReminderList struct {
	Reminders  []EmailReminderInfo `json:"reminders"`
	NextFireAt int64               `json:"next_fire_at,omitempty"`
	UpdatedAt  int64               `json:"updated_at"`
}

// EmailDelivery is one delivery attempt record from
// GET /v1/email/deliveries.
type EmailDelivery struct {
	ID         string `json:"id"`
	Channel    string `json:"channel,omitempty"`
	ReminderID string `json:"reminder_id"`
	FireAt     int64  `json:"fire_at"`
	Recipient  string `json:"recipient"`
	Status     string `json:"status"`
	Attempts   int    `json:"attempts"`
	LastError  string `json:"last_error,omitempty"`
	SentAt     int64  `json:"sent_at,omitempty"`
}

// EmailDeliveryList is the response to GET /v1/email/deliveries.
type EmailDeliveryList struct {
	Deliveries []EmailDelivery `json:"deliveries"`
}

// EmailTestResult is the response to POST /v1/email/test.
type EmailTestResult struct {
	Sent bool `json:"sent"`
}
