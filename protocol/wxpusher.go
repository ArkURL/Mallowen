package protocol

// WxPusherConfig is the workspace WxPusher reminder configuration. The SPT
// token is write-only: responses only expose whether it is configured and a
// short hint, never the token itself.
type WxPusherConfig struct {
	Enabled       bool   `json:"enabled"`
	SPTConfigured bool   `json:"spt_configured"`
	SPTHint       string `json:"spt_hint,omitempty"`
	ContentMode   string `json:"content_mode"`
	ServerReady   bool   `json:"server_ready"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// WxPusherConfigUpdate updates the WxPusher configuration. An empty SPT keeps
// the stored token, so clients can toggle or change the content mode without
// re-entering it.
type WxPusherConfigUpdate struct {
	Enabled     bool   `json:"enabled"`
	SPT         string `json:"spt,omitempty"`
	ContentMode string `json:"content_mode"`
}

// WxPusherTestResult is the response to POST /v1/wxpusher/test.
type WxPusherTestResult struct {
	Sent bool `json:"sent"`
}
