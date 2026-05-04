package server

import (
	"net"
	"sync"
	"sync/atomic"
)

// ACLRule is an IP allow/deny entry for tunnels or global.
type ACLRule struct {
	ID       int64  `json:"id"`
	Global   bool   `json:"global"`
	TunnelID string `json:"tunnel_id,omitempty"` // clientID/name
	CIDR     string `json:"cidr"`
	Allow    bool   `json:"allow"` // true = whitelist entry, false = blacklist
}

type ACLStore struct {
	mu     sync.RWMutex
	nextID atomic.Int64
	rules  []ACLRule
}

func NewACLStore() *ACLStore {
	return &ACLStore{}
}

func (a *ACLStore) List() []ACLRule {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]ACLRule, len(a.rules))
	copy(out, a.rules)
	return out
}

func (a *ACLStore) Add(rule ACLRule) ACLRule {
	a.mu.Lock()
	defer a.mu.Unlock()
	rule.ID = a.nextID.Add(1)
	a.rules = append(a.rules, rule)
	return rule
}

func (a *ACLStore) Delete(id int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, r := range a.rules {
		if r.ID == id {
			a.rules = append(a.rules[:i], a.rules[i+1:]...)
			return true
		}
	}
	return false
}

func applicableRule(r ACLRule, tunnelKey string) bool {
	if r.Global {
		return true
	}
	return r.TunnelID == "" || r.TunnelID == tunnelKey
}

func cidrContainsRule(r ACLRule, ip net.IP) bool {
	_, n, err := net.ParseCIDR(r.CIDR)
	if err != nil {
		p := net.ParseIP(r.CIDR)
		if p == nil {
			return false
		}
		if v4 := p.To4(); v4 != nil {
			p = v4
		}
		n = &net.IPNet{IP: p, Mask: net.CIDRMask(len(p)*8, len(p)*8)}
	}
	return n.Contains(ip)
}

// Allowed reports whether remoteAddr is allowed for the given tunnel key (clientID/name).
// Deny wins. If any allow rule applies to this tunnel scope, default becomes deny-unless-allowed.
func (a *ACLStore) Allowed(tunnelKey string, remoteAddr string) bool {
	ipStr, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		ipStr = remoteAddr
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	var hasAllowRules bool
	var allowMatch bool
	var denyMatch bool

	for _, r := range a.rules {
		if !applicableRule(r, tunnelKey) {
			continue
		}
		if r.Allow {
			hasAllowRules = true
			if cidrContainsRule(r, ip) {
				allowMatch = true
			}
		} else if cidrContainsRule(r, ip) {
			denyMatch = true
		}
	}
	if denyMatch {
		return false
	}
	if hasAllowRules && !allowMatch {
		return false
	}
	return true
}
