package client

import (
	"crypto/tls"
	"fmt"
	"net"
)

func (c *Client) dialDataConn() (net.Conn, error) {
	addr := net.JoinHostPort(c.cfg.Client.ServerAddr, fmt.Sprintf("%d", c.cfg.Client.DataPort))
	return dialTCP(addr, c.tlsCfg())
}

func (c *Client) tlsCfg() *tls.Config {
	if !c.cfg.TLS.Enabled {
		return nil
	}
	return &tls.Config{
		InsecureSkipVerify: c.cfg.TLS.InsecureSkipVerify,
		MinVersion:         tls.VersionTLS12,
	}
}
