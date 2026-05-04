package util

import (
	"io"
	"net"
	"sync"
)

type closeWriter interface {
	CloseWrite() error
}

// Relay copies data between c1 and c2 until one side closes.
func Relay(c1, c2 net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)

	copyHalf := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(closeWriter); ok {
			_ = cw.CloseWrite()
		}
	}

	go copyHalf(c1, c2)
	go copyHalf(c2, c1)
	wg.Wait()
	_ = c1.Close()
	_ = c2.Close()
}
