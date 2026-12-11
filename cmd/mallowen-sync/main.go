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

	logger := log.New(os.Stdout, "", log.LstdFlags)
	server, err := relay.New(store, *blobDir, *maxBlob, logger)
	if err != nil {
		log.Fatalf("start relay: %v", err)
	}
	server.SetBlobQuota(*blobQuota)

	fmt.Printf("Mallowen sync relay\n  workspace: %s\n  database:  %s\n  blobs:     %s\n  listening: %s\n",
		store.WorkspaceID(), *dbPath, *blobDir, *addr)
	if *backupDir != "" {
		fmt.Printf("  backups:   %s every %s, keeping %d\n", *backupDir, *backupEvery, *backupKeep)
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
		go relay.BackupLoop(stopCtx, store, *blobDir, *backupDir, *backupEvery, *backupKeep, logger)
	}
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

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}
