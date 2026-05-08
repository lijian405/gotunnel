package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotunnel/gotunnel/internal/protocol"
	"github.com/gotunnel/gotunnel/pkg/util"
)

type registeredTunnel struct {
	Name       string
	RemotePort int
	LocalPort  int
	LocalHost  string
	Listener   net.Listener
	disabled   atomic.Bool
}

// ClientSession holds one registered client's state.
type ClientSession struct {
	srv        *Server
	ID         string
	RemoteAddr string
	Ctrl       net.Conn
	ctrlMu     sync.Mutex
	Tunnels    []*registeredTunnel
	cancel       context.CancelFunc
	done         chan struct{}
	closeOnce    sync.Once
	lastPing     atomic.Int64
	connectedAt  time.Time
	log          *slog.Logger
}

func (s *ClientSession) closeAll() {
	s.closeOnce.Do(func() {
		s.cancel()
		for _, t := range s.Tunnels {
			if t.Listener != nil {
				_ = t.Listener.Close()
			}
		}
		_ = s.Ctrl.Close()
		close(s.done)
		s.srv.unregisterSession(s)
	})
}

func (s *ClientSession) writeFrame(msgType byte, payload []byte) error {
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()
	return protocol.WriteFrame(s.Ctrl, msgType, payload)
}

func (s *ClientSession) sendError(code int, msg string) {
	b, _ := protocol.MarshalPayload(protocol.ErrorPayload{Code: code, Message: msg})
	_ = s.writeFrame(protocol.MsgError, b)
}

func (s *ClientSession) heartbeatWatcher(ctx context.Context) {
	timeout := time.Duration(s.srv.cfg.Server.ClientHeartbeatTimeoutSec) * time.Second
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-ticker.C:
			last := time.Unix(0, s.lastPing.Load())
			if last.IsZero() {
				continue
			}
			if time.Since(last) > timeout {
				s.log.Warn("client heartbeat timeout")
				s.closeAll()
				return
			}
		}
	}
}

// readControlLoop reads Ping and keeps session alive.
func (s *ClientSession) readControlLoop(ctx context.Context) {
	defer s.closeAll()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		_ = s.Ctrl.SetReadDeadline(time.Now().Add(120 * time.Second))
		mt, _, err := protocol.ReadFrame(s.Ctrl)
		if err != nil {
			s.log.Debug("control read end", "err", err)
			return
		}
		_ = s.Ctrl.SetReadDeadline(time.Time{})
		switch mt {
		case protocol.MsgPing:
			s.lastPing.Store(time.Now().UnixNano())
			if err := s.writeFrame(protocol.MsgPong, nil); err != nil {
				return
			}
		default:
			s.log.Warn("unexpected control msg", "type", mt)
		}
	}
}

func (s *ClientSession) startTunnelAcceptLoop(ctx context.Context, t *registeredTunnel) {
	log := s.log.With("tunnel", t.Name, "remote_port", t.RemotePort)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		c, err := t.Listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// Transient errors (EMFILE, EINTR, temporary net errors) must not kill
			// this tunnel forever; scanners on the data port can amplify load and
			// make Accept fail briefly.
			log.Debug("tunnel accept error", "err", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.handleIncomingTunnelConn(ctx, t, c)
	}
}

func (s *ClientSession) handleIncomingTunnelConn(ctx context.Context, t *registeredTunnel, external net.Conn) {
	if t.disabled.Load() {
		_ = external.Close()
		return
	}
	tunnelKey := s.ID + "/" + t.Name
	if !s.srv.acl.Allowed(tunnelKey, external.RemoteAddr().String()) {
		_ = external.Close()
		return
	}
	connID := util.NewConnID()
	s.srv.stats.ConnAttempts.Add(1)

	s.srv.storePending(connID, external)

	payload, err := protocol.MarshalPayload(protocol.NewConnPayload{
		ConnID:     connID,
		TunnelName: t.Name,
	})
	if err != nil {
		s.srv.dropPending(connID)
		_ = external.Close()
		return
	}
	if err := s.writeFrame(protocol.MsgNewConn, payload); err != nil {
		s.srv.dropPending(connID)
		_ = external.Close()
		return
	}

	s.srv.bus.LogBroadcast(LogEntry{
		Time:       time.Now(),
		Level:      "info",
		ClientID:   s.ID,
		Tunnel:     t.Name,
		Message:    fmt.Sprintf("new external conn %s", connID),
		RemoteAddr: external.RemoteAddr().String(),
	})

	go func() {
		select {
		case <-ctx.Done():
			s.srv.dropPending(connID)
			_ = external.Close()
		case <-time.After(90 * time.Second):
			if pc := s.srv.dropPending(connID); pc != nil {
				_ = pc.Close()
				s.srv.stats.ConnFailures.Add(1)
			}
		}
	}()
}

func (s *Server) registerSession(sess *ClientSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.clients[sess.ID]; ok {
		old.closeAll()
	}
	s.clients[sess.ID] = sess
	s.bus.EmitClientsUpdate()
}

