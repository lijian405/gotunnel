package config

import (
	"os"

	"github.com/pelletier/go-toml/v2"
)

type ClientTLS struct {
	Enabled            bool `toml:"enabled"`
	InsecureSkipVerify bool `toml:"insecure_skip_verify"`
}

type ClientLog struct {
	Level string `toml:"level"`
}

type TunnelEntry struct {
	Name       string `toml:"name"`
	LocalHost  string `toml:"local_host"`
	LocalPort  int    `toml:"local_port"`
	RemotePort int    `toml:"remote_port"`
}

type ClientSection struct {
	ServerAddr               string `toml:"server_addr"`
	ControlPort              int    `toml:"control_port"`
	DataPort                 int    `toml:"data_port"`
	Token                    string `toml:"token"`
	ClientID                 string `toml:"client_id"`
	ReconnectIntervalSec     int    `toml:"reconnect_interval_seconds"`
	MaxReconnectIntervalSec  int    `toml:"max_reconnect_interval_seconds"`
	HeartbeatIntervalSec     int    `toml:"heartbeat_interval_seconds"`
	HeartbeatTimeoutSec      int    `toml:"heartbeat_timeout_seconds"`
}

type ClientConfig struct {
	Client ClientSection `toml:"client"`
	Tunnel []TunnelEntry `toml:"tunnel"`
	TLS    ClientTLS     `toml:"tls"`
	Log    ClientLog     `toml:"log"`
}

func LoadClientConfig(path string) (*ClientConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c ClientConfig
	if err := toml.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.Client.ReconnectIntervalSec <= 0 {
		c.Client.ReconnectIntervalSec = 5
	}
	if c.Client.MaxReconnectIntervalSec <= 0 {
		c.Client.MaxReconnectIntervalSec = 60
	}
	if c.Client.HeartbeatIntervalSec <= 0 {
		c.Client.HeartbeatIntervalSec = 30
	}
	if c.Client.HeartbeatTimeoutSec <= 0 {
		c.Client.HeartbeatTimeoutSec = 90
	}
	if c.Client.ClientID == "" {
		c.Client.ClientID = "default-client"
	}
	return &c, nil
}
