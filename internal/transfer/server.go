// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/storage"
)

const (
	maxConnections   = 128
	maxHandshakes    = 16
	handshakeTimeout = 20 * time.Second
	maxSessions      = 4
	maxOpenHandles   = 64
	passwordPeriod   = time.Minute
	passwordAttempts = 20
)

type connectionState struct {
	username    string
	handshaking bool
}

type passwordWindow struct {
	expiry   time.Time
	attempts int
}

type Server struct {
	config      ssh.ServerConfig
	fingerprint string
	password    func(string, string) bool
	key         func(string, ssh.PublicKey) bool
	workspace   func(string) (*storage.Workspace, error)

	mu           sync.Mutex
	listener     net.Listener
	connections  map[net.Conn]connectionState
	handshakes   int
	closed       bool
	done         sync.WaitGroup
	windows      map[string]passwordWindow
	indexJobs    map[indexOwner]*indexJob
	indexRunning int
	lastSweep    time.Time
}

var configureExtensions = sync.OnceValue(func() error {
	return sftp.SetSFTPExtensions("posix-rename@openssh.com")
})

func New(dataDir string, password func(string, string) bool, key func(string, ssh.PublicKey) bool, workspace func(string) (*storage.Workspace, error)) (*Server, error) {
	signer, err := loadHostKey(dataDir)
	if err != nil {
		return nil, fmt.Errorf("load SFTP host key: %w", err)
	}
	if err := configureExtensions(); err != nil {
		return nil, fmt.Errorf("configure SFTP extensions: %w", err)
	}
	server := &Server{
		config:      ssh.ServerConfig{MaxAuthTries: 4, ServerVersion: "SSH-2.0-MyBackup"},
		fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		password:    password,
		key:         key,
		workspace:   workspace,
		connections: make(map[net.Conn]connectionState),
		windows:     make(map[string]passwordWindow),
		indexJobs:   make(map[indexOwner]*indexJob),
	}
	server.config.AddHostKey(signer)
	return server, nil
}

func loadHostKey(dataDir string) (ssh.Signer, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "ssh_host_ed25519_key")
	read := func() (ssh.Signer, error) {
		contents, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ssh.ParsePrivateKey(contents)
	}
	signer, err := read()
	if !errors.Is(err, os.ErrNotExist) {
		return signer, err
	}

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(privateKey, "MyBackup SFTP host")
	if err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(dataDir, ".host-key-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temp.Name())
	writeErr := pem.Encode(temp, block)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return nil, err
	}
	// Publish the complete key without replacing one created by another process.
	if err := os.Link(temp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return read()
}

func (s *Server) Fingerprint() string {
	return s.fingerprint
}

func (s *Server) Serve(listener net.Listener) error {
	s.mu.Lock()
	if s.closed || s.listener != nil {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.listener = listener
	s.mu.Unlock()

	for {
		connection, err := listener.Accept()
		if err != nil {
			return err
		}
		s.Accept(connection)
	}
}

// Accept takes ownership of a socket and tracks it until all its SFTP sessions finish.
func (s *Server) Accept(connection net.Conn) {
	s.mu.Lock()
	if s.closed || len(s.connections) >= maxConnections || s.handshakes >= maxHandshakes {
		s.mu.Unlock()
		connection.Close()
		return
	}
	s.connections[connection] = connectionState{handshaking: true}
	s.handshakes++
	s.done.Add(1)
	s.mu.Unlock()
	go s.handle(connection)
}

func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	for _, job := range s.indexJobs {
		if job.cancel != nil {
			job.cancel()
		}
	}
	listener := s.listener
	connections := make([]net.Conn, 0, len(s.connections))
	for connection := range s.connections {
		connections = append(connections, connection)
	}
	s.mu.Unlock()

	var err error
	if listener != nil {
		err = listener.Close()
	}
	for _, connection := range connections {
		connection.Close()
	}
	s.done.Wait()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func (s *Server) Disconnect(username string) {
	s.mu.Lock()
	for owner, job := range s.indexJobs {
		if owner.username == username && job.cancel != nil {
			job.cancel()
		}
	}
	connections := make([]net.Conn, 0)
	for connection, state := range s.connections {
		if state.username == username {
			connections = append(connections, connection)
		}
	}
	s.mu.Unlock()
	for _, connection := range connections {
		connection.Close()
	}
}

func (s *Server) passwordAttempt(ip string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.lastSweep) >= passwordPeriod {
		for address, window := range s.windows {
			if !now.Before(window.expiry) {
				delete(s.windows, address)
			}
		}
		s.lastSweep = now
	}
	window := s.windows[ip]
	if !now.Before(window.expiry) {
		window = passwordWindow{expiry: now.Add(passwordPeriod)}
	}
	if window.attempts >= passwordAttempts {
		return window.expiry, false
	}
	window.attempts++
	s.windows[ip] = window
	return window.expiry, true
}

