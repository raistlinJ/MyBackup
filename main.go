// Copyright © 2026 Jaime C. Acosta

package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

//go:embed web
var webFiles embed.FS

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	settings, err := readEnvFile(".env")
	if err != nil {
		return err
	}
	dataDir, err := filepath.Abs(settings.or("MYBACKUP_DATA", "./data"))
	if err != nil {
		return err
	}
	vaultDir, err := filepath.Abs(settings.or("MYBACKUP_VAULTS_DIR", filepath.Join(dataDir, "vaults")))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dataDir, ".server.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock data directory %s: %w", dataDir, err)
	}
	username := settings.or("MYBACKUP_ADMIN_USER", "admin")
	password := settings.get("MYBACKUP_ADMIN_PASSWORD")
	delete(settings, "MYBACKUP_ADMIN_PASSWORD")
	if err := os.Unsetenv("MYBACKUP_ADMIN_PASSWORD"); err != nil {
		return err
	}
	if passwordFile := settings.get("MYBACKUP_ADMIN_PASSWORD_FILE"); passwordFile != "" && password == "" {
		password, err = readInitialPassword(dataDir, passwordFile)
		if err != nil {
			return err
		}
	}
	webListener, err := net.Listen("tcp", settings.or("MYBACKUP_HTTP_ADDR", "127.0.0.1:8080"))
	if err != nil {
		return fmt.Errorf("listen for web access: %w", err)
	}
	defer webListener.Close()

	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		return err
	}
	cert, key := settings.get("MYBACKUP_TLS_CERT"), settings.get("MYBACKUP_TLS_KEY")
	if (cert == "") != (key == "") {
		return errors.New("set both MYBACKUP_TLS_CERT and MYBACKUP_TLS_KEY for HTTPS")
	}
	memberListener, err := net.Listen("tcp", settings.or("MYBACKUP_SFTP_ADDR", "127.0.0.1:2022"))
	if err != nil {
		return fmt.Errorf("listen for member SFTP: %w", err)
	}
	defer memberListener.Close()
	port := memberListener.Addr().(*net.TCPAddr).Port
	if public := settings.or("MYBACKUP_SFTP_ADVERTISED_PORT", settings.get("MYBACKUP_SFTP_PORT")); public != "" {
		port, err = strconv.Atoi(public)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("the advertised SFTP port must be between 1 and 65535")
		}
	}
	runtime := &vaultRuntime{memberEndpoint: sftpDetails{Host: settings.get("MYBACKUP_SFTP_HOST"), Port: port}, data: dataDir, vaultDir: vaultDir, assets: webRoot, mountedConfig: settings.get("MYBACKUP_EXTERNAL_SFTP_CONFIG"),
		secure: cert != "" || settings.get("MYBACKUP_SECURE_COOKIES") == "1", proxy: settings.get("MYBACKUP_TRUST_PROXY_HEADERS") == "1"}
	if err = runtime.start(settings.get("MYBACKUP_SFTP_STORAGE_CONFIG"), username, password); err != nil {
		return err
	}
	defer func() { runtime.mu.Lock(); defer runtime.mu.Unlock(); runtime.close() }()
	httpServer := &http.Server{
		Handler:           runtime,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErrors := make(chan error, 2)
	memberFingerprint := runtime.app.sftp.Fingerprint
	go func() { serverErrors <- runtime.serveMembers(memberListener) }()
	go func() {
		if cert != "" {
			serverErrors <- httpServer.ServeTLS(webListener, cert, key)
			return
		}
		serverErrors <- httpServer.Serve(webListener)
	}()
	scheme := "http"
	if cert != "" {
		scheme = "https"
	}
	log.Printf("Web %s://%s", scheme, webListener.Addr())
	log.Printf("Member SFTP %s (%s)", memberListener.Addr(), memberFingerprint)
	log.Printf("Data %s", dataDir)
	log.Printf("Vaults %s", vaultDir)

	select {
	case err = <-serverErrors:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if shutdownErr := httpServer.Shutdown(shutdown); shutdownErr != nil {
		httpServer.Close()
	}
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func readInitialPassword(dataDir, passwordFile string) (string, error) {
	if _, err := os.Stat(filepath.Join(dataDir, "accounts.json")); err == nil {
		return "", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	data, err := os.ReadFile(passwordFile)
	if err != nil {
		return "", fmt.Errorf("read initial password: %w", err)
	}
	return string(bytesTrimLineEnding(data)), nil
}

func bytesTrimLineEnding(data []byte) []byte {
	if len(data) > 0 && data[len(data)-1] == '\n' {
		data = data[:len(data)-1]
		if len(data) > 0 && data[len(data)-1] == '\r' {
			data = data[:len(data)-1]
		}
	}
	return data
}
