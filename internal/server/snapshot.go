package server

import (
	"time"
)

type TunnelSnapshot struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	RemotePort  int    `json:"remote_port"`
	LocalHost   string `json:"local_host"`
	LocalPort   int    `json:"local_port"`
	Enabled     bool   `json:"enabled"`
}

type ClientSnapshot struct {
	ClientID    string           `json:"client_id"`
	RemoteAddr  string           `json:"remote_addr"`
	ConnectedAt time.Time        `json:"connected_at"`
	LastPingNS  int64            `json:"last_ping_ns"`
	Tunnels     []TunnelSnapshot `json:"tunnels"`
}

func (s *ClientSession) snapshot() *ClientSnapshot {
	cs := &ClientSnapshot{
		ClientID:    s.ID,
		RemoteAddr:  s.RemoteAddr,
		ConnectedAt: s.connectedAt,
		LastPingNS:  s.lastPing.Load(),
	}
	for _, t := range s.Tunnels {
		cs.Tunnels = append(cs.Tunnels, TunnelSnapshot{
			ID:         s.ID + "/" + t.Name,
			Name:       t.Name,
			RemotePort: t.RemotePort,
			LocalHost:  t.LocalHost,
			LocalPort:  t.LocalPort,
			Enabled:    !t.disabled.Load(),
		})
	}
	return cs
}

func (s *Server) SetTunnelEnabled(clientID, tunnelName string, enabled bool) bool {
	sess, ok := s.GetSession(clientID)
	if !ok {
		return false
	}
	for _, t := range sess.Tunnels {
		if t.Name == tunnelName {
			t.disabled.Store(!enabled)
			return true
		}
	}
	return false
}
