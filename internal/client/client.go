package client

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/gotunnel/gotunnel/internal/config"
	"github.com/gotunnel/gotunnel/internal/protocol"
	"github.com/gotunnel/gotunnel/pkg/util"
)

type Client struct {
	cfg      *config.ClientConfig
	log      *slog.Logger
	lastPong atomic.Int64 // unix nano; updated on Pong
}

func New(cfg *config.ClientConfig, log *slog.Logger) *Client {
	return &Client{cfg: cfg, log: log}
}

func (c *Client) Run(ctx context.Context) error {
	interval := c.cfg.Client.ReconnectIntervalSec
	maxInt := c.cfg.Client.MaxReconnectIntervalSec
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		err := c.runOnce(ctx)
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		c.log.Warn("connection lost", "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(interval) * time.Second):
		}
		if interval < maxInt {
			interval *= 2
			if interval > maxInt {
				interval = maxInt
			}
		}
	}
}

func (c *Client) runOnce(ctx context.Context) error {
	ctrl, err := c.connectControl(ctx)
	if err != nil {
		return err
	}
	defer ctrl.Close()

	if err := c.sendRegister(ctrl); err != nil {
		return err
	}
	if err := c.readRegisterAck(ctrl, c.log); err != nil {
		return err
	}
	c.lastPong.Store(time.Now().UnixNano())

	pingCtx, cancelPing := context.WithCancel(ctx)
	defer cancelPing()
	go c.pingLoop(pingCtx, ctrl)

	readErr := make(chan error, 1)
	go func() {
		readErr <- c.readLoop(ctrl)
	}()

	select {
	case <-ctx.Done():
		cancelPing()
		return ctx.Err()
	case err := <-readErr:
		cancelPing()
		return err
	}
}

func (c *Client) pingLoop(ctx context.Context, ctrl net.Conn) {
	t := time.NewTicker(time.Duration(c.cfg.Client.HeartbeatIntervalSec) * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if time.Since(time.Unix(0, c.lastPong.Load())) > time.Duration(c.cfg.Client.HeartbeatTimeoutSec)*time.Second {
				c.log.Warn("heartbeat timeout waiting for pong")
				_ = ctrl.Close()
				return
			}
			if err := c.writeCtrl(ctrl, protocol.MsgPing, nil); err != nil {
				return
			}
		}
	}
}

func (c *Client) writeCtrl(ctrl net.Conn, mt byte, payload []byte) error {
	return protocol.WriteFrame(ctrl, mt, payload)
}

func (c *Client) readLoop(ctrl net.Conn) error {
	for {
		mt, payload, err := protocol.ReadFrame(ctrl)
		if err != nil {
			return err
		}
		switch mt {
		case protocol.MsgPong:
			c.lastPong.Store(time.Now().UnixNano())
			continue
		case protocol.MsgNewConn:
			nc, err := protocol.UnmarshalNewConn(payload)
			if err != nil || nc == nil {
				continue
			}
			go c.handleNewConn(nc)
		case protocol.MsgError:
			ep, _ := protocol.UnmarshalError(payload)
			if ep != nil {
				c.log.Error("server error", "code", ep.Code, "msg", ep.Message)
			}
		default:
			c.log.Debug("ignore control msg", "type", fmt.Sprintf("%02x", mt))
		}
	}
}

func (c *Client) handleNewConn(nc *protocol.NewConnPayload) {
	dataConn, err := c.dialDataConn()
	if err != nil {
		c.log.Error("data dial", "err", err)
		return
	}
	payload, err := protocol.MarshalPayload(protocol.NewConnReadyPayload{ConnID: nc.ConnID})
	if err != nil {
		_ = dataConn.Close()
		return
	}
	if err := protocol.WriteFrame(dataConn, protocol.MsgNewConnReady, payload); err != nil {
		_ = dataConn.Close()
		return
	}

	localAddr := net.JoinHostPort(
		c.resolveLocalHost(nc.TunnelName),
		fmt.Sprintf("%d", c.resolveLocalPort(nc.TunnelName)),
	)
	local, err := net.Dial("tcp", localAddr)
	if err != nil {
		c.log.Error("local dial", "addr", localAddr, "err", err)
		_ = dataConn.Close()
		return
	}
	go util.Relay(dataConn, local)
}

func (c *Client) resolveLocalHost(tunnelName string) string {
	for _, t := range c.cfg.Tunnel {
		if t.Name == tunnelName {
			return t.LocalHost
		}
	}
	return "127.0.0.1"
}

func (c *Client) resolveLocalPort(tunnelName string) int {
	for _, t := range c.cfg.Tunnel {
		if t.Name == tunnelName {
			return t.LocalPort
		}
	}
	return 0
}
