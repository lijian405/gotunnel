package util

import (
	"io"
	"net"
	"testing"
)

func TestRelayEcho(t *testing.T) {
	a, b := net.Pipe()
	c, d := net.Pipe()
	done := make(chan struct{})
	go func() {
		Relay(a, c)
		close(done)
	}()
	go func() {
		_, _ = b.Write([]byte("hello"))
	}()
	buf := make([]byte, 16)
	n, err := io.ReadFull(d, buf[:5])
	if err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("read %q err=%v", buf[:n], err)
	}
	_ = b.Close()
	_ = d.Close()
	<-done
}
