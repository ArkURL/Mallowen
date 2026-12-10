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
	cert := flag.String("cert", "", "TLS certificate file")
	key := flag.String("key", "", "TLS key file")
	addDevice := flag.Bool("add-device", false, "create one more device token and exit")
	flag.Parse()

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

	server, err := relay.New(store, *blobDir, *maxBlob, log.New(os.Stdout, "", log.LstdFlags))
	if err != nil {
		log.Fatalf("start relay: %v", err)
	}

	fmt.Printf("Mallowen sync relay\n  workspace: %s\n  database:  %s\n  blobs:     %s\n  listening: %s\n",
		store.WorkspaceID(), *dbPath, *blobDir, *addr)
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
