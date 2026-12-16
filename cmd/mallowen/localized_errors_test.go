//go:build darwin || windows || linux

package main

import (
	"errors"
	"testing"

	"github.com/arkurl/Mallowen/internal/i18n"
)

func TestLocalizedErrors(t *testing.T) {
	u := newTestUI(t)
	u.app.Language = i18n.ZH

	if got := u.errorText(errors.New("this name is reserved")); got != "这个名称已被占用" {
		t.Fatalf("reserved name error = %q", got)
	}
	if got := u.errorText(errors.New("read backup: boom")); got != "无法读取备份文件" {
		t.Fatalf("prefixed backup error = %q", got)
	}
	if got := u.errorText(errors.New("dial tcp: connection refused")); got != "dial tcp: connection refused" {
		t.Fatalf("unknown error changed to %q", got)
	}

	u.app.Status = ""
	u.fail(errors.New("the Inbox cannot be deleted"))
	if got := u.statusText(); got != "收件箱不能删除" {
		t.Fatalf("status text = %q", got)
	}

	u.app.Language = i18n.EN
	if got := u.errorText(errors.New("this name is reserved")); got != "That name is reserved" {
		t.Fatalf("English reserved name error = %q", got)
	}
}