func (s *Server) refundPasswordAttempt(ip string, expiry time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if window := s.windows[ip]; window.expiry == expiry {
		window.attempts--
		s.windows[ip] = window
	}
}

var errAuthentication = errors.New("authentication failed")

func (s *Server) handle(raw net.Conn) {
	defer s.done.Done()
	defer raw.Close()
	defer func() {
		s.mu.Lock()
		if s.connections[raw].handshaking {
			s.handshakes--
		}
		delete(s.connections, raw)
		s.mu.Unlock()
	}()

	if err := raw.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return
	}
	config := s.config
	var authenticated *storage.Workspace
	authorize := func(username string, check func() bool) (*ssh.Permissions, error) {
		s.mu.Lock()
		state := s.connections[raw]
		state.username = username
		s.connections[raw] = state
		s.mu.Unlock()

		workspace, err := s.workspace(username)
		if accepted := check(); !accepted || err != nil || workspace == nil {
			return nil, errAuthentication
		}
		if authenticated != nil && authenticated != workspace {
			return nil, errAuthentication
		}
		authenticated = workspace
		return nil, nil
	}
	if s.password != nil {
		config.PasswordCallback = func(metadata ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			ip, _, err := net.SplitHostPort(metadata.RemoteAddr().String())
			if err != nil {
				return nil, errAuthentication
			}
			expiry, allowed := s.passwordAttempt(ip)
			if !allowed {
				return nil, errAuthentication
			}
			permissions, err := authorize(metadata.User(), func() bool {
				return s.password(metadata.User(), string(password))
			})
			if err == nil {
				s.refundPasswordAttempt(ip, expiry)
			}
			return permissions, err
		}
	}
	if s.key != nil {
		config.PublicKeyCallback = func(metadata ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			return authorize(metadata.User(), func() bool {
				return s.key(metadata.User(), key)
			})
		}
	}
	connection, channels, requests, err := ssh.NewServerConn(raw, &config)
	if err != nil {
		return
	}
	defer connection.Close()
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return
	}
	s.mu.Lock()
	s.connections[raw] = connectionState{username: connection.User()}
	s.handshakes--
	s.mu.Unlock()

	workspace, err := s.workspace(connection.User())
	if err != nil || workspace == nil || workspace != authenticated {
		return
	}
	root, err := workspace.Root.OpenRoot("files")
	if err != nil {
		return
	}
	defer root.Close()
	files := &filesystem{root: root, workspace: workspace, handles: make(chan struct{}, maxOpenHandles)}
	ctx, cancel := context.WithCancel(context.Background())
	var sessions sync.WaitGroup
	sessions.Go(func() { s.serveChecksumRequests(ctx, requests, files, connection.User()) })
	defer func() {
		cancel()
		connection.Close()
		sessions.Wait()
	}()
	active := make(chan struct{}, maxSessions)
	for channel := range channels {
		if channel.ChannelType() != "session" {
			channel.Reject(ssh.UnknownChannelType, "SFTP sessions only")
			continue
		}
		select {
		case active <- struct{}{}:
		default:
			channel.Reject(ssh.ResourceShortage, "too many sessions")
			continue
		}
		stream, requests, err := channel.Accept()
		if err != nil {
			<-active
			continue
		}
		sessions.Go(func() {
			defer func() { <-active }()
			serveChannel(stream, requests, files)
		})
	}
}

func serveChannel(channel ssh.Channel, requests <-chan *ssh.Request, files *filesystem) {
	defer channel.Close()
	for request := range requests {
		var subsystem struct{ Name string }
		if request.Type != "subsystem" || ssh.Unmarshal(request.Payload, &subsystem) != nil || subsystem.Name != "sftp" {
			request.Reply(false, nil)
			continue
		}
		if err := request.Reply(true, nil); err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		server := sftp.NewRequestServer(channel, sftp.Handlers{
			FileGet: files, FilePut: files, FileCmd: files, FileList: files,
		})
		server.Serve()
		return
	}
}
