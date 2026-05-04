package server

import (
	"crypto/tls"
	"net"
)

func loadServerTLS(certFile, keyFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   tls.NoClientCert,
	}, nil
}

func tlsListen(network, addr string, cfg *tls.Config) (net.Listener, error) {
	ln, err := tls.Listen(network, addr, cfg)
	return ln, err
}
