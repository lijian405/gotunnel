# Golang 内网穿透服务 TCP 端口转发平台开发需求文档
**版本**：v1.0  
**日期**：2026 年 5 月  
**适用范围**：后端开发团队 / 运维团队 / 架构评审

## 1. 项目概述
本项目旨在使用 Go 语言开发一套轻量、高性能的内网穿透（NAT 穿透）系统，实现将内网任意主机的指定 TCP 端口通过公网服务器暴露给外部访问，功能类似于 frp、ngrok 等开源工具，但更便于定制化和二次开发。

### 1.1 背景与需求
在以下典型场景中，内网穿透技术不可或缺：
- 开发者本地调试 Webhook、API 回调等需公网访问的服务
- 远程访问家庭或企业内网的私有服务（如 NAS、摄像头、数据库）
- 无公网 IP 的服务器需要对外提供稳定服务
- 临时演示或测试环境的快速外网暴露

### 1.2 核心目标
- 实现服务端（Server）与客户端（Client）两个独立可执行程序
- 支持 TCP 协议的任意端口转发
- 支持多客户端、多隧道并发连接
- 提供简洁的配置文件与命令行参数支持
- 确保连接稳定性，实现自动心跳与断线重连机制

### 1.3 技术选型
| 技术方向 | 选择方案 | 说明 |
|---------|---------|------|
| 开发语言 | Go 1.21+ | 原生并发支持，网络性能出色，单一二进制部署 |
| 传输协议 | TCP / TLS | 控制通道 + 数据通道分离，TLS 可选加密 |
| 配置格式 | TOML / YAML | 可读性强，支持多隧道配置 |
| 依赖管理 | Go Modules | 标准工具链 |
| 日志库 | zap / slog | 结构化日志，高性能 |
| 构建工具 | Makefile + goreleaser | 多平台交叉编译 |

## 2. 系统架构
### 2.1 架构总览
系统由三个角色组成：
- **公网服务器（Server）**：部署在拥有公网 IP 的云服务器上，负责接收外部访问并转发流量
- **内网客户端（Client）**：运行在内网目标机器上，主动连接 Server 建立隧道
- **本地服务（Local Service）**：Client 所在机器上实际提供服务的进程（如 HTTP、SSH、数据库等）

### 2.2 连接流程
完整的连接建立流程如下：
1. Client 启动，读取配置，向 Server 的控制端口发起 TCP 长连接（控制通道）
2. Server 验证 Client 身份（Token 鉴权）
3. Server 为每条隧道配置在公网监听指定端口（公网暴露端口）
4. 外部用户连接 Server 公网端口，Server 通知 Client 建立新的数据通道连接
5. Client 收到通知，同时向 Server 数据端口和本地服务发起连接
6. Server 将外部连接与 Client 数据连接进行双向 IO 绑定（Splice）
7. 数据开始在 外部用户 ↔ Server ↔ Client ↔ 本地服务 之间透明传输

### 2.3 通道模型
| 通道类型 | 方向 | 端口 | 说明 |
|---------|------|------|------|
| 控制通道 | Client → Server | 可配置，默认 7000 | 长连接，传输控制指令与心跳 |
| 数据通道 | Client → Server | 可配置，默认 7001 | 每次外部请求新建，用于透明数据转发 |
| 公网端口 | 外部用户 → Server | 由隧道配置决定 | 外部访问入口，每条隧道独立监听 |
| 本地端口 | Client → 本地服务 | 由隧道配置决定 | Client 转发数据到本机服务 |

## 3. 功能模块设计
### 3.1 服务端（Server）
#### 3.1.1 控制通道管理
- 监听指定 TCP 端口，接受 Client 的控制连接
- 解析 Client 注册报文，验证 Token
- 维护 Client 连接状态表（ClientID → Conn）
- 定期发送心跳 Ping，超时未响应则断开并清理资源
- 支持多 Client 并发注册，每个 Client 可携带多条隧道配置

#### 3.1.2 隧道端口管理
- 根据 Client 注册的隧道信息，动态在公网侧 Listen 对应端口
- 同一端口不可重复注册，需返回冲突错误
- Client 断连时，自动关闭对应公网监听端口并回收资源

