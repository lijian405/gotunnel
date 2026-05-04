package client

import (
	"crypto/tls"
	"net"
)

func dialTCP(addr string, tc *tls.Config) (net.Conn, error) {
	if tc != nil {
		return tls.Dial("tcp", addr, tc)
	}
	return net.Dial("tcp", addr)
}
