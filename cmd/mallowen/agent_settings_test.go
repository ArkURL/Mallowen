//go:build darwin || windows || linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAgentSettingsPageInstallsCLIAndCopiesCommands(t *testing.T) {
	prevDir, prevLook, prevInstall := cliInstallDir, cliLookPath, cliInstall
	t.Cleanup(func() {
		cliInstallDir, cliLookPath, cliInstall = prevDir, prevLook, prevInstall
	})
	dir := t.TempDir()
	cliInstallDir = func() string { return dir }
	cliLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	cliInstall = installMallowenCLI
	src := filepath.Join(t.TempDir(), "mallowen-cli")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MALLOWEN_CLI_SOURCE", src)

	u := previewUI(t)
	u.settingsSection = "agent"
	tt := ui.NewTester(u.settingsView, 980, 1000)
	styleTester(tt)
	tt.Frame()
	if !tt.HasText("安装命令行工具") {
		t.Fatalf("agent page missing install button: %q", tt.Texts())
	}
	if !tt.HasText("skill install --target all") || !tt.HasText("mcpServers") {
		t.Fatalf("agent page missing commands: %q", tt.Texts())
	}
	u.agentSkillTarget = "claude"
	tt.Frame()
	if !tt.HasText("skill install --target claude") {
		t.Fatalf("skill target selector did not update command: %q", tt.Texts())
	}
	u.agentSkillTarget = "all"
	tt.Frame()
	if cfg := u.agentMCPConfig(); !strings.Contains(cfg, "mcpServers") || !strings.Contains(cfg, "mallowen-cli") {
		t.Fatalf("MCP config = %q", cfg)
	}
	if !tt.HasText(u.t("settings.agent_agent_prompt")) {
		t.Fatalf("agent page missing prompt section: %q", tt.Texts())
	}
	if err := tt.Click(u.t("settings.copy")); err != nil {
		t.Fatalf("copy skill command: %v", err)
	}
	tt.Frame()
	if !strings.Contains(tt.Clipboard(), "skill install") {
		t.Fatalf("clipboard = %q, want skill install command", tt.Clipboard())
	}

	if err := tt.Click("安装命令行工具"); err != nil {
		t.Fatalf("install CLI: %v", err)
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(dir, "mallowen-cli")); err != nil {
		t.Fatalf("CLI was not installed: %v", err)
	}
	if !tt.HasText("已安装") {
		t.Fatalf("agent page did not show installed state: %q", tt.Texts())
	}
	if !tt.HasText(u.t("settings.agent_reinstall_cli")) {
		t.Fatalf("install button did not switch to reinstall: %q", tt.Texts())
	}
}

func TestAgentSettingsShowsInstallError(t *testing.T) {
	prevDir, prevLook, prevInstall := cliInstallDir, cliLookPath, cliInstall
	t.Cleanup(func() {
		cliInstallDir, cliLookPath, cliInstall = prevDir, prevLook, prevInstall
	})
	cliInstallDir = func() string { return t.TempDir() }
	cliLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	cliInstall = func(context.Context) error { return errors.New("offline") }

	u := previewUI(t)
	u.settingsSection = "agent"
	tt := ui.NewTester(u.settingsView, 980, 1000)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("安装命令行工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("安装失败：offline") {
		t.Fatalf("agent page did not show install error: %q", tt.Texts())
	}
}