#### 3.1.3 数据转发
- 外部连接到达时，为该连接生成唯一 ConnID
- 通过控制通道向对应 Client 发送 NewConn 指令，携带 ConnID
- 在数据通道等待 Client 携带相同 ConnID 的回连
- 将外部连接与 Client 数据连接进行双向 io.Copy（goroutine 对）
- 任意一端关闭，另一端同步关闭

#### 3.1.4 可选 TLS 加密
- 控制通道与数据通道均支持 TLS 升级
- Server 加载证书与私钥，支持自签名证书
- Client 配置是否跳过证书验证（InsecureSkipVerify）

### 3.2 客户端（Client）
#### 3.2.1 控制通道
- 启动时向 Server 发起 TCP 连接
- 发送注册报文（含 Token、ClientID、隧道列表）
- 维护长连接，处理 Server 下发的控制指令
- 实现断线重连：指数退避策略，最大重试间隔可配置（默认 60s）

#### 3.2.2 心跳机制
- 定期向 Server 发送 Ping 消息（默认 30s 一次）
- 若超过指定时间（默认 90s）未收到 Server 响应，主动重连

#### 3.2.3 数据通道处理
收到 Server 的 NewConn 指令后，同时执行：
- 向 Server 数据端口发起新 TCP 连接，携带 ConnID 进行握手
- 向本地服务（LocalHost:LocalPort）发起新 TCP 连接
- 两个连接建立成功后，启动双向 io.Copy 进行数据中继
- 任意连接断开，同步清理另一侧

### 3.3 通信协议
控制通道使用自定义简洁二进制协议，格式如下：
```
[ MsgType: 1 byte ] [ Length: 4 bytes (big-endian) ] [ Payload: N bytes ]
```

| 消息类型 | 值（Hex） | 方向 | Payload 说明 |
|---------|-----------|------|--------------|
| Register | 0x01 | C → S | JSON: `{token, client_id, tunnels:[{name,remote_port,local_port,local_host}]}` |
| RegisterAck | 0x02 | S → C | JSON: `{success, message}` |
| NewConn | 0x03 | S → C | JSON: `{conn_id, tunnel_name}` |
| NewConnReady | 0x04 | C → S | JSON: `{conn_id}`（数据通道握手） |
| Ping | 0x05 | C → S | 空 Payload |
| Pong | 0x06 | S → C | 空 Payload |
| Error | 0xFF | 双向 | JSON: `{code, message}` |

## 4. 配置文件设计
### 4.1 服务端配置（server.toml）
```toml
[server]
bind_addr     = "0.0.0.0"   # 监听地址
control_port  = 7000         # 控制通道端口
data_port     = 7001         # 数据通道端口
token         = "your-secret-token"  # 鉴权 Token

[tls]
enabled       = false
cert_file     = "server.crt"
key_file      = "server.key"

[log]
level         = "info"      # debug | info | warn | error
file          = ""          # 空则输出到 stdout
```

### 4.2 客户端配置（client.toml）
```toml
[client]
server_addr   = "your.server.com"
control_port  = 7000
data_port     = 7001
token         = "your-secret-token"
reconnect_interval = 5      # 初始重连间隔（秒）
max_reconnect_interval = 60 # 最大重连间隔（秒）
heartbeat_interval = 30     # 心跳间隔（秒）

[[tunnel]]
name          = "ssh"
local_host    = "127.0.0.1"
local_port    = 22
remote_port   = 10022       # 公网暴露端口

[[tunnel]]
name          = "web"
local_host    = "127.0.0.1"
local_port    = 8080
remote_port   = 18080

[tls]
enabled             = false
insecure_skip_verify = false

[log]
level         = "info"
```

