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

	"mybackup/internal/accounts"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
	"mybackup/internal/transfer"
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
	users, err := accounts.Open(dataDir, vaultDir, username, password)
	if err != nil {
		return err
	}
	defer users.Close()
	shareStore, err := shares.Open(dataDir)
	if err != nil {
		return err
	}

	sshServer, err := transfer.New(dataDir, func(username, password string) bool {
		_, ok := users.Authenticate(username, password)
		return ok
	}, users.AllowsKey, func(username string) (*storage.Workspace, error) {
		return users.Workspace(username, "")
	})
	if err != nil {
		return err
	}
	defer sshServer.Close()

	sshListener, err := net.Listen("tcp", settings.or("MYBACKUP_SFTP_ADDR", "127.0.0.1:2022"))
	if err != nil {
		return fmt.Errorf("listen for SFTP: %w", err)
	}
	defer sshListener.Close()
	webListener, err := net.Listen("tcp", settings.or("MYBACKUP_HTTP_ADDR", "127.0.0.1:8080"))
	if err != nil {
		return fmt.Errorf("listen for web access: %w", err)
	}
	defer webListener.Close()

	port := sshListener.Addr().(*net.TCPAddr).Port
	if publicPort := settings.or("MYBACKUP_SFTP_ADVERTISED_PORT", settings.get("MYBACKUP_SFTP_PORT")); publicPort != "" {
		port, err = strconv.Atoi(publicPort)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("the advertised SFTP port must be between 1 and 65535")
		}
	}
	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		return err
	}
	cert, key := settings.get("MYBACKUP_TLS_CERT"), settings.get("MYBACKUP_TLS_KEY")
	if (cert == "") != (key == "") {
		return errors.New("set both MYBACKUP_TLS_CERT and MYBACKUP_TLS_KEY for HTTPS")
	}
	app := &webApp{
		users:             users,
		shares:            shareStore,
		disconnect:        sshServer.Disconnect,
		secure:            cert != "" || settings.get("MYBACKUP_SECURE_COOKIES") == "1",
		trustProxyHeaders: settings.get("MYBACKUP_TRUST_PROXY_HEADERS") == "1",
		sftp:              sftpDetails{Host: settings.get("MYBACKUP_SFTP_HOST"), Port: port, Fingerprint: sshServer.Fingerprint()},
		sessions:          make(map[string]browserSession),
		loginLimits:       make(map[string]loginLimit),
	}
	httpServer := &http.Server{
		Handler:           app.handler(webRoot),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       time.Minute,
	}
	defer app.stopDuplicateMoves()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErrors := make(chan error, 2)
	go func() { serverErrors <- sshServer.Serve(sshListener) }()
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
	log.Printf("SFTP %s (%s)", sshListener.Addr(), sshServer.Fingerprint())
	log.Printf("Data %s", dataDir)
	log.Printf("Vaults %s", vaultDir)

	select {
	case err = <-serverErrors:
	case <-ctx.Done():
	}
	sshStopped := make(chan struct{})
	go func() {
		sshServer.Close()
		close(sshStopped)
	}()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if shutdownErr := httpServer.Shutdown(shutdown); shutdownErr != nil {
		httpServer.Close()
	}
	<-sshStopped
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
