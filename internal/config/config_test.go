package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadServerConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	content := `
[server]
bind_addr = "127.0.0.1"
control_port = 7000
data_port = 7001
token = "secret"

[web]
enabled = false
`
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadServerConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.AuthFailBanCount != 3 {
		t.Fatal(c.Server.AuthFailBanCount)
	}
	if c.Server.ClientHeartbeatTimeoutSec != 90 {
		t.Fatal(c.Server.ClientHeartbeatTimeoutSec)
	}
}

func TestLoadClientConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "client.toml")
	content := `
[client]
server_addr = "127.0.0.1"
control_port = 7000
data_port = 7001
token = "secret"

[[tunnel]]
name = "t"
local_host = "127.0.0.1"
local_port = 80
remote_port = 8080
`
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadClientConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Client.ReconnectIntervalSec != 5 {
		t.Fatal(c.Client.ReconnectIntervalSec)
	}
	if len(c.Tunnel) != 1 || c.Tunnel[0].Name != "t" {
		t.Fatal(c.Tunnel)
	}
}