## 5. 项目目录结构
```
gotunnel/
├── cmd/
│   ├── server/
│   │   └── main.go          # Server 入口
│   └── client/
│       └── main.go          # Client 入口
├── internal/
│   ├── protocol/
│   │   ├── message.go       # 消息类型定义
│   │   ├── encoder.go       # 编码（写入连接）
│   │   └── decoder.go       # 解码（从连接读取）
│   ├── server/
│   │   ├── server.go        # Server 主逻辑
│   │   ├── client_conn.go   # Client 连接管理
│   │   ├── tunnel.go        # 隧道端口管理
│   │   └── proxy.go         # 数据转发
│   ├── client/
│   │   ├── client.go        # Client 主逻辑
│   │   ├── control.go       # 控制通道
│   │   └── proxy.go         # 数据通道
│   └── config/
│       ├── server.go        # Server 配置结构
│       └── client.go        # Client 配置结构
├── pkg/
│   └── util/
│       ├── io.go            # 双向 IO 拷贝工具
│       └── id.go            # ConnID 生成器
├── configs/
│   ├── server.toml.example
│   └── client.toml.example
├── Makefile
├── go.mod
└── README.md
```

## 6. 核心实现要点
### 6.1 双向 IO 中继
数据转发的核心是将两个 `net.Conn` 进行双向透明复制：
```go
func Relay(c1, c2 net.Conn) {
    var wg sync.WaitGroup
    wg.Add(2)
    go func() { defer wg.Done(); io.Copy(c1, c2); c1.CloseWrite() }()
    go func() { defer wg.Done(); io.Copy(c2, c1); c2.CloseWrite() }()
    wg.Wait()
}
```

### 6.2 数据通道匹配
Server 使用 `sync.Map` 存储待匹配的 ConnID，数据通道握手后进行连接配对：
```go
// Server 侧：存储等待中的外部连接
pendingConns.Store(connID, externalConn)

// 收到 Client 数据通道握手后：
extConn, ok := pendingConns.LoadAndDelete(connID)
if ok { go Relay(clientDataConn, extConn.(net.Conn)) }
```

### 6.3 指数退避重连
```go
interval := cfg.ReconnectInterval
for {
    if err := c.connect(); err == nil { break }
    time.Sleep(time.Duration(interval) * time.Second)
    interval = min(interval*2, cfg.MaxReconnectInterval)
}
```

## 7. 非功能需求
| 类别 | 指标 | 要求 |
|------|------|------|
| 性能 | 并发隧道数 | 单 Server 支持 ≥ 1000 条并发隧道 |
| 性能 | 转发吞吐量 | 单隧道吞吐量 ≥ 500 Mbps（受限于网络带宽） |
| 性能 | 连接建立延迟 | 从外部请求到数据通道就绪 ≤ 100ms（局域网内） |
| 稳定性 | 自动重连 | 网络中断后 5s 内自动重连，重连成功率 100% |
| 稳定性 | 内存泄漏 | 长时间运行不出现 goroutine 泄漏 |
| 安全性 | Token 鉴权 | 未授权 Client 连接 3 次失败后封禁 IP（可配置） |
| 安全性 | TLS 支持 | 可选 TLS 1.2+ 加密所有通信 |
| 可观测性 | 结构化日志 | JSON 格式日志，包含 timestamp、level、client_id、tunnel |
| 可观测性 | 运行时统计 | 暴露活跃连接数、流量统计等 metrics（可选 Prometheus） |
| 部署 | 单一二进制 | 无外部依赖，支持 Linux/macOS/Windows 多平台 |

## 8. 开发阶段规划
| 阶段 | 里程碑 | 主要任务 | 预计工期 |
|------|--------|----------|----------|
| Phase 1 | 基础通信 | 协议定义、控制通道、Register/Ping/Pong 实现 | 3 天 |
| Phase 2 | 单隧道转发 | 数据通道、NewConn 流程、双向 Relay 实现 | 3 天 |
| Phase 3 | 多隧道 & 多客户端 | 并发管理、端口冲突检测、资源回收 | 3 天 |
| Phase 4 | 稳定性 | 断线重连、心跳超时、goroutine 泄漏检测 | 2 天 |
| Phase 5 | 安全与配置 | TLS、Token 鉴权、TOML 配置文件解析 | 2 天 |
| Phase 6 | 可观测性 | 结构化日志、metrics、Admin HTTP API（可选） | 2 天 |
| Phase 7 | 测试 & 发布 | 单元测试、集成测试、多平台构建、文档 | 3 天 |

