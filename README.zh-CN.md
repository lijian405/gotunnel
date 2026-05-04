# Gotunnel

**[English → README.md](README.md)**

Gotunnel 是用 **Go** 实现的轻量级 **TCP 反向隧道**：公网 **服务端（Server）** 与内网 **客户端（Client）** 配合，把本机 TCP 端口映射到公网端口，思路接近 frp/ngrok，便于二次开发。

- **控制通道**与**数据通道**分离（两个监听端口）。
- **TOML** 配置；控制/数据通道可选 **TLS**；日志使用 **slog**（JSON）。
- **Web 管理端**（Gin + JWT + WebSocket），静态资源通过 `go:embed` 打进二进制，源目录为 **`internal/webui/dist`**。

| 文档 | 路径 |
|------|------|
| 产品需求（Word） | `docs/golang+intranet+tunnel+prd+v2.docx` |
| 开发 / 架构说明 | [`docs/dev.md`](docs/dev.md) |

---

## 功能概览

- 多 Client、多隧道；**公网端口（remote_port）** 全局唯一与冲突检测。
- 二进制协议：`[消息类型:1 字节][长度:4 字节大端][负载]`；控制类消息负载为 JSON。
- Client **指数退避**重连；**Ping/Pong** 心跳；服务端心跳超时断开。
- 隧道 **Token** 鉴权；错误 Token 累计后可 **封禁来源 IP**（可配置）。
- **ACL**（全局或按隧道）：拒绝优先；若存在允许规则则采用「默认拒绝、仅放行匹配网段」。
- Web：总览、Client、隧道、实时日志（WebSocket）、ACL、系统设置（隧道 Token / 日志级别 / 修改密码等）。

## 环境要求

- **Go 1.22+**（见 `go.mod`）
- 发布构建无需 CGO（交叉编译脚本使用 `CGO_ENABLED=0`）

## 目录结构

```
cmd/server/          # 服务端入口
cmd/client/          # 客户端入口
internal/protocol/   # 帧格式与消息类型
internal/config/     # TOML 解析
internal/server/     # 隧道调度、Web API、ACL 等
internal/client/     # 控制连接与数据中继
internal/webui/      # go:embed dist/（管理端静态资源）
pkg/util/            # ConnID、双向 Relay
configs/             # 配置示例与本地配置
scripts/             # build-cross.sh / build-cross.ps1 交叉编译
```

## 快速开始

1. **复制配置**并修改**隧道 Token**、Web 登录密码等：

   ```bash
   cp configs/server.toml.example configs/server.toml
   cp configs/client.toml.example configs/client.toml
   ```

2. **启动服务端**（按需改 `[server]` 端口与 `[web]`）：

   ```bash
   go run ./cmd/server -config configs/server.toml
   ```

3. **启动客户端**（`server_addr`、端口、`token` 与服务端一致；配置 `[[tunnel]]`）：

   ```bash
   go run ./cmd/client -config configs/client.toml
   ```

4. **打开 Web 管理**（`[web] enabled = true` 时）：浏览器访问配置的地址（如 `http://127.0.0.1:7080`），使用 `[web].username` / `[web].password` 登录。

## 配置要点

| 段落 | 作用 |
|------|------|
| `[server]` | 监听地址、`control_port`、`data_port`、隧道 `token`、鉴权失败封禁、客户端心跳超时等 |
| `[tls]`（服务端） | 是否为控制/数据端口启用 TLS |
| `[web]` | 管理端监听、JWT、`jwt_secret`、登录失败锁定等 |
| `[client]` | 服务端地址、端口、`client_id`、重连与心跳间隔 |
| `[[tunnel]]` | 隧道名、本机 `local_host`/`local_port`、公网 `remote_port` |

完整字段见 `configs/*.toml.example`。

## 编译

本机二进制：

```bash
make build
# 或
go build -o bin/gotunnel-server ./cmd/server
go build -o bin/gotunnel-client ./cmd/client
```

### 多平台交叉编译

| 环境 | 命令 |
|------|------|
| Windows PowerShell | `.\scripts\build-cross.ps1` |
| Bash（Linux / macOS / Git Bash） | `./scripts/build-cross.sh` |
| Make（需本机有 `bash`） | `make cross` |

可通过环境变量 `VERSION`、`OUT` 指定版本号与输出目录（默认 `dist/cross/`）。目标为 **linux / darwin / windows** × **amd64 / arm64**，各生成 server、client 两个二进制。

正式发版还可使用 [GoReleaser](https://goreleaser.com/)，配置见 `.goreleaser.yaml`。

## Docker

```bash
docker compose up --build
```

按 `docker-compose.yml` 挂载自己的 `configs/server.toml` 即可。

## 管理端静态资源

管理界面静态文件放在 **`internal/webui/dist`**，由 `internal/webui/embed.go` 嵌入。若你自行用 Vue/Vite 等构建前端，将构建产物输出到该目录后再执行 `go build`。

仓库中 `Makefile` 的 `web-build` 默认假设存在 `web/` 下的 npm 工程；若无该目录，可直接维护 `internal/webui/dist`。

## 测试与 CI

```bash
go test ./...
```

CI 配置：`.github/workflows/ci.yml`。

## 协议摘要

| 十六进制 | 名称 | 方向 | 负载 |
|----------|------|------|------|
| `0x01` | Register | C→S | JSON：token、client_id、tunnels |
| `0x02` | RegisterAck | S→C | JSON：success、message |
| `0x03` | NewConn | S→C | JSON：conn_id、tunnel_name |
| `0x04` | NewConnReady | C→S | JSON：conn_id |
| `0x05` / `0x06` | Ping / Pong | C↔S | 空 |
| `0xff` | Error | 双向 | JSON：code、message |

## 安全建议

- 生产环境务必修改默认 **隧道 Token**、**Web 密码** 与 **`jwt_secret`**。
- 在不可信网络中建议为控制/数据通道开启 **TLS**。
- 管理端建议 `[web].addr` 绑定 **127.0.0.1**，对外由 Nginx 等做 **HTTPS** 反向代理。

## 许可证

若对外分发，请在仓库根目录添加 `LICENSE` 并写明许可证条款。
