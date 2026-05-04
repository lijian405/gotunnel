package config

import (
	"os"

	"github.com/pelletier/go-toml/v2"
)

type ServerTLS struct {
	Enabled  bool   `toml:"enabled"`
	CertFile string `toml:"cert_file"`
	KeyFile  string `toml:"key_file"`
}

type ServerLog struct {
	Level string `toml:"level"`
	File  string `toml:"file"`
}

type ServerSection struct {
	BindAddr                   string `toml:"bind_addr"`
	ControlPort                int    `toml:"control_port"`
	DataPort                   int    `toml:"data_port"`
	Token                      string `toml:"token"`
	AuthFailBanCount           int    `toml:"auth_fail_ban_count"`
	AuthBanDurationSeconds     int    `toml:"auth_ban_duration_seconds"`
	ClientHeartbeatTimeoutSec  int    `toml:"client_heartbeat_timeout_seconds"`
}

type WebSection struct {
	Enabled             bool   `toml:"enabled"`
	Addr                string `toml:"addr"`
	Username            string `toml:"username"`
	Password            string `toml:"password"` // plaintext in file; hashed at runtime on first use pattern — we bcrypt compare against stored hash if prefixed "bcrypt:" else migrate
	JWTSecret           string `toml:"jwt_secret"`
	JWTExpireSeconds    int    `toml:"jwt_expire_seconds"`
	TLSEnabled          bool   `toml:"tls_enabled"`
	LoginMaxAttempts    int    `toml:"login_max_attempts"`
	LoginLockoutSeconds int    `toml:"login_lockout_seconds"`
}

type ServerConfig struct {
	Server ServerSection `toml:"server"`
	TLS    ServerTLS   `toml:"tls"`
	Log    ServerLog   `toml:"log"`
	Web    WebSection  `toml:"web"`
}

func LoadServerConfig(path string) (*ServerConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c ServerConfig
	if err := toml.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.Server.AuthFailBanCount <= 0 {
		c.Server.AuthFailBanCount = 3
	}
	if c.Server.AuthBanDurationSeconds <= 0 {
		c.Server.AuthBanDurationSeconds = 3600
	}
	if c.Server.ClientHeartbeatTimeoutSec <= 0 {
		c.Server.ClientHeartbeatTimeoutSec = 90
	}
	if c.Web.LoginMaxAttempts <= 0 {
		c.Web.LoginMaxAttempts = 5
	}
	if c.Web.LoginLockoutSeconds <= 0 {
		c.Web.LoginLockoutSeconds = 600
	}
	if c.Web.JWTExpireSeconds <= 0 {
		c.Web.JWTExpireSeconds = 86400
	}
	return &c, nil
}
