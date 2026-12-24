package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/platform"
	"github.com/arkurl/Mallowen/skills"
)

const agentDocsURL = "https://github.com/ArkURL/Mallowen/blob/main/docs/agent-cli.md"

// Test hooks for the CLI installer.
var (
	cliInstallDir = func() string {
		return filepath.Join(platform.RealHome(), ".local", "bin")
	}
	cliLookPath = exec.LookPath
	cliInstall  = installMallowenCLI
)

func installedCLIPath() string {
	p := filepath.Join(cliInstallDir(), "mallowen-cli")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

func findMallowenCLI() (string, bool) {
	if p := installedCLIPath(); p != "" {
		return p, true
	}
	if p, err := cliLookPath("mallowen-cli"); err == nil && p != "" {
		return p, true
	}
	return "", false
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// cliCommand returns how to invoke mallowen-cli in a shell on this Mac.
func (u *uiApp) cliCommand() string {
	if _, err := cliLookPath("mallowen-cli"); err == nil {
		return "mallowen-cli"
	}
	if p := installedCLIPath(); p != "" {
		return shellQuote(p)
	}
	return "mallowen-cli"
}

func (u *uiApp) agentInstallPrompt(cmd string) string {
	return u.tf("settings.agent_prompt_text", cmd, cmd)
}

func (u *uiApp) agentSkillTargetID() string {
	if u.agentSkillTarget == "" {
		return "all"
	}
	return u.agentSkillTarget
}

func (u *uiApp) agentSkillCommand(cmd string) string {
	return cmd + " skill install --target " + u.agentSkillTargetID()
}

// agentMCPConfig is the JSON snippet an MCP client can use to launch the
// local Mallowen MCP server.
func (u *uiApp) agentMCPConfig() string {
	command := "mallowen-cli"
	if _, err := cliLookPath("mallowen-cli"); err != nil {
		if p := installedCLIPath(); p != "" {
			command = p
		}
	}
	args := []string{}
	if mygo.IsDev() {
		args = append(args, "--dev")
	}
	args = append(args, "mcp")
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"mallowen": map[string]any{
				"command": command,
				"args":    args,
			},
		},
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return string(b)
}

// installMallowenCLI installs the standalone mallowen-cli binary into
// ~/.local/bin. In dev builds it builds ./cmd/mallowen-cli from the repo when
// available; release builds download the separate release asset.
// MALLOWEN_CLI_SOURCE copies a local file instead.
func installMallowenCLI(ctx context.Context) error {
	dir := cliInstallDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, "mallowen-cli")
	tmp, err := os.CreateTemp(dir, ".mallowen-cli-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	cleanup := func() { _ = os.Remove(tmpName) }
	if src := strings.TrimSpace(os.Getenv("MALLOWEN_CLI_SOURCE")); src != "" {
		if err := copyFile(src, tmpName); err != nil {
			cleanup()
			return err
		}
	} else if !devBuildCLI(ctx, tmpName) {
		if err := downloadCLI(ctx, tmpName); err != nil {
			cleanup()
			return err
		}
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		cleanup()
		return err
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// devBuildCLI builds the CLI from the current checkout for mygo dev builds.
func devBuildCLI(ctx context.Context, target string) bool {
	if !mygo.IsDev() {
		return false
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return false
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "mallowen-cli")); err != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", target, "./cmd/mallowen-cli")
	cmd.Dir = root
	return cmd.Run() == nil
}

func downloadCLI(ctx context.Context, target string) error {
	url := strings.TrimSpace(os.Getenv("MALLOWEN_CLI_URL"))
	if url == "" {
		url = fmt.Sprintf("https://github.com/ArkURL/Mallowen/releases/latest/download/mallowen-cli-%s-%s", runtime.GOOS, runtime.GOARCH)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, 64<<20))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 {
		return errors.New("download is empty")
	}
	return nil
}

func (u *uiApp) installCLI() {
	if u.agentInstalling {
		return
	}
	u.agentInstalling = true
	u.agentInstallErr = ""
	if u.settingsWin != nil {
		u.settingsWin.Invalidate()
	}
	u.pairingGo(func() {
		err := cliInstall(context.Background())
		u.updateUI(func() {
			u.agentInstalling = false
			if err != nil {
				u.agentInstallErr = err.Error()
			} else {
				u.agentInstallErr = ""
			}
			if u.settingsWin != nil {
				u.settingsWin.Invalidate()
			}
		})
	})
}

// agentMarkdown renders a short Markdown description with compact typography
// that matches the settings page.
func (u *uiApp) agentMarkdown(c *ui.Context, text string) {
	u.agentMarkdownWith(c, text, c.Theme().TextMuted, 11)
}

func (u *uiApp) agentMarkdownWith(c *ui.Context, text string, color ui.Color, size float32) {
	th := markdown.DefaultTheme(c.Theme())
	th.FontSize = size
	th.LineHeight = 1.45
	th.Text = color
	th.Strong = c.Theme().Text
	th.StrongWeight = 600
	th.Code = c.Theme().Text
	th.CodeBackground = c.Theme().Text.Alpha(0.07)
	th.BlockSpacing = 0.45
	th.ItemSpacing = 0.2
	opts := markdown.Options{Theme: th}
	ui.Column(c).AlignSelf(ui.Stretch).Children(func() {
		markdown.View(c, text, &opts)
	})
}

func (u *uiApp) agentCopyButton(c *ui.Context, content string) {
	label := u.t("settings.copy")
	btn := ui.Row(c).Width(28).Height(28).Center().Radius(7).
		Border(1, c.Theme().Border).Background(c.Theme().Surface).
		Cursor(ui.CursorPointer).Label(label).Role(ui.RoleButton)
	if btn.Hovered() {
		btn.Background(c.Theme().SurfaceHover)
	}
	btn.Children(func() {
		components.Icon(c, lucide.Copy).Size(13, 13).TextColor(c.Theme().TextMuted)
	})
	components.Tooltip(c, btn, label)
	if btn.Clicked() {
		c.WriteClipboard(content)
		c.Toast(u.t("status.copied"))
	}
}

func (u *uiApp) agentSkillTargetName(id string) string {
	if id == "all" {
		return u.t("settings.agent_skill_all")
	}
	if t, ok := skills.TargetByID(id); ok {
		key := "settings.agent_skill_target_" + t.ID
		if name := u.t(key); name != key {
			return name
		}
		return t.Name
	}
	return id
}

func (u *uiApp) agentCodeBlock(c *ui.Context, content string, mono bool) {
	box := ui.Column(c).AlignSelf(ui.Stretch).Padding(10, 12).Radius(9).
		Background(c.Theme().Text.Alpha(0.04)).Border(1, c.Theme().Border)
	box.Children(func() {
		txt := ui.Text(c, content).FontSize(11.5).TextColor(c.Theme().Text).LineHeight(1.5)
		if mono {
			txt.Font("Menlo")
		}
	})
}

// agentCard is one feature block on the Agent settings page.
func (u *uiApp) agentCard(c *ui.Context, title, desc string, trailing func(), body func()) {
	card := ui.Column(c).AlignSelf(ui.Stretch).Padding(14).Gap(10).Radius(12).
		Background(c.Theme().Surface).Border(1, c.Theme().Border).
		Shadow(0, 1, 2, 0, c.Theme().Text.Alpha(0.04))
	card.Children(func() {
		head := ui.Row(c).AlignSelf(ui.Stretch).Gap(12).AlignItems(ui.Center)
		head.Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(12.5).Bold()
				if desc != "" {
					u.agentMarkdown(c, desc)
				}
			})
			if trailing != nil {
				trailing()
			}
		})
		if body != nil {
			body()
		}
	})
}

