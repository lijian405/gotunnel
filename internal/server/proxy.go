package server

import (
	"net"
	"time"

	"github.com/gotunnel/gotunnel/internal/protocol"
	"github.com/gotunnel/gotunnel/pkg/util"
)

type pendingConn struct {
	external net.Conn
}

func (s *Server) storePending(connID string, external net.Conn) {
	s.pending.Store(connID, &pendingConn{external: external})
}

func (s *Server) dropPending(connID string) net.Conn {
	v, ok := s.pending.LoadAndDelete(connID)
	if !ok {
		return nil
	}
	pc := v.(*pendingConn)
	return pc.external
}

func (s *Server) handleDataConn(conn net.Conn) {
	log := s.log.With("remote", conn.RemoteAddr().String())
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	mt, payload, err := protocol.ReadFrame(conn)
	if err != nil {
		log.Debug("data handshake read fail", "err", err)
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	if mt != protocol.MsgNewConnReady {
		_ = conn.Close()
		return
	}
	ready, err := protocol.UnmarshalNewConnReady(payload)
	if err != nil || ready == nil || ready.ConnID == "" {
		_ = conn.Close()
		return
	}
	v, ok := s.pending.LoadAndDelete(ready.ConnID)
	if !ok {
		log.Warn("no pending for conn_id", "conn_id", ready.ConnID)
		_ = conn.Close()
		return
	}
	pc := v.(*pendingConn)
	ext := pc.external

	s.bus.LogBroadcast(LogEntry{
		Time:    time.Now(),
		Level:   "info",
		Message: "data channel paired",
	})

	go util.Relay(ext, conn)
}