## 9. 测试要求
### 9.1 单元测试
- 协议编解码器：各消息类型的序列化/反序列化正确性
- 配置解析：合法配置与非法配置的解析行为
- ConnID 生成器：唯一性保证
- Relay 函数：数据完整性验证

### 9.2 集成测试
- Server + Client 在本机完整通信：SSH 端口转发验证
- 多 Client 同时注册，互不干扰
- 模拟网络中断，验证重连逻辑
- 大文件传输（≥ 1GB）验证数据完整性（MD5 校验）
- 并发压力测试：100 并发连接同时通过同一隧道

### 9.3 验收标准
1. 客户端注册后，公网端口可被外部访问
2. SSH、HTTP、数据库等任意 TCP 服务均可正常穿透
3. Client 断网重连后，已有隧道自动恢复
4. Server 日志完整记录所有连接事件
5. goroutine 数量在空闲时恢复到初始水平（无泄漏）

## 10. 交付物清单
| 编号 | 交付物 | 说明 |
|------|--------|------|
| D-01 | 源代码仓库 | 含完整 Go 源码、go.mod、Makefile |
| D-02 | 可执行文件 | Linux/macOS/Windows amd64/arm64 共 6 个二进制包 |
| D-03 | 配置示例 | server.toml.example、client.toml.example |
| D-04 | 单元测试 | 覆盖率 ≥ 70%，CI 自动运行 |
| D-05 | README 文档 | 快速启动、配置说明、常见问题 |
| D-06 | 架构设计文档 | 本文档（PRD） |
| D-07 | Docker 镜像（可选） | Dockerfile + docker-compose.yml |

## 11. 风险与约束
| 风险 | 影响 | 缓解措施 |
|------|------|----------|
| 端口被运营商封锁 | 中等 | 使用 443/8443 等常用端口，或提供端口随机化选项 |
| 高并发下 goroutine 泄漏 | 高 | 使用 context 管理生命周期，集成 goleak 测试 |
| Server 单点故障 | 高 | 文档说明水平扩展方案，预留多 Server 支持接口 |
| Token 明文传输被截获 | 中等 | 强烈建议启用 TLS，文档中标注安全提示 |
| 大量短连接导致 TIME_WAIT 堆积 | 低 | 开启 SO_REUSEADDR，调整系统 tcp_tw_reuse 参数 |

## 12. Web 管理界面
Server 内置 HTTP 服务，提供 Web 管理界面，运维人员可通过浏览器实时查看运行状态、管理隧道、查看日志并进行系统配置。管理页面需登录鉴权，默认监听地址可配置，建议生产环境仅内网访问或配合 Nginx 反代理使用。

### 12.1 技术方案
前端采用「前后端分离」架构：后端提供 RESTful API，前端为纯静态 HTML/CSS/JS（内嵌到 Server 二进制）或独立部署。实时数据通过 WebSocket 推送。

| 技术方向 | 选择方案 | 说明 |
|---------|---------|------|
| HTTP 框架 | Go 标准库 net/http 或 gin | 轻量无外部依赖，内嵌到二进制 |
| API 认证 | JWT (标准库 golang-jwt) | 登录后颁发 Token，有效期可配置 |
| 前端框架 | Vue 3 + Vite 或原生 JS | 打包后内嵌到 Go embed.FS |
| UI 组件库 | Element Plus 或 Naive UI | 快速构建管理模块 UI |
| 实时推送 | WebSocket (gorilla/websocket) | 实时连接状态、日志流推送 |
| 静态文件 | Go 1.16+ embed.FS | 前端资源直接内嵌到二进制，无需附加文件 |

### 12.2 Server 配置新增字段
```toml
[web]
enabled      = true
addr         = "0.0.0.0:7080"   # Web 管理端口
username     = "admin"
password     = "changeme"       # 生产环境请修改
jwt_secret   = "random-secret-key"
jwt_expire   = 86400            # Token 有效期（秒）
tls_enabled  = false            # 建议生产启用
```

