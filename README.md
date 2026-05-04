# Gotunnel

**[中文说明 → README.zh-CN.md](README.zh-CN.md)**

Gotunnel is a lightweight **TCP reverse tunnel** written in Go: a public **server** and a private **client** expose local TCP ports through a relay, similar in spirit to frp/ngrok but easy to customize.

- **Control channel** and **data channel** are separate TCP listeners.
- **TOML** configuration, optional **TLS**, structured **slog** logging.
- **Web admin** (Gin + JWT + WebSocket) with SPA assets embedded under `internal/webui/dist`.

| Document | Path |
|----------|------|
| Product / PRD (binary) | `docs/golang+intranet+tunnel+prd+v2.docx` |
| Dev / architecture notes | [`docs/dev.md`](docs/dev.md) |

---

## Features

- Multi-client, multi-tunnel; global **remote port** uniqueness and conflict checks.
- Binary protocol: `[MsgType:1][Length:4 BE][Payload]`; JSON payloads for control messages.
- Client **exponential backoff** reconnect; **Ping/Pong** heartbeat; server-side idle timeout.
- **Token** auth for tunnels; optional **IP ban** after repeated bad tunnel tokens.
- **ACL** (global or per-tunnel): deny wins; optional allow-list mode when allow rules exist.
- Web UI: dashboard, clients, tunnels, logs (WS), ACL, settings (tunnel token / log level / password).

## Requirements

- **Go 1.22+** (see `go.mod`)
- No CGO required for release builds (`CGO_ENABLED=0` in cross scripts)

## Repository layout

```
cmd/server/          # Server entry
cmd/client/          # Client entry
internal/protocol/   # Framing + message types
internal/config/     # TOML loaders
internal/server/     # Tunnel hub, web API, ACL, …
internal/client/     # Control loop + data relay
internal/webui/      # go:embed dist/ (admin SPA static files)
pkg/util/            # Conn IDs, TCP relay
configs/             # server.toml / client.toml examples
scripts/             # build-cross.sh, build-cross.ps1
```

## Quick start

1. **Copy configs** and set a strong shared **tunnel token** and web password:

   ```bash
   cp configs/server.toml.example configs/server.toml
   cp configs/client.toml.example configs/client.toml
   ```

2. **Server** (adjust `[server]` bind ports and `[web]` if needed):

   ```bash
   go run ./cmd/server -config configs/server.toml
   ```

3. **Client** (point `server_addr`, ports, and `token` at the server; define `[[tunnel]]` entries):

   ```bash
   go run ./cmd/client -config configs/client.toml
   ```

4. **Web admin** (when `[web] enabled = true`): open the configured address (e.g. `http://127.0.0.1:7080`) and sign in with `[web].username` / `[web].password`.

## Configuration highlights

| Section | Role |
|---------|------|
| `[server]` | `bind_addr`, `control_port`, `data_port`, tunnel `token`, auth ban / heartbeat timeout |
| `[tls]` (server) | Optional TLS for control + data listeners |
| `[web]` | Admin HTTP listen address, JWT, bcrypt password, login lockout |
| `[client]` | Server address, ports, `client_id`, reconnect + heartbeat intervals |
| `[[tunnel]]` | `name`, `local_host` / `local_port`, `remote_port` |

See `configs/*.toml.example` for full keys.

## Build

Local binaries:

```bash
make build
# or
go build -o bin/gotunnel-server ./cmd/server
go build -o bin/gotunnel-client ./cmd/client
```

### Cross-compilation

| Environment | Command |
|-------------|---------|
| Windows PowerShell | `.\scripts\build-cross.ps1` |
| Bash (Linux / macOS / Git Bash) | `./scripts/build-cross.sh` |
| Make (needs `bash`) | `make cross` |

Optional env: `VERSION`, `OUT` (default `dist/cross/`). Produces **linux/darwin/windows × amd64/arm64** for both binaries (`gotunnel-server_*`, `gotunnel-client_*`).

Release packaging: [GoReleaser](https://goreleaser.com/) — `.goreleaser.yaml`.

## Docker

```bash
docker compose up --build
```

Mount your own `configs/server.toml` as in `docker-compose.yml`.

## Web UI assets

Static admin UI is embedded from **`internal/webui/dist`** (`internal/webui/embed.go`). Rebuild that directory (e.g. your own Vue/Vite output) before `go build` if you customize the console.

`Makefile` target `web-build` expects a `web/` npm project if you add one; otherwise maintain `internal/webui/dist` directly.

## Tests & CI

```bash
go test ./...
```

GitHub Actions: `.github/workflows/ci.yml`.

## Protocol (summary)

| Byte | Name | Direction | Payload |
|------|------|-----------|---------|
| `0x01` | Register | C→S | JSON: token, client_id, tunnels |
| `0x02` | RegisterAck | S→C | JSON: success, message |
| `0x03` | NewConn | S→C | JSON: conn_id, tunnel_name |
| `0x04` | NewConnReady | C→S | JSON: conn_id |
| `0x05` / `0x06` | Ping / Pong | C↔S | empty |
| `0xff` | Error | either | JSON: code, message |

## Security notes

- Change default **tunnel token** and **web** password / `jwt_secret` before production.
- Prefer **TLS** for control and data channels in untrusted networks.
- Bind `[web].addr` to `127.0.0.1` and put HTTPS in front (e.g. Nginx) when exposing admin UI.

## License

Specify a license in a root `LICENSE` file if you distribute this project.
