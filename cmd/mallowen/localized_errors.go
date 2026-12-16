//go:build darwin || windows || linux

package main

import "strings"

// localizedErrors maps app-layer errors to translation keys so the UI does
// not show raw English messages in the Chinese interface.
var localizedErrors = map[string]string{
	"todo not found":                                         "app.err_todo_not_found",
	"this name is reserved":                                  "app.err_name_reserved",
	"project name is empty":                                  "app.err_project_name_empty",
	"tag name is empty":                                      "app.err_tag_name_empty",
	"unknown project":                                        "app.err_unknown_project",
	"unknown tag":                                            "app.err_unknown_tag",
	"the Inbox cannot be renamed":                            "app.err_inbox_rename",
	"the Inbox cannot be deleted":                            "app.err_inbox_delete",
	"no Inbox to move tasks to":                              "app.err_no_inbox",
	"color is not #rrggbb or #rrggbbaa":                      "app.err_bad_color",
	"missing todo":                                           "app.err_missing_todo",
	"missing todo or project":                                "app.err_missing_todo",
	"no project selected":                                    "app.err_no_project",
	"title is empty":                                         "app.err_title_empty",
	"comment is empty":                                       "app.err_comment_empty",
	"reminders are unavailable":                              "app.err_reminders_unavailable",
	"attachments are not available":                          "app.err_attachments_unavailable",
	"image is larger than 20 MB":                             "app.err_image_too_large",
	"image has no pixels":                                    "app.err_image_invalid",
	"keychain is unavailable":                                "app.err_keychain_unavailable",
	"e2ee: workspace key is missing; pair this device again": "app.err_workspace_key_missing",
	"no device public keys available for key rotation":       "app.err_no_device_keys",
	"sync: nothing to snapshot yet":                          "app.err_nothing_to_snapshot",
	"backup has no picture files":                            "app.err_backup_no_pictures",
	"project id is empty":                                    "app.err_invalid_import",
	"todo id is empty":                                       "app.err_invalid_import",
}

var localizedErrorPrefixes = []struct {
	prefix string
	key    string
}{
	{"unknown image ", "app.err_unknown_image"},
	{"e2ee: workspace key is missing", "app.err_workspace_key_missing"},
	{"e2ee: missing key envelope", "app.err_missing_key_envelope"},
	{"e2ee: key envelope version", "app.err_key_envelope_mismatch"},
	{"e2ee: plaintext", "app.err_plaintext_rejected"},
	{"sync: plaintext", "app.err_plaintext_rejected"},
	{"sync: invalid server URL", "app.err_sync_url"},
	{"sync: empty", "app.err_invalid_snapshot"},
	{"sync: snapshot", "app.err_invalid_snapshot"},
	{"invalid export:", "app.err_invalid_export"},
	{"unsupported export version", "app.err_unsupported_export"},
	{"backup has no database", "app.err_backup_no_database"},
	{"open backup:", "app.err_open_backup"},
	{"read backup:", "app.err_read_backup"},
	{"invalid path ", "app.err_invalid_path"},
	{"read attachment ", "app.err_read_attachment"},
	{"attachment ", "app.err_invalid_attachment"},
	{"invalid attachment ", "app.err_invalid_attachment"},
	{"duplicate project ", "app.err_invalid_import"},
	{"duplicate todo ", "app.err_invalid_import"},
	{"todo ", "app.err_invalid_import"},
	{"comment ", "app.err_invalid_import"},
	{"invalid comment ", "app.err_invalid_import"},
	{"invalid reminder ", "app.err_invalid_import"},
	{"reminder ", "app.err_invalid_import"},
	{"invalid snapshot:", "app.err_invalid_snapshot"},
	{"unsupported snapshot version", "app.err_invalid_snapshot"},
	{"snapshot covers ", "app.err_invalid_snapshot"},
	{"snapshot has no projects", "app.err_invalid_snapshot"},
}

// errorText returns a localized message for known errors, or the raw error
// text for anything else (network failures, system errors, and so on).
func (u *uiApp) errorText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if key, ok := localizedErrors[msg]; ok {
		return u.t(key)
	}
	for _, p := range localizedErrorPrefixes {
		if strings.HasPrefix(msg, p.prefix) {
			return u.t(p.key)
		}
	}
	return msg
}