### 12.3 功能模块详述
#### 12.3.1 登录与鉴权
- 登录页面：输入用户名/密码，校验成功后颁发 JWT Token
- 所有 API 请求需在 Header 携带 `Authorization: Bearer <token>`
- Token 过期后跳转登录页，支持手动注销
- 支持修改管理员密码

#### 12.3.2 Dashboard 总览
- 实时展示：已连接 Client 数量、活跃隧道数、当前并发连接数
- 流量统计：今日总上行/下行流量、历史走势图（折线图）
- 系统信息：Server 版本、运行时长、CPU/内存占用率
- 今日请求次数及连接失败次数统计卡片

#### 12.3.3 Client 管理
- 列表展示所有已连接 Client：ClientID、IP地址、连接时间、心跳状态、隧道数量
- 支持主动断开指定 Client 连接（需二次确认）
- 点击 Client 可展开详情，查看其隧道列表及流量
- 支持按 ClientID、IP 地址、状态进行搜索/筛选

#### 12.3.4 隧道管理
- 列表展示所有隧道：隧道名称、所属 Client、公网端口、本地地址、状态、实时连接数
- 支持关闭/开启指定隧道（临时停用公网监听）
- 展示每条隧道的实时流量曲线（过去 60 秒滚动图）
- 点击隧道可查看详情：连接历史、总流量、错误次数
- 支持修改隧道公网端口（需重新展开监听，配合权限控制）

#### 12.3.5 访问控制
- IP 白名单/黑名单：支持对单个隧道或全局设置允许/拒绝访问的 IP 段
- 频率限制：可配置单个 IP 单位时间内最大连接次数
- 黑名单详情：IP、拦截时间、触发原因可查看和手动解除

#### 12.3.6 实时日志
- 页面内嵌日志查看器，通过 WebSocket 实时推送 Server 日志流
- 支持按 Level（DEBUG/INFO/WARN/ERROR）进行过滤
- 支持按 ClientID、Tunnel 名称进行关键字搜索
- 支持日志下载（按时间范围导出为文件）
- 最新 N 条日志内存缓存，连接 WebSocket 时先发送历史记录（默认 500 条）

#### 12.3.7 系统设置
- 在线修改 Token（修改后存量 Client 断连，需重新配置 Client）
- 在线调整日志级别无需重启
- 查看当前工作线程数量、goroutine 数量
- 端口占用列表：展示所有公网展开的监听端口及状态
- 支持在线生成自签名 TLS 证书（使用 crypto/x509）

### 12.4 RESTful API 接口表
| Method | Path | 说明 | 鉴权 |
|--------|------|------|------|
| POST | /api/auth/login | 登录，获取 JWT Token | 无 |
| POST | /api/auth/logout | 注销 Token | 是 |
| PUT | /api/auth/password | 修改密码 | 是 |
| GET | /api/stats | Dashboard 汇总数据与流量走势 | 是 |
| GET | /api/clients | 获取所有 Client 列表 | 是 |
| GET | /api/clients/:id | 获取单个 Client 详情及其隧道 | 是 |
| DELETE | /api/clients/:id | 主动断开 Client 连接 | 是 |
| GET | /api/tunnels | 获取所有隧道列表 | 是 |
| PUT | /api/tunnels/:id/status | 开启/关闭隧道 | 是 |
| GET | /api/tunnels/:id/traffic | 获取隧道流量历史数据 | 是 |
| GET | /api/acl | 获取 IP 访问控制列表 | 是 |
| POST | /api/acl | 新增 IP 规则（白/黑名单） | 是 |
| DELETE | /api/acl/:id | 删除 IP 规则 | 是 |
| GET | /api/settings | 获取当前系统配置 | 是 |
| PUT | /api/settings | 更新系统配置（部分配置支持热更新） | 是 |
| GET | /api/logs | 查询日志（可过滤、分页） | 是 |
| GET | /ws/logs | WebSocket 实时日志流 | 是 |
| GET | /ws/stats | WebSocket 实时统计推送（1s 间隔） | 是 |