func (s *Server) unregisterSession(sess *ClientSession) {
	s.mu.Lock()
	for port, owner := range s.portOwners {
		if owner == sess.ID {
			delete(s.portOwners, port)
		}
	}
	if cur, ok := s.clients[sess.ID]; ok && cur == sess {
		delete(s.clients, sess.ID)
	}
	s.mu.Unlock()

	s.bus.EmitClientsUpdate()
	s.bus.LogBroadcast(LogEntry{
		Time:     time.Now(),
		Level:    "info",
		ClientID: sess.ID,
		Message:  "client disconnected",
	})
}

func (s *Server) handleNewControlConn(conn net.Conn) {
	remote := conn.RemoteAddr().String()
	log := s.log.With("remote", remote)

	if s.ipBan.IsBanned(remote) {
		log.Warn("rejected banned ip")
		_ = conn.Close()
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	mt, payload, err := protocol.ReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	if mt != protocol.MsgRegister {
		_ = conn.Close()
		return
	}
	reg, err := protocol.UnmarshalRegister(payload)
	if err != nil || reg == nil {
		_ = conn.Close()
		return
	}
	if reg.Token != s.getToken() {
		s.ipBan.RecordAuthFailure(remote)
		b, _ := protocol.MarshalPayload(protocol.RegisterAckPayload{Success: false, Message: "invalid token"})
		_ = protocol.WriteFrame(conn, protocol.MsgRegisterAck, b)
		_ = conn.Close()
		return
	}
	s.ipBan.RecordAuthSuccess(remote)

	if reg.ClientID == "" {
		reg.ClientID = "anonymous"
	}

	s.mu.Lock()
	if old, exists := s.clients[reg.ClientID]; exists {
		s.mu.Unlock()
		old.closeAll()
	} else {
		s.mu.Unlock()
	}

	s.mu.Lock()
	for _, tun := range reg.Tunnels {
		if owner, taken := s.portOwners[tun.RemotePort]; taken && owner != reg.ClientID {
			s.mu.Unlock()
			b, _ := protocol.MarshalPayload(protocol.RegisterAckPayload{
				Success: false,
				Message: fmt.Sprintf("remote port %d already in use by %s", tun.RemotePort, owner),
			})
			_ = protocol.WriteFrame(conn, protocol.MsgRegisterAck, b)
			_ = conn.Close()
			return
		}
	}
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(s.ctx)
	sess := &ClientSession{
		srv:         s,
		ID:          reg.ClientID,
		RemoteAddr:  remote,
		Ctrl:        conn,
		cancel:      cancel,
		done:        make(chan struct{}),
		log:         s.log.With("client_id", reg.ClientID),
		connectedAt: time.Now(),
	}

	var tunnels []*registeredTunnel
	for _, tun := range reg.Tunnels {
		addr := net.JoinHostPort(s.cfg.Server.BindAddr, strconv.Itoa(tun.RemotePort))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			cancel()
			for _, x := range tunnels {
				_ = x.Listener.Close()
			}
			b, _ := protocol.MarshalPayload(protocol.RegisterAckPayload{
				Success: false,
				Message: fmt.Sprintf("listen %s: %v", addr, err),
			})
			_ = protocol.WriteFrame(conn, protocol.MsgRegisterAck, b)
			_ = conn.Close()
			return
		}
		if tc, ok := ln.(*net.TCPListener); ok {
			_ = tc.SetDeadline(time.Time{})
		}
		rt := &registeredTunnel{
			Name: tun.Name, RemotePort: tun.RemotePort,
			LocalPort: tun.LocalPort, LocalHost: tun.LocalHost,
			Listener: ln,
		}
		tunnels = append(tunnels, rt)
	}

	s.mu.Lock()
	for _, tun := range reg.Tunnels {
		s.portOwners[tun.RemotePort] = reg.ClientID
	}
	s.mu.Unlock()

	sess.Tunnels = tunnels
	sess.lastPing.Store(time.Now().UnixNano())

	ack, _ := protocol.MarshalPayload(protocol.RegisterAckPayload{Success: true, Message: "ok"})
	if err := sess.writeFrame(protocol.MsgRegisterAck, ack); err != nil {
		cancel()
		for _, x := range tunnels {
			_ = x.Listener.Close()
		}
		s.mu.Lock()
		for _, tun := range reg.Tunnels {
			delete(s.portOwners, tun.RemotePort)
		}
		s.mu.Unlock()
		_ = conn.Close()
		return
	}

	s.registerSession(sess)

	for _, t := range tunnels {
		t := t
		go sess.startTunnelAcceptLoop(ctx, t)
	}

	go sess.readControlLoop(ctx)
	go sess.heartbeatWatcher(ctx)

	s.bus.LogBroadcast(LogEntry{
		Time:     time.Now(),
		Level:    "info",
		ClientID: sess.ID,
		Message:  "client registered",
	})
}
