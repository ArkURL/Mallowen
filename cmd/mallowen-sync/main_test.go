package main

import (
	"testing"

	"github.com/arkurl/Mallowen/internal/relay"
)

func TestNewEmailSenderProviderSelection(t *testing.T) {
	const from = "Mallowen <reminders@example.com>"
	cases := []struct {
		name     string
		opts     emailOptions
		wantNil  bool
		wantType string
		wantErr  bool
	}{
		{name: "disabled", opts: emailOptions{From: from}, wantNil: true},
		{name: "auto smtp", opts: emailOptions{From: from, SMTPHost: "smtp.example.com"}, wantType: "smtp"},
		{name: "auto resend key only", opts: emailOptions{From: from, ResendKey: "re_test"}, wantType: "resend"},
		{name: "auto resend host and key", opts: emailOptions{From: from, SMTPHost: "smtp.resend.com", ResendKey: "re_test"}, wantType: "resend"},
		{name: "auto resend host without key stays smtp", opts: emailOptions{From: from, SMTPHost: "smtp.resend.com"}, wantType: "smtp"},
		{name: "auto other host with key stays smtp", opts: emailOptions{From: from, SMTPHost: "smtp.example.com", ResendKey: "re_test"}, wantType: "smtp"},
		{name: "explicit resend", opts: emailOptions{Provider: "resend", From: from, ResendKey: "re_test"}, wantType: "resend"},
		{name: "explicit resend missing key", opts: emailOptions{Provider: "resend", From: from}, wantErr: true},
		{name: "explicit smtp", opts: emailOptions{Provider: "smtp", From: from, SMTPHost: "smtp.example.com"}, wantType: "smtp"},
		{name: "explicit smtp missing host", opts: emailOptions{Provider: "smtp", From: from}, wantErr: true},
		{name: "unknown provider", opts: emailOptions{Provider: "postmark", From: from, SMTPHost: "smtp.example.com"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sender, provider, err := newEmailSender(tc.opts)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("newEmailSender succeeded with provider %q, want error", provider)
				}
				return
			}
			if err != nil {
				t.Fatalf("newEmailSender: %v", err)
			}
			if tc.wantNil {
				if sender != nil || provider != "" {
					t.Fatalf("sender = %T, provider = %q, want disabled", sender, provider)
				}
				return
			}
			switch tc.wantType {
			case "smtp":
				if _, ok := sender.(*relay.SMTPSender); !ok || provider != "smtp" {
					t.Fatalf("sender = %T, provider = %q, want SMTP", sender, provider)
				}
			case "resend":
				if _, ok := sender.(*relay.ResendSender); !ok || provider != "resend" {
					t.Fatalf("sender = %T, provider = %q, want Resend", sender, provider)
				}
			}
		})
	}
}
