package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/gotunnel/gotunnel/internal/config"
	"golang.org/x/crypto/bcrypt"
)

// Server is the tunnel control + data plane.
type Server struct {
	cfg    *config.ServerConfig
	log    *slog.Logger
	mu     sync.RWMutex
	clients map[string]*ClientSession
	portOwners map[int]string // remotePort -> clientID

	pending sync.Map
	ipBan   *ipBanTable
	stats   *Stats
	bus     *EventBus
	acl     *ACLStore

	settingsMu  sync.RWMutex
	runtimeToken string

	controlLn net.Listener
	dataLn    net.Listener

	ctx    context.Context
	cancel context.CancelFunc

	web           *WebServer
	passwordHash  []byte // bcrypt hash of web password at startup
	version       string
}

func New(cfg *config.ServerConfig, log *slog.Logger, version string) (*Server, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil config")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.Web.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:         cfg,
		log:         log,
		clients:     make(map[string]*ClientSession),
		portOwners:  make(map[int]string),
		ipBan:       newIPBanTable(cfg.Server.AuthFailBanCount, time.Duration(cfg.Server.AuthBanDurationSeconds)*time.Second),
		stats:       NewStats(),
		bus:         NewEventBus(500),
		acl:         NewACLStore(),
		runtimeToken: cfg.Server.Token,
		ctx:         ctx,
		cancel:      cancel,
		passwordHash: hash,
		version:     version,
	}
	if cfg.Web.Enabled {
		w, err := NewWebServer(s)
		if err != nil {
			cancel()
			return nil, err
		}
		s.web = w
	}
	return s, nil
}

func (s *Server) AddrControl() string {
	if s.controlLn == nil {
		return ""
	}
	return s.controlLn.Addr().String()
}

func (s *Server) AddrData() string {
	if s.dataLn == nil {
		return ""
	}
	return s.dataLn.Addr().String()
}

func (s *Server) Run() error {
	controlAddr := net.JoinHostPort(s.cfg.Server.BindAddr, fmt.Sprintf("%d", s.cfg.Server.ControlPort))
	dataAddr := net.JoinHostPort(s.cfg.Server.BindAddr, fmt.Sprintf("%d", s.cfg.Server.DataPort))

	var err error
	if s.cfg.TLS.Enabled {
		tlsCfg, err := loadServerTLS(s.cfg.TLS.CertFile, s.cfg.TLS.KeyFile)
		if err != nil {
			return fmt.Errorf("tls: %w", err)
		}
		s.controlLn, err = tlsListen("tcp", controlAddr, tlsCfg)
		if err != nil {
			return fmt.Errorf("control listen: %w", err)
		}
		s.dataLn, err = tlsListen("tcp", dataAddr, tlsCfg)
		if err != nil {
			return fmt.Errorf("data listen: %w", err)
		}
	} else {
		s.controlLn, err = net.Listen("tcp", controlAddr)
		if err != nil {
			return fmt.Errorf("control listen: %w", err)
		}
		s.dataLn, err = net.Listen("tcp", dataAddr)
		if err != nil {
			return fmt.Errorf("data listen: %w", err)
		}
	}

	s.log.Info("server listening", "control", s.AddrControl(), "data", s.AddrData())

	go s.acceptLoop(s.controlLn, func(c net.Conn) { s.handleNewControlConn(c) })
	go s.acceptLoop(s.dataLn, func(c net.Conn) { s.handleDataConn(c) })

	go func() {
		t := time.NewTicker(1 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.stats.TickTrafficSample()
			}
		}
	}()

	if s.web != nil {
		go func() {
			if err := s.web.Run(); err != nil {
				s.log.Error("web server", "err", err)
			}
		}()
	}

	<-s.ctx.Done()
	return nil
}

func (s *Server) Shutdown() {
	s.cancel()
	if s.controlLn != nil {
		_ = s.controlLn.Close()
	}
	if s.dataLn != nil {
		_ = s.dataLn.Close()
	}
	s.mu.Lock()
	for _, c := range s.clients {
		c.closeAll()
	}
	s.mu.Unlock()
	if s.web != nil {
		_ = s.web.Shutdown(context.Background())
	}
}

func (s *Server) acceptLoop(ln net.Listener, handler func(net.Conn)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				s.log.Debug("accept error", "err", err)
				time.Sleep(100 * time.Millisecond)
				continue
			}
		}
		go handler(c)
	}
}

func (s *Server) CompareWebPassword(plain string) bool {
	return bcrypt.CompareHashAndPassword(s.passwordHash, []byte(plain)) == nil
}

func (s *Server) SetWebPasswordHash(hash []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passwordHash = append([]byte(nil), hash...)
}

func (s *Server) getToken() string {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.runtimeToken
}

// SetRuntimeToken updates the tunnel auth token (disconnects clients still using old token on reconnect).
func (s *Server) SetRuntimeToken(tok string) {
	s.settingsMu.Lock()
	s.runtimeToken = tok
	s.cfg.Server.Token = tok
	s.settingsMu.Unlock()
}

// SnapshotClients returns connected clients for API/UI.
func (s *Server) SnapshotClients() []*ClientSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ClientSnapshot, 0, len(s.clients))
	for _, c := range s.clients {
		out = append(out, c.snapshot())
	}
	return out
}

func (s *Server) GetSession(clientID string) (*ClientSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.clients[clientID]
	return sess, ok
}

// DisconnectClient closes the control connection for a client.
func (s *Server) DisconnectClient(clientID string) bool {
	sess, ok := s.GetSession(clientID)
	if !ok {
		return false
	}
	sess.closeAll()
	return true
}