### 12.5 页面路由与层级结构
```
/login                    # 登录页
/                         # Dashboard 总览
/clients                  # Client 列表
/clients/:id              # Client 详情 + 隧道列表
/tunnels                  # 隧道列表
/tunnels/:id              # 隧道详情 + 流量图
/logs                     # 实时日志查看器
/acl                      # 访问控制（IP 白/黑名单）
/settings                 # 系统设置
```

### 12.6 目录结构补充
在 `internal/server/` 目录下新增以下文件：
```
internal/server/
    web.go           # HTTP Server 启动、路由注册、静态文件 embed
    api_auth.go      # 登录/登出/修改密码 handler
    api_stats.go     # Dashboard 数据接口
    api_clients.go   # Client 管理接口
    api_tunnels.go   # 隧道管理接口
    api_acl.go       # IP 访问控制接口
    api_settings.go  # 系统设置接口
    api_logs.go      # 日志查询接口
    ws_logs.go       # WebSocket 日志推送
    ws_stats.go      # WebSocket 实时统计推送
    middleware.go    # JWT 鉴权中间件、CORS、记录请求

web/                 # 前端源码（Vue 3）
    src/
        views/       # Dashboard.vue, Clients.vue, Tunnels.vue ...
        components/  # 公共组件 TrafficChart.vue, LogViewer.vue
        api/         # axios 封装层
    dist/            # 构建产物，通过 embed.FS 内嵌到 Go
```

### 12.7 Web 管理面安全要求
- 所有 API 路由（/api/auth/login 除外）必须通过 JWT 中间件鉴权
- 登录失败超过 5 次后锁定 10 分钟，预防暴力破解
- 所有 API 响应不得泄露 Server 内部错误堆栈信息
- 启用 CORS 控制，默认仅允许同域请求
- 所有写操作（PUT/POST/DELETE）记录审计日志（操作人、时间、请求内容）
- 建议生产环境将 Web 管理端口绑定到 127.0.0.1，配合 Nginx 进行 HTTPS 反代理
- 密码存储使用 bcrypt 哈希，不得明文存储

### 12.8 Web 界面开发工期估算
| 阶段 | 里程碑 | 主要任务 | 预计工期 |
|------|--------|----------|----------|
| Web-P1 | 后端 HTTP 框架 + JWT 鉴权 | HTTP Server 启动、登录接口、JWT 中间件、密码 bcrypt | 2 天 |
| Web-P2 | 核心 API 开发 | Client/Tunnel/Stats/Logs/ACL/Settings 全部 REST 接口 | 3 天 |
| Web-P3 | WebSocket 实时模块 | 日志推送、实时统计推送 | 2 天 |
| Web-P4 | 前端开发 | Vue 3 页面开发、图表组件、WebSocket 客户端 | 4 天 |
| Web-P5 | 打包 + 内嵌 | Vite 构建前端，embed.FS 内嵌到 Server 二进制 | 1 天 |
| Web-P6 | 测试 + 安全加固 | 单元测试、登录失败锁定、安全审计 | 2 天 |

> Web 管理界面新增开发周期共 14 个工作日，叠加到原有 18 天后，整体项目总周期约为 32 个工作日。

## 附录 A：参考资料
- frp（Fast Reverse Proxy）：https://github.com/fatedier/frp
- ngrok 开源版本：https://github.com/inconshreveable/ngrok
- Go 标准库 net 包文档：https://pkg.go.dev/net
- Go 并发模式：https://go.dev/blog/pipelines
- TLS in Go：https://pkg.go.dev/crypto/tls

## 附录 B：术语表
| 术语 | 英文 | 说明 |
|------|------|------|
| 内网穿透 | NAT Traversal / Intranet Penetration | 将内网服务通过公网服务器暴露给外部访问的技术 |
| 隧道 | Tunnel | 一条内网端口到公网端口的映射关系 |
| 控制通道 | Control Channel | Client 与 Server 之间的长连接，用于传输控制消息 |
| 数据通道 | Data Channel | 每次外部请求新建的短连接，用于透明数据转发 |
| ConnID | Connection ID | 每个外部连接的唯一标识符，用于配对 Client 数据通道 |
| 双向中继 | Bidirectional Relay | 将两个 net.Conn 的数据互相透明复制的操作 |