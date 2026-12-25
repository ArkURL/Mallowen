// Command mallowen-sync runs the self-hosted Mallowen sync relay.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/arkurl/Mallowen/internal/relay"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "listen address")
	dbPath := flag.String("db", "mallowen-sync.db", "relay database file")
	blobDir := flag.String("blobs", "blobs", "attachment directory")
	token := flag.String("token", os.Getenv("MALLOWEN_SYNC_TOKEN"), "initial device token; generated when empty")
	deviceName := flag.String("device-name", "", "name for the initial device")
	maxBlob := flag.Int64("max-blob", relay.DefaultMaxBlob, "maximum attachment size in bytes")
	blobQuota := flag.Int64("blob-quota", relay.DefaultBlobQuota, "attachment storage cap in bytes; 0 means unlimited")
	cert := flag.String("cert", "", "TLS certificate file")
	key := flag.String("key", "", "TLS key file")
	addDevice := flag.Bool("add-device", false, "create one more device token and exit")
	backupPath := flag.String("backup", "", "write a backup archive and exit")
	restorePath := flag.String("restore", "", "restore a backup archive and exit; stop the relay first")
	force := flag.Bool("force", false, "replace existing data when restoring")
	backupDir := flag.String("backup-dir", "", "write automatic backups here; empty disables them")
	backupEvery := flag.Duration("backup-every", 24*time.Hour, "how often to write an automatic backup")
	backupKeep := flag.Int("backup-keep", 7, "how many automatic backups to keep")
	emailProvider := flag.String("email-provider", envDefault("MALLOWEN_EMAIL_PROVIDER", "auto"), "email sender: auto, smtp or resend")
	emailSMTPHost := flag.String("email-smtp-host", os.Getenv("MALLOWEN_EMAIL_SMTP_HOST"), "SMTP host for email reminders; empty disables email")
	emailSMTPPort := flag.Int("email-smtp-port", envInt("MALLOWEN_EMAIL_SMTP_PORT", 587), "SMTP port")
	emailSMTPUser := flag.String("email-smtp-user", os.Getenv("MALLOWEN_EMAIL_SMTP_USER"), "SMTP username")
	emailSMTPPass := flag.String("email-smtp-pass", os.Getenv("MALLOWEN_EMAIL_SMTP_PASSWORD"), "SMTP password (prefer MALLOWEN_EMAIL_SMTP_PASSWORD)")
	emailFrom := flag.String("email-from", os.Getenv("MALLOWEN_EMAIL_FROM"), "From address, for example Mallowen <reminders@example.com>")
	emailTLS := flag.String("email-smtp-tls", envDefault("MALLOWEN_EMAIL_SMTP_TLS", "starttls"), "SMTP TLS mode: starttls, tls or none")
	emailResendKey := flag.String("email-resend-key", envDefault("MALLOWEN_RESEND_API_KEY", os.Getenv("RESEND_API_KEY")), "Resend API key (prefer MALLOWEN_RESEND_API_KEY)")
	emailResendBaseURL := flag.String("email-resend-base-url", os.Getenv("MALLOWEN_EMAIL_RESEND_BASE_URL"), "Resend API base URL; empty uses https://api.resend.com")
	wxpusher := flag.Bool("wxpusher", envBool("MALLOWEN_WXPUSHER", true), "enable the WxPusher reminder channel")
	wxpusherBaseURL := flag.String("wxpusher-base-url", os.Getenv("MALLOWEN_WXPUSHER_BASE_URL"), "WxPusher API base URL; empty uses https://wxpusher.zjiecode.com")
	adminToken := flag.String("admin-token", os.Getenv("MALLOWEN_ADMIN_TOKEN"), "token for the /admin operations panel; empty disables it")
	flag.Parse()

	if *restorePath != "" {
		if !*force && dataPresent(*dbPath, *blobDir) {
			log.Fatalf("refusing to replace existing data in %s; stop the relay and pass -force to restore over it", *dbPath)
		}
		if err := relay.RestoreArchive(context.Background(), *dbPath, *blobDir, *restorePath); err != nil {
			log.Fatalf("restore: %v", err)
		}
		fmt.Printf("Restored %s into %s and %s\n", *restorePath, *dbPath, *blobDir)
		return
	}
	if dir := filepath.Dir(*dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	ctx := context.Background()
	store, err := relay.OpenStore(ctx, *dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.Close()

	if *backupPath != "" {
		if err := relay.BackupArchive(ctx, store, *blobDir, *backupPath); err != nil {
			log.Fatalf("backup: %v", err)
		}
		fmt.Printf("Backup written to %s\n", *backupPath)
		return
	}

	if *addDevice {
		tok := *token
		if tok == "" {
			tok = newToken()
		}
		name := *deviceName
		if name == "" {
			name, _ = os.Hostname()
		}
		device, err := store.AddDevice(ctx, name, runtime.GOOS, tok)
		if err != nil {
			log.Fatalf("create device: %v", err)
		}
		fmt.Printf("Device token for %s (store it now; it will not be shown again):\n%s\n\n", name, tok)
		fmt.Printf("Device: %s (%s)\n", device.Name, device.ID)
		return
	}

	count, err := store.DeviceCount(ctx)
	if err != nil {
		log.Fatalf("read devices: %v", err)
	}
	if count == 0 {
		tok := *token
		if tok == "" {
			tok = newToken()
		}
		name := *deviceName
		if name == "" {
			name, _ = os.Hostname()
		}
		device, err := store.AddDevice(ctx, name, runtime.GOOS, tok)
		if err != nil {
			log.Fatalf("create initial device: %v", err)
		}
		fmt.Printf("Initial device token (store it now; it will not be shown again):\n%s\n\n", tok)
		fmt.Printf("Device: %s (%s)\n\n", device.Name, device.ID)
	} else if *token != "" {
		log.Printf("server already has devices; -token is ignored")
	}

	logger := log.New(os.Stdout, "", 0)
	server, err := relay.New(store, *blobDir, *maxBlob, logger)
	if err != nil {
		log.Fatalf("start relay: %v", err)
	}
	server.SetBlobQuota(*blobQuota)
	server.SetAdminToken(*adminToken)
	server.SetBackupConfig(*backupDir, *backupEvery, *backupKeep)
	sender, provider, err := newEmailSender(emailOptions{
		Provider:      *emailProvider,
		SMTPHost:      *emailSMTPHost,
		SMTPPort:      *emailSMTPPort,
		SMTPUser:      *emailSMTPUser,
		SMTPPass:      *emailSMTPPass,
		SMTPTLS:       *emailTLS,
		From:          *emailFrom,
		ResendKey:     *emailResendKey,
		ResendBaseURL: *emailResendBaseURL,
	})
	if err != nil {
		log.Fatalf("configure email: %v", err)
	}
	if sender != nil {
		server.SetEmailSender(sender, *emailFrom)
	}
	if *wxpusher {
		wxSender, err := relay.NewWxPusherSender(relay.WxPusherSenderConfig{BaseURL: *wxpusherBaseURL})
		if err != nil {
			log.Fatalf("configure wxpusher: %v", err)
		}
		server.SetWxPusherSender(wxSender)
	}

	fmt.Printf("Mallowen sync relay\n  workspace: %s\n  database:  %s\n  blobs:     %s\n  listening: %s\n",
		store.WorkspaceID(), *dbPath, *blobDir, *addr)
	if *backupDir != "" {
		fmt.Printf("  backups:   %s every %s, keeping %d\n", *backupDir, *backupEvery, *backupKeep)
	}
	if sender != nil {
		if provider == "resend" {
			fmt.Printf("  email:     resend API from %s\n", strings.TrimSpace(*emailFrom))
		} else {
			fmt.Printf("  email:     smtp %s:%d from %s\n", strings.TrimSpace(*emailSMTPHost), *emailSMTPPort, strings.TrimSpace(*emailFrom))
		}
	}
	if *wxpusher {
		fmt.Printf("  wxpusher:  enabled\n")
	} else {
		fmt.Printf("  wxpusher:  disabled\n")
	}
	if strings.TrimSpace(*adminToken) != "" {
		fmt.Printf("  admin:     http://%s/admin\n", *addr)
	} else {
		fmt.Printf("  admin:     disabled (set -admin-token or MALLOWEN_ADMIN_TOKEN)\n")
	}
	if *cert == "" && *key == "" && !loopback(*addr) {
		fmt.Printf("warning: listening without TLS; put a TLS proxy in front of it\n")
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *backupDir != "" {
		go server.RunBackupLoop(stopCtx)
	}
	go server.RunEmailWorker(stopCtx)
	go func() {
		<-stopCtx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()

	if (*cert == "") != (*key == "") {
		log.Fatal("both -cert and -key are needed for TLS")
	}
	if *cert != "" {
		err = httpServer.ListenAndServeTLS(*cert, *key)
	} else {
		err = httpServer.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

type emailOptions struct {
	Provider      string
	SMTPHost      string
	SMTPPort      int
	SMTPUser      string
	SMTPPass      string
	SMTPTLS       string
	From          string
	ResendKey     string
	ResendBaseURL string
}

// newEmailSender selects the configured email provider. In auto mode Resend
// is chosen when an API key is set and either no SMTP host is configured or
// the SMTP host is smtp.resend.com; otherwise SMTP is used. A nil sender means
// email reminders are disabled.
func newEmailSender(opts emailOptions) (relay.EmailSender, string, error) {
	provider := strings.ToLower(strings.TrimSpace(opts.Provider))
	if provider == "" {
		provider = "auto"
	}
	host := strings.ToLower(strings.TrimSpace(opts.SMTPHost))
	key := strings.TrimSpace(opts.ResendKey)
	switch provider {
	case "auto":
		switch {
		case host == "" && key == "":
			return nil, "", nil
		case key != "" && (host == "" || host == "smtp.resend.com"):
			provider = "resend"
		default:
			provider = "smtp"
		}
	case "resend":
	case "smtp":
		if host == "" {
			return nil, "", errors.New("smtp email provider requires -email-smtp-host")
		}
	default:
		return nil, "", fmt.Errorf("unknown email provider %q (use auto, smtp or resend)", provider)
	}
	if provider == "resend" {
		sender, err := relay.NewResendSender(relay.ResendConfig{
			APIKey: key, From: opts.From, BaseURL: opts.ResendBaseURL,
		})
		if err != nil {
			return nil, "", err
		}
		return sender, "resend", nil
	}
	sender, err := relay.NewSMTPSender(relay.SMTPConfig{
		Host: opts.SMTPHost, Port: opts.SMTPPort, Username: opts.SMTPUser,
		Password: opts.SMTPPass, From: opts.From, TLSMode: opts.SMTPTLS,
	})
	if err != nil {
		return nil, "", err
	}
	return sender, "smtp", nil
}

// dataPresent reports whether a database or attachment files already exist,
// so a restore does not replace them silently.
func dataPresent(dbPath, blobDir string) bool {
	if _, err := os.Stat(dbPath); err == nil {
		return true
	}
	entries, err := os.ReadDir(blobDir)
	return err == nil && len(entries) > 0
}

func newToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		log.Fatalf("generate token: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func envDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Fatalf("%s must be an integer", key)
	}
	return n
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}
