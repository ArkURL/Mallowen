package syncer

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	protocol "github.com/arkurl/mallowen-protocol"
)

// EmailConfig reads the relay's email reminder configuration.
func (c *Client) EmailConfig(ctx context.Context) (protocol.EmailConfig, error) {
	var cfg protocol.EmailConfig
	if err := c.doJSON(ctx, http.MethodGet, "/v1/email/config", nil, &cfg); err != nil {
		return protocol.EmailConfig{}, err
	}
	return cfg, nil
}

// PutEmailConfig updates the relay's email reminder configuration.
func (c *Client) PutEmailConfig(ctx context.Context, update protocol.EmailConfigUpdate) (protocol.EmailConfig, error) {
	var cfg protocol.EmailConfig
	if err := c.doJSON(ctx, http.MethodPut, "/v1/email/config", update, &cfg); err != nil {
		return protocol.EmailConfig{}, err
	}
	return cfg, nil
}

// EmailVerify asks the relay to send a verification code to the recipient.
func (c *Client) EmailVerify(ctx context.Context) (protocol.EmailVerifyResult, error) {
	var result protocol.EmailVerifyResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/email/verify", nil, &result); err != nil {
		return protocol.EmailVerifyResult{}, err
	}
	return result, nil
}

// EmailVerifyConfirm submits the verification code and returns the updated
// configuration.
func (c *Client) EmailVerifyConfirm(ctx context.Context, code string) (protocol.EmailConfig, error) {
	var cfg protocol.EmailConfig
	if err := c.doJSON(ctx, http.MethodPost, "/v1/email/verify/confirm", protocol.EmailVerifyConfirm{Code: code}, &cfg); err != nil {
		return protocol.EmailConfig{}, err
	}
	return cfg, nil
}

// PutEmailReminders replaces the workspace's future email reminder schedule.
func (c *Client) PutEmailReminders(ctx context.Context, req protocol.EmailScheduleRequest) (protocol.EmailScheduleResult, error) {
	var result protocol.EmailScheduleResult
	if err := c.doJSON(ctx, http.MethodPut, "/v1/email/reminders", req, &result); err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	return result, nil
}

// EmailReminders lists pending email reminders on the relay.
func (c *Client) EmailReminders(ctx context.Context) (protocol.EmailReminderList, error) {
	var list protocol.EmailReminderList
	if err := c.doJSON(ctx, http.MethodGet, "/v1/email/reminders", nil, &list); err != nil {
		return protocol.EmailReminderList{}, err
	}
	return list, nil
}

// EmailDeliveries lists recent email delivery records.
func (c *Client) EmailDeliveries(ctx context.Context, limit int) (protocol.EmailDeliveryList, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	query := url.Values{}
	query.Set("limit", strconv.Itoa(limit))
	var list protocol.EmailDeliveryList
	if err := c.doJSON(ctx, http.MethodGet, "/v1/email/deliveries?"+query.Encode(), nil, &list); err != nil {
		return protocol.EmailDeliveryList{}, err
	}
	return list, nil
}

// EmailTest asks the relay to send a test email to the verified recipient.
func (c *Client) EmailTest(ctx context.Context) error {
	if err := c.doJSON(ctx, http.MethodPost, "/v1/email/test", nil, nil); err != nil {
		return fmt.Errorf("sync: test email: %w", err)
	}
	return nil
}
