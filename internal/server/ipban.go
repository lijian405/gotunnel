package server

import (
	"net"
	"sync"
	"time"
)

type ipBanTable struct {
	mu      sync.Mutex
	fail    map[string]int
	banned  map[string]time.Time
	maxFail int
	banDur  time.Duration
}

func newIPBanTable(maxFail int, banDur time.Duration) *ipBanTable {
	if maxFail <= 0 {
		maxFail = 3
	}
	if banDur <= 0 {
		banDur = time.Hour
	}
	return &ipBanTable{
		fail:    make(map[string]int),
		banned:  make(map[string]time.Time),
		maxFail: maxFail,
		banDur:  banDur,
	}
}

func (t *ipBanTable) host(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

func (t *ipBanTable) IsBanned(remoteAddr string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	ip := t.host(remoteAddr)
	until, ok := t.banned[ip]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(t.banned, ip)
		delete(t.fail, ip)
		return false
	}
	return true
}

func (t *ipBanTable) RecordAuthFailure(remoteAddr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ip := t.host(remoteAddr)
	t.fail[ip]++
	if t.fail[ip] >= t.maxFail {
		t.banned[ip] = time.Now().Add(t.banDur)
	}
}

func (t *ipBanTable) RecordAuthSuccess(remoteAddr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ip := t.host(remoteAddr)
	delete(t.fail, ip)
}
