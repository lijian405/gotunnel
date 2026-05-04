package client

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/gotunnel/gotunnel/internal/protocol"
)

func (c *Client) connectControl(ctx context.Context) (net.Conn, error) {
	addr := net.JoinHostPort(c.cfg.Client.ServerAddr, fmt.Sprintf("%d", c.cfg.Client.ControlPort))
	var tlsCfg *tls.Config
	if c.cfg.TLS.Enabled {
		tlsCfg = &tls.Config{
			InsecureSkipVerify: c.cfg.TLS.InsecureSkipVerify,
			MinVersion:         tls.VersionTLS12,
		}
	}
	d := net.Dialer{Timeout: 15 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		conn := tls.Client(raw, tlsCfg)
		if err := conn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		return conn, nil
	}
	return raw, nil
}

func (c *Client) sendRegister(ctrl net.Conn) error {
	tunnels := make([]protocol.TunnelSpec, 0, len(c.cfg.Tunnel))
	for _, t := range c.cfg.Tunnel {
		tunnels = append(tunnels, protocol.TunnelSpec{
			Name:       t.Name,
			RemotePort: t.RemotePort,
			LocalPort:  t.LocalPort,
			LocalHost:  t.LocalHost,
		})
	}
	payload, err := protocol.MarshalPayload(protocol.RegisterPayload{
		Token:    c.cfg.Client.Token,
		ClientID: c.cfg.Client.ClientID,
		Tunnels:  tunnels,
	})
	if err != nil {
		return err
	}
	return protocol.WriteFrame(ctrl, protocol.MsgRegister, payload)
}

func (c *Client) readRegisterAck(ctrl net.Conn, log *slog.Logger) error {
	mt, payload, err := protocol.ReadFrame(ctrl)
	if err != nil {
		return err
	}
	if mt == protocol.MsgError {
		ep, _ := protocol.UnmarshalError(payload)
		if ep != nil {
			return fmt.Errorf("server error: %s", ep.Message)
		}
		return fmt.Errorf("server error frame")
	}
	if mt != protocol.MsgRegisterAck {
		return fmt.Errorf("unexpected msg %02x", mt)
	}
	ack, err := protocol.UnmarshalRegisterAck(payload)
	if err != nil || ack == nil {
		return fmt.Errorf("bad register ack")
	}
	if !ack.Success {
		return fmt.Errorf("register rejected: %s", ack.Message)
	}
	log.Info("registered with server", "message", ack.Message)
	return nil
}