func (u *uiApp) settingsAgent(c *ui.Context) {
	ui.Column(c).AlignSelf(ui.Stretch).Gap(14).Children(func() {
		// Header
		ui.Column(c).AlignSelf(ui.Stretch).Gap(6).Children(func() {
			u.settingsHeader(c, u.t("settings.agent"))
			u.agentMarkdown(c, u.t("settings.agent_desc"))
		})

		// 1. CLI install
		u.agentCard(c, u.t("settings.agent_cli_group"), u.t("settings.agent_cli_desc"), func() {
			_, installed := findMallowenCLI()
			label := u.t("settings.agent_install_cli")
			if installed {
				label = u.t("settings.agent_reinstall_cli")
			}
			if u.agentInstalling {
				label = u.t("settings.agent_installing")
			}
			var btn ui.Element
			if !installed && !u.agentInstalling {
				btn = ui.PrimaryButton(c, label)
			} else {
				btn = ui.Button(c, label)
			}
			btn.Disabled(u.agentInstalling)
			if btn.Clicked() {
				u.installCLI()
			}
		}, func() {
			ui.Row(c).AlignSelf(ui.Stretch).Gap(7).AlignItems(ui.Center).Children(func() {
				if u.agentInstalling {
					components.Spinner(c, components.SpinnerRing).Size(12, 12).Label(u.t("settings.agent_cli_installing"))
					ui.Text(c, u.t("settings.agent_cli_installing")).FontSize(10.5).TextColor(c.Theme().TextMuted)
					return
				}
				if u.agentInstallErr != "" {
					dot := ui.Column(c).Width(6).Height(6).Radius(3).Background(c.Theme().Danger)
					_ = dot
					ui.Text(c, u.tf("settings.agent_cli_failed", u.agentInstallErr)).FontSize(10.5).TextColor(c.Theme().Danger)
					return
				}
				path, installed := findMallowenCLI()
				if installed {
					dot := ui.Column(c).Width(6).Height(6).Radius(3).Background(c.Theme().Accent)
					_ = dot
					ui.Text(c, u.t("settings.agent_cli_installed_label")).FontSize(10.5).TextColor(c.Theme().Accent)
					ui.Text(c, path).Font("Menlo").FontSize(10.5).TextColor(c.Theme().TextMuted)
				} else {
					dot := ui.Column(c).Width(6).Height(6).Radius(3).Background(c.Theme().TextMuted.Alpha(0.5))
					_ = dot
					ui.Text(c, u.t("settings.agent_cli_not_installed")).FontSize(10.5).TextColor(c.Theme().TextMuted)
				}
			})
		})

		cmd := u.cliCommand()
		// 2. Skill
		skillCmd := u.agentSkillCommand(cmd)
		u.agentCard(c, u.t("settings.agent_skill_install"), u.t("settings.agent_skill_install_desc"), func() {
			u.agentCopyButton(c, skillCmd)
		}, func() {
			ui.Row(c).AlignSelf(ui.Stretch).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, u.t("settings.agent_skill_target")).FontSize(10.5).TextColor(c.Theme().TextMuted)
				ids := []string{"all"}
				names := []string{u.agentSkillTargetName("all")}
				for _, t := range skills.Targets() {
					ids = append(ids, t.ID)
					names = append(names, u.agentSkillTargetName(t.ID))
				}
				selected := names[0]
				for i, id := range ids {
					if id == u.agentSkillTargetID() {
						selected = names[i]
						break
					}
				}
				sel := ui.Select(c, &selected, names).Width(180).Label(u.t("settings.agent_skill_target"))
				if sel.Changed() {
					for i, name := range names {
						if name == selected {
							u.agentSkillTarget = ids[i]
							break
						}
					}
				}
			})
			u.agentCodeBlock(c, skillCmd, true)
		})

		// 3. Let an agent install
		prompt := u.agentInstallPrompt(cmd)
		u.agentCard(c, u.t("settings.agent_agent_prompt"), u.t("settings.agent_agent_prompt_desc"), func() {
			u.agentCopyButton(c, prompt)
		}, func() {
			box := ui.Column(c).AlignSelf(ui.Stretch).Padding(10, 12).Radius(9).
				Background(c.Theme().Text.Alpha(0.04)).Border(1, c.Theme().Border)
			box.Children(func() {
				u.agentMarkdownWith(c, prompt, c.Theme().Text, 11.5)
			})
		})

		// 4. MCP config
		mcpConfig := u.agentMCPConfig()
		u.agentCard(c, u.t("settings.agent_mcp_config"), u.t("settings.agent_mcp_desc"), func() {
			u.agentCopyButton(c, mcpConfig)
		}, func() {
			u.agentCodeBlock(c, mcpConfig, true)
		})

		// 5. Common CLI usage
		usage := cmd + " --json todos list\n" + cmd + " --json todos add \"写周报\" --due tomorrow\n" + cmd + " doctor"
		u.agentCard(c, u.t("settings.agent_usage_title"), u.t("settings.agent_usage_desc"), func() {
			u.agentCopyButton(c, usage)
		}, func() {
			u.agentCodeBlock(c, usage, true)
		})

		ui.Link(c, u.t("settings.agent_docs"), agentDocsURL).FontSize(10.5)
	})
}
