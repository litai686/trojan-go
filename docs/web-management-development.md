# Trojan-Go 内嵌 Web 管理端实施规格

> 面向 AI 编码代理的实施文档。本文只包含已确定的实现约束，不再保留讨论项或待确认项。
>
> 目标仓库：`github.com/p4gefau1t/trojan-go`（根模块）  
> 目标产物：单个 `trojan-go` 二进制内嵌两套管理端；服务端管理代理，客户端复用 desktop 前端。  
> 非目标：修改 `desktop/` 模块；在管理进程内运行代理核心。

## 0. 完成定义

以下条件全部满足才算实现完成：

1. `CGO_ENABLED=0 go build -tags full .` 成功。
2. `CGO_ENABLED=0 go test ./...` 通过（根模块；`desktop` 是独立模块，不纳入）。
3. 首次运行 `trojan-go server` 自动创建 `<data>/server/trojan-go.db`，打印 token；没有证书时核心状态为 `waiting_cert`。
4. 首次运行 `trojan-go client` 自动创建 `<data>/client/trojan-go.db`，打印 token；可登录并复用 desktop 页面。
5. 两端配置、token、会话密钥只存在各自 SQLite；日志保存到数据库同目录的 `logs/` 文件夹（自动创建、按天文件、默认保留 1 天）；不生成配置文件、token 文件、运行配置/临时证书文件。
6. 服务端日志和客户端日志均按天写入各自 `<data>/<server|client>/logs/YYYY-MM-DD.log`，默认保留 1 天；重启管理端后历史日志仍可查询；保留天数由后台设置的 `log_retention_days` / `logRetentionDays` 控制，修改后即时生效并按小时定时清理。
7. `trojan-go -config` 模式已删除，传入时必须报错；`-url`、`-server`/`-client`（easy 模式）保持原行为。

---

## 1. 强制架构约束

### 1.1 进程模型

采用「管理进程 + 核心子进程」：

```text
trojan-go server
├── HTTP 管理端（内嵌服务端 UI）
├── SQLite：server_config / certificates / web_meta / users / web_clients
├── 磁盘日志：logs/YYYY-MM-DD.log（自动创建，默认保留 1 天）
├── 子进程管理、日志捕获、gRPC 客户端
└── 子进程：trojan-go -stdin-format json -stdin-suppress-hint
    └── 实际代理核心（监听 443 等）+ 本地 gRPC API

trojan-go client
├── HTTP 管理端（desktop 前端复制 + /wails/runtime.js shim）
├── SQLite：client_config / profiles / web_meta
├── 磁盘日志：logs/YYYY-MM-DD.log（自动创建，默认保留 1 天）
├── 子进程管理、日志捕获
└── 子进程：trojan-go -stdin-format json -stdin-suppress-hint
    └── 实际客户端核心
```

**禁止**把代理核心放进管理进程。核心存在运行期 `log.Fatal` / `os.Exit` / panic 路径（`proxy/stack.go:19-55`、`log/golog/golog.go:386-404`、`common/error.go:28-33`），同进程会让管理界面一起退出。

### 1.2 单一事实源

- 服务端：`server_config`、`certificates`、`web_clients`、`web_meta` 由管理端维护；`users` 由核心维护累计流量，管理端可增删改配额/用户名/密码哈希。
- 客户端：`profiles`、`client_config`、`web_meta` 由管理端维护。
- 两端日志：各自 `<data>/<server|client>/logs/` 下按天保存的日志文件（`YYYY-MM-DD.log`），默认保留 1 天；不再写入 SQLite。
- 核心运行配置每次由管理进程从 SQLite 生成，通过 stdin 传入；不落地。

### 1.3 安全底线

- 管理端默认只监听回环地址；绑定非回环地址必须打印警告，不提供 `-web-allow-remote`。
- token、session key、TLS 私钥、客户端明文密码不得出现在日志、URL、Referer、API 响应中（创建用户时一次性返回密码除外）。
- 数据库文件 `0600`，数据目录 `0700`；SQLite 和备份按最高敏感级别保护。
- 首次启动不生成自签证书；没有激活证书时核心不启动代理监听。

---

## 2. CLI 与子命令

### 2.1 命令形式

```text
trojan-go server [flags]     # 服务端核心 + 服务端管理端
trojan-go client [flags]     # 客户端核心 + 客户端管理端
trojan-go -url ...           # 保持现有行为
trojan-go -version           # 保持现有行为
```

### 2.2 子命令 flag

| flag | 默认值 | 说明 |
|---|---|---|
| `-data-dir` | `~/.trojan-go` | 数据根目录；也读取环境变量 `TROJAN_GO_DATA_DIR` |
| `-web-listen` | server `127.0.0.1:8090`；client `127.0.0.1:8091` | 管理端监听地址；`:0` 由系统分配；非回环地址直接生效 |
| `-token` | 空 | 更新当前模式 SQLite 中的 token，然后启动 |
| `-show-token` | false | 打印当前模式 DB 中的 token 后退出 |
| `-reset-token` | false | 生成新 token + session key 写入当前模式 DB 后退出 |
| `-no-web` | false | 只运行核心子进程，不启动 HTTP 管理端；client 模式要求已有 `autoStart`/`lastProfileId` |
| `-open` | false | 启动后尝试用系统浏览器打开管理端 |

规则：

- `server`/`client` 均不接受 `-config`；`-config` 启动模式已删除，服务端配置全部在 SQLite。
- `server`/`client` 的 token 和 session key 各自独立，不再有 token/session 文件。
- 远程访问不增加开关；把 `-web-listen` 设为 `0.0.0.0:8090` 或局域网地址即可，只打印警告。
- `-token` 与 `-show-token`/`-reset-token` 同时出现时，先完成 token 操作再决定是否启动；`-show-token`/`-reset-token` 不启动服务。

### 2.3 子命令解析

`flag.Parse()` 遇到第一个非 flag 参数即停止，必须在 `main.go` 的 `flag.Parse()` **之前**预扫描：

```go
// main.go
if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
    if cmd, ok := option.LookupCommand(os.Args[1]); ok {
        if err := cmd.Run(os.Args[2:]); err != nil {
            log.Fatal(err)
        }
        return
    }
    if os.Args[1] == "server" || os.Args[1] == "client" {
        log.Fatal("当前构建未包含 Web 管理端，请使用 -tags full 重新构建")
    }
}
flag.Parse()
// 原有逻辑不变
```

新增 `option/command.go`：

```go
type Command interface {
    Name() string
    Run(args []string) error
}

func RegisterCommand(cmd Command)
func LookupCommand(name string) (Command, bool)
```

`webui/server` 与 `webui/client` 在 `init()` 中 `option.RegisterCommand(...)`。子命令内部必须用 `flag.NewFlagSet`，不得复用全局 `flag.CommandLine`。

### 2.4 兼容性

- `trojan-go server`（位置子命令）与 easy 模式 `trojan-go -server`（flag）不冲突。
- 未构建 Web 组件时输入 `trojan-go server` 必须给出明确提示，不能落入“no valid config”。
- 旧的 `-stdin-format`、`-url`、`-server`、`-client` 均保持原行为。
- `-config` 不再注册为全局 flag；传入 `-config` 必须报错，并提示使用 `server`/`client` 子命令。
- `server` 子命令不读取 `server.yaml`；旧配置需手工迁移，本期不做自动迁移。

---

## 3. 启动与生命周期

### 3.1 服务端启动顺序

1. 预扫描子命令，解析 `-data-dir`、`-web-listen` 等 flag。
2. 创建/校验数据目录。
3. 初始化日志队列（数据库同目录 `logs/` 按天文件批量写，自动创建目录）。
4. 打开/创建 `<data>/server/trojan-go.db`，设置 WAL、`busy_timeout=5000`、`auto_vacuum=INCREMENTAL`，建表。
5. 初始化默认数据：
   - `server_config` 为空 -> 写入默认 JSON（含 `log_retention_days: 1`）。
   - `web_meta.web_token` 为空 -> 生成 32 字节随机 token（Base64 RawURL），打印一次。
   - `web_meta.session_key` 为空 -> 生成 32 字节随机密钥。
   - `users` 为空且 `bootstrap_user_created` 未设置 -> 创建默认用户，写 `users` + `web_clients`，打印随机密码一次，设置 `bootstrap_user_created=1`。
6. 读取 `web_meta.active_cert_id` 和对应证书。
7. 先启动 HTTP 管理端，打印 URL 和 token 提示；启动日志清理任务（启动时一次，之后每小时）。
8. 证书检查：
   - 没有激活证书或证书/私钥无法配对：核心状态设为 `waiting_cert`，不启动核心。
   - 有有效证书：生成核心 JSON，启动子进程；等待本地 gRPC 就绪；就绪后遍历 `web_clients`，通过 `SetUsers(Modify)` 重新应用限速/IP 限制。
9. 捕获子进程 stdout/stderr，批量写 `logs/` 按天文件并推送 SSE。
10. 信号处理：停止子进程、关闭 HTTP、刷新日志队列、关闭数据库。

管理端 HTTP 监听失败不阻止核心启动；记录错误，退出时返回非 0。核心启动失败进入 `error`，管理端保持可用。

### 3.2 客户端启动顺序

1. 解析子命令与 flag。
2. 创建/校验数据目录。
3. 打开/创建 `<data>/client/trojan-go.db`，设置 WAL、`busy_timeout=5000`、`auto_vacuum=INCREMENTAL`，建表。
4. 初始化默认数据：
   - `client_config` 为空 -> 写入默认设置（含 `logRetentionDays: 1`）。
   - `web_meta.web_token` / `session_key` 为空 -> 生成并打印 token。
5. 启动 HTTP 管理端；启动日志清理任务（启动时一次，之后每小时）。
6. 若 `client_config.autoStart` 且 `lastProfileId` 存在且有效，自动激活该 profile；否则等待 UI 操作。
7. 信号处理：停止子进程、关闭 HTTP、刷新日志队列、关闭数据库。

### 3.3 子进程状态机

统一状态：

```text
starting -> running -> stopping -> stopped
                  \-> error
```

- 非主动退出进入 `error`，记录退出码和最后错误。
- 停止：Unix 向进程组发 SIGTERM，5 秒后 SIGKILL；Windows 使用 Job Object + `Process.Kill()`，5 秒后强杀。
- 父进程正常退出必须先停止子进程；Windows 由 Job Object 兜底；Linux 可加 `Pdeathsig`。
- 子进程启动命令固定：

```text
<self> -stdin-format json -stdin-suppress-hint
```

配置 JSON 写入 stdin 后立即关闭。客户端工作目录为 `<data>/client`；服务端工作目录为 `<data>/server`。

---

## 4. 数据目录与 SQLite

### 4.1 根目录解析

按优先级：

1. `-data-dir`
2. `TROJAN_GO_DATA_DIR`
3. `os.UserHomeDir()/.trojan-go`
4. `UserHomeDir` 失败：`os.UserConfigDir()/trojan-go`
5. 再失败：当前工作目录 `.trojan-go`

Windows 示例 `C:\Users\<name>\.trojan-go`，macOS/Linux 同理使用用户主目录。

### 4.2 目录结构

```text
~/.trojan-go/
├── client/
│   ├── trojan-go.db      # client_config / profiles / web_meta
│   ├── logs/             # YYYY-MM-DD.log，自动创建，默认保留 1 天
│   └── backups/
└── server/
    ├── trojan-go.db      # server_config / certificates / web_meta / users / web_clients
    ├── logs/             # YYYY-MM-DD.log，自动创建，默认保留 1 天
    └── backups/
```

不得生成：

- `server.yaml`、`*.bak`
- `runtime/core.json`、`runtime/active.json`
- `certs/*.crt`、`certs/*.key`
- `profiles.json`、`settings.json`、`client.yaml`
- `token`、`session.key`

### 4.3 SQLite 初始化

两个 DB 都必须执行：

```sql
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;
PRAGMA auto_vacuum = INCREMENTAL;
PRAGMA foreign_keys = ON;
```

- 目录 `0700`，DB `0600`。
- SQLite 驱动固定为现有 `modernc.org/sqlite`（纯 Go，`go.mod` 当前版本 `v1.53.0`），驱动名 `sqlite`；禁止引入 `mattn/go-sqlite3` 或其他 CGO 驱动。
- 所有构建与测试必须在 `CGO_ENABLED=0` 下通过；不新增 CGO 依赖。
- `auto_vacuum=INCREMENTAL` 必须在首次建表前设置。
- 所有写操作使用事务；遇到 `SQLITE_BUSY` 重试。
- schema 版本存 `web_meta.schema_version`；后续升级按版本增量迁移。
- 备份使用 `VACUUM INTO`，生成带时间戳文件（`0600`）。

### 4.4 服务端表结构

```sql
CREATE TABLE IF NOT EXISTS server_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS certificates (
  id TEXT PRIMARY KEY,              -- slug
  name TEXT NOT NULL,
  cert_pem TEXT NOT NULL,
  key_pem TEXT NOT NULL,            -- 私钥；DB 必须 0600
  not_after INTEGER NOT NULL,
  sans_json TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS web_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS web_sessions (
  token_hash TEXT PRIMARY KEY,      -- 会话 token 的 SHA-256 哈希
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL,
  password TEXT NOT NULL,           -- SHA224 哈希
  quota INTEGER NOT NULL DEFAULT 0, -- -1=不限；0=禁用；>0=字节上限
  download INTEGER NOT NULL DEFAULT 0,
  upload INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS users_password ON users(password);

CREATE TABLE IF NOT EXISTS web_clients (
  hash TEXT PRIMARY KEY,            -- 对应 users.password
  username TEXT NOT NULL,
  quota INTEGER NOT NULL DEFAULT -1,
  ip_limit INTEGER NOT NULL DEFAULT 0,
  speed_limit_up INTEGER NOT NULL DEFAULT 0,   -- bytes/s
  speed_limit_down INTEGER NOT NULL DEFAULT 0, -- bytes/s
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
```

`web_meta` 约定：

| key | 说明 |
|---|---|
| `schema_version` | schema 版本 |
| `web_token` | 管理端登录 token |
| `session_key` | 会话密钥（token 轮换时一并更新） |
| `active_cert_id` | 当前激活证书 |
| `bootstrap_user_created` | 是否已生成首次引导用户 |

### 4.5 客户端表结构

```sql
CREATE TABLE IF NOT EXISTS client_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS profiles (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  config_json TEXT NOT NULL,        -- 与 desktop ProfileConfig 完全一致
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS web_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS web_sessions (
  token_hash TEXT PRIMARY KEY,      -- 会话 token 的 SHA-256 哈希
  created_at INTEGER NOT NULL
);
```

客户端 `web_meta` 只使用 `schema_version`、`web_token`、`session_key`。

### 4.6 默认配置

服务端 `server_config` 默认值：

```json
{
  "local_addr": "0.0.0.0",
  "local_port": 443,
  "remote_addr": "127.0.0.1",
  "remote_port": 80,
  "disable_http_check": true,
  "log_level": 1,
  "log_retention_days": 1,
  "sni": "",
  "alpn": ["http/1.1"],
  "router": {"enabled": false}
}
```

客户端 `client_config` JSON 的字段必须与 `desktop/internal/store/models.go` 的 `Settings` 完全一致，默认值必须等价于 `desktop/internal/store/store.go` 的 `DefaultSettings()`：

- `autoStart: false`
- `autoCheckUpdate: true`
- `maxLogLines: 2000`
- `theme: "system"`
- `binaryPath: ""`
- `lastProfileId: ""`
- `updateChannel: "stable"`
- `updateRepository: "litai686/trojan-go"`
- `directSites`: 使用 `DefaultDirectSites()` 的完整列表

另加 Web 端字段 `logRetentionDays: 1`。桌面设置页不展示该字段时，保存设置必须保留已有值。

### 4.7 用户与流量语义

- `users.password` 是明文密码的 SHA224 十六进制；`web_clients.hash` 与其相同。
- `quota`：`-1` 不限；`0` 禁用（核心 `reloadUsers` 会移除）；`>0` 为字节上限。
- `download` = 核心 `sent`；`upload` = 核心 `recv`；flush 写 `upload += recv, download += sent`。
- 管理端新增用户必须同时写 `users` 和 `web_clients`；删除同时删除两行。
- 首次引导用户只生成一次，`bootstrap_user_created=1` 后不再生成，避免删除后复活。
- 核心运行配置里的 `password` 始终为空数组，用户只从 `users` 表加载。

---

## 5. 核心配置生成

### 5.1 服务端核心 JSON

管理进程每次启动/重启核心前读取 `server_config` + 当前证书，生成并 stdin 传入：

```json
{
  "run_type": "server",
  "local_addr": "0.0.0.0",
  "local_port": 443,
  "remote_addr": "127.0.0.1",
  "remote_port": 80,
  "disable_http_check": true,
  "password": [],
  "log_level": 1,
  "router": {"enabled": false},
  "ssl": {
    "cert_pem": "-----BEGIN CERTIFICATE-----\n...",
    "key_pem": "-----BEGIN PRIVATE KEY-----\n...",
    "sni": "example.com",
    "alpn": ["http/1.1"],
    "cert_check_rate": 0
  },
  "sqlite": {
    "enabled": true,
    "database": "/home/user/.trojan-go/server/trojan-go.db",
    "check_rate": 30
  },
  "api": {
    "enabled": true,
    "api_addr": "127.0.0.1",
    "api_port": 39127,
    "ssl": {"enabled": false}
  },
  "log_file": ""
}
```

强制注入规则：

- `run_type` 固定 `server`；`password` 固定 `[]`。
- `sqlite.enabled=true`，`database` 使用绝对路径，`check_rate=30`。
- `api.enabled=true`，`api_addr=127.0.0.1`，`api_port` 由管理进程分配空闲回环端口，`ssl.enabled=false`。
- `ssl.cert_pem` / `ssl.key_pem` 来自激活证书；`ssl.cert_check_rate=0`。
- `server_config.sni` / `alpn` 放入 `ssl`；其余字段平铺到顶层。
- `log_file` 为空，日志由父进程捕获。
- 没有激活证书或证书无法配对时，不生成/不启动核心。

### 5.2 客户端核心 JSON

从 `profiles.config_json` 读取 `ProfileConfig`，使用与 `desktop/internal/trojan/config.go` 相同的 `RenderConfig` 语义生成：

- `run_type: "client"`
- `local_addr` / `local_port`
- `remote_addr` / `remote_port`
- `password`
- `ssl.verify`（`verifyTls`）
- `ssl.verify_skip_expiry`：`verifyTls` 开启时恒为 `true`，即校验证书链和域名但忽略 `NotAfter`
- `ssl.sni`
- `ssl.alpn: ["http/1.1"]`
- mux、router bypass 与 desktop 行为一致
- `log_level`

不写 `runtime/active.json`，不生成 `client.yaml`。

### 5.3 核心启动与就绪

1. 生成 JSON。
2. `exec.Command(self, "-stdin-format", "json", "-stdin-suppress-hint")`。
3. 设置工作目录，接入 stdout/stderr 管道。
4. 写入 JSON 后关闭 stdin。
5. 服务端核心还需等待本地 gRPC 就绪；超时或进程退出则置 `error`。
6. gRPC 就绪后，管理端通过 `SetUsers(Modify)` 重新应用 `web_clients` 中的限速/IP 限制。

---

## 6. 登录与安全

### 6.1 Token

- 首次启动每种模式各生成 32 字节随机 token，Base64 RawURL 编码。
- 存在对应 DB 的 `web_meta.web_token`。
- 首次生成打印完整 token；后续启动只提示 `-show-token`。
- `-show-token` 打开 DB 打印后退出。
- `-reset-token` 生成新 token + 新 session key，更新 DB 后退出。
- `-token <value>` 更新 DB 后启动。
- token 不出现在 URL、日志、Referer。

### 6.2 登录流程

1. `GET /` 未登录返回 `login.html`。
2. `POST /api/v1/auth/login`，body `{"token":"..."}`。
3. 服务端从 DB 读取 token，用 `subtle.ConstantTimeCompare` 比较。
4. 成功设置 Cookie：

```text
Set-Cookie: tg_<mode>_session=<sessionToken>; HttpOnly; SameSite=Strict; Path=/; Max-Age=315360000
```

- 会话 token 为 32 字节随机值，DB 的 `web_sessions` 只保存其 SHA-256 哈希。
- 登录会话永不过期（服务端不做过期校验；浏览器可能将超长 `Max-Age` 截断到 400 天），只有主动退出或生成新 token 才会失效。
- HTTPS 或受信反代 `X-Forwarded-Proto=https` 时加 `Secure`。
- `POST /api/v1/auth/logout` 删除当前会话记录并清 Cookie，不影响其他设备会话。
- 脚本可使用 `Authorization: Bearer <token>`；该路径免 CSRF，但仍受限流和审计。
- token 轮换（`-reset-token` 或 `/api/v1/token/rotate`）清空全部会话并同步轮换 session key；`-token` 设置不同 token 时同样清空全部会话。旧会话全部失效。

### 6.3 CSRF 与限流

- `SameSite=Strict` 为主防线。
- 所有非 GET API 额外要求：
  - `Content-Type: application/json`（文件上传为 multipart）。
  - `X-Requested-With: XMLHttpRequest`。
  - `Origin` 与 `Host` 同源（存在时校验）。
- 登录失败按 IP 计数：10 分钟 10 次 -> HTTP 429，锁定 10 分钟；成功清零。
- 失败日志只记录 IP 和时间，不记录 token。
- 反向代理后只信任回环代理的 `X-Forwarded-For` 第一跳，否则所有请求会共用一个 IP。

### 6.4 响应头与权限

所有响应加：

```text
Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Cache-Control: no-store
```

- 请求体限制：JSON 1 MiB，证书上传 2 MiB。
- 远端绑定非回环地址时打印警告：管理端只有 token 一层保护，建议 Nginx/Caddy HTTPS 和来源 IP 限制。
- 本期不内置管理端 TLS。
- 私钥、token、明文密码不返回给前端（创建用户时一次性明文密码除外）。

---

## 7. 服务端管理模块

### 7.1 页面

| 路由 | 功能 |
|---|---|
| `#/overview` | 核心状态、监听地址、运行时长、用户数/在线数、总流量、速度、最近日志、健康提醒 |
| `#/clients` | 用户列表、搜索、增删改、重置流量、配额、限速、IP 限制、复制连接信息 |
| `#/certs` | 证书列表、上传、应用、删除、下载公共证书、到期提醒；自签仅测试 |
| `#/settings` | 监听/回退地址、`disable-http-check`、日志级别、保留天数、SNI、ALPN、router、token 轮换、备份 |
| `#/logs` | 实时 + 磁盘历史日志（按天文件）、级别/时间/关键字过滤、暂停、清空、下载、1 天保留提示 |

服务端 UI 同样是纯 HTML/CSS/JS ESM，无构建步骤、无 CDN；静态资源使用 `go:embed`，只允许 GET/HEAD，响应 `Cache-Control: no-store`，未登录时 `/` 返回登录页。

不提供 YAML/JSON 配置文件编辑器，不写 `.bak`。

### 7.2 客户端管理

数据模型：

```json
{
  "hash": "sha224...",
  "username": "alice",
  "quota": 107374182400,
  "download": 123456789,
  "upload": 98765432,
  "speedDown": 1048576,
  "speedUp": 524288,
  "ipCurrent": 2,
  "ipLimit": 3,
  "speedLimitDown": 0,
  "speedLimitUp": 0,
  "online": true,
  "note": ""
}
```

新增流程：

1. 校验用户名 1-64 字符且唯一（大小写不敏感）。
2. 密码为空生成 24 字符随机密码；手动密码建议 >= 8 字符。
3. `hash = SHA224(password)`；检查 `users`/`web_clients` 是否已存在。
4. 事务插入 `users(username,password,quota,download,upload)` 和 `web_clients(...)`。
5. 核心运行中调用 gRPC `SetUsers(Add)`：
   - **必须**传入非 nil 的 `SpeedLimit`（即使上下行都是 0），否则现有实现不会应用 `TrafficTotal` 和 `IpLimit`（`api/service/server.go:104-117`）。
   - 失败不回滚 DB，返回警告；下次核心启动会从 DB 加载。
6. 返回客户端对象和仅此一次的明文密码。

修改/删除/重置：

- 修改用户名/备注/配额：更新 `web_clients` 与 `users.username/quota`。
- 修改限速/IP：更新 `web_clients`，调用 `SetUsers(Modify)`；`Modify` 的 `IpLimit` 是无条件应用的（`api/service/server.go:120-133`）。
- 删除：`SetUsers(Delete)`（忽略 not found），删除 `users` 和 `web_clients`。
- 重置流量：`UPDATE users SET download=0, upload=0 WHERE password=?`，再 `SetUsers(Modify)` 传 `TrafficTotal=0`。
- 核心未运行时只写 DB，UI 标注“启动后生效”。

实时合并：

1. 从 SQLite `web_clients JOIN users` 读配额和累计流量。
2. 核心运行中调用 gRPC `ListUsers`，按 hash 建 map。
3. 合并：实时速度/IP/限速来自 gRPC；累计流量以 SQLite 为准。
4. `online` 用 `ipCurrent > 0`。为了让不限 IP 用户也能统计在线，必须修正 `memory.User.AddIP/DelIP`：**始终记录 IP**，仅在 `maxIPNum > 0` 时执行上限限制（`statistic/memory/memory.go:50-69`）。
5. 核心未运行时 `coreRunning=false`，实时字段为 0；UI 标注累计流量最多延迟一个 `check-rate`（默认 30 秒）。

### 7.3 证书管理

接口：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/certs` | 列表 + 激活证书 + 到期提醒 |
| POST | `/api/v1/certs` | 上传证书链 + 私钥 PEM |
| POST | `/api/v1/certs/self-signed` | 生成自签证书（可选、仅测试，不参与首次启动） |
| POST | `/api/v1/certs/{id}/apply` | 设为激活证书 |
| DELETE | `/api/v1/certs/{id}` | 删除；激活中拒绝 |
| GET | `/api/v1/certs/{id}/cert` | 下载公共证书，不返回私钥 |

上传校验：

- `tls.X509KeyPair(certPEM, keyPEM)` 必须成功。
- `x509.ParseCertificate` 解析叶子证书，检查 `NotBefore/NotAfter`。
- 拒绝已过期证书；到期 < 30 天警告。
- RSA >= 2048；ECDSA P-256/P-384 接受。
- `id` 使用白名单 slug + 随机后缀，避免路径穿越和 UI 注入。
- 私钥只存 SQLite，API 不返回。

应用证书：

1. 事务更新 `web_meta.active_cert_id`。
2. `server_config.sni` 为空时提示填写；可建议第一个 DNS SAN。
3. 证书使用内联 PEM，变更后必须重启核心：
   - `waiting_cert`：应用后直接启动。
   - `running`：停止并重启（短暂断连）。
4. 失败保留旧激活证书，返回错误和日志尾部。

首次启动无证书时核心状态 `waiting_cert`，管理端总览和证书页必须显著提示“导入证书”。

### 7.4 设置与运行时

- `GET /api/v1/settings` 返回 `server_config`、激活证书摘要、DB 路径、核心状态；可选返回脱敏后的核心 JSON。
- `PUT /api/v1/settings`：
  - 校验端口 1-65535、`log_level` 0-5、ALPN 非空且合法、`sni` 与证书 SAN 匹配（仅警告）、router 规则合法。
  - 事务更新 `server_config.json` 和 `updated_at`。
  - 返回“需要重启核心”；UI 提供立即重启。
  - `waiting_cert` 时保持不启动。
- `POST /api/v1/settings/reset` 重置为默认配置，不删除证书/用户，需要二次确认。
- `POST /api/v1/settings/backup` 使用 `VACUUM INTO` 备份 DB。
- `POST /api/v1/token/rotate` 轮换 token + session key。
- `POST /api/v1/runtime/start|stop|restart` 控制核心；`GET /api/v1/runtime` 返回状态。
- 总览健康提醒：无证书、证书 30 天内到期/已过期、无用户、非回环绑定、核心 `error`。

### 7.5 REST API 汇总

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/auth/login` | token 登录 |
| POST | `/api/v1/auth/logout` | 退出 |
| GET | `/api/v1/session` | 登录状态 |
| GET | `/api/v1/events` | SSE 事件流 |
| GET | `/api/v1/overview` | 总览 |
| GET | `/api/v1/runtime` | 核心状态 |
| POST | `/api/v1/runtime/start` | 启动核心 |
| POST | `/api/v1/runtime/stop` | 停止核心 |
| POST | `/api/v1/runtime/restart` | 重启核心 |
| GET | `/api/v1/clients` | 用户列表（SQLite + gRPC 合并） |
| POST | `/api/v1/clients` | 新增用户 |
| PUT | `/api/v1/clients/{hash}` | 修改用户 |
| DELETE | `/api/v1/clients/{hash}` | 删除用户 |
| POST | `/api/v1/clients/{hash}/reset` | 重置流量 |
| GET | `/api/v1/certs` | 证书列表 |
| POST | `/api/v1/certs` | 上传证书 |
| POST | `/api/v1/certs/self-signed` | 生成测试自签证书 |
| POST | `/api/v1/certs/{id}/apply` | 应用证书 |
| DELETE | `/api/v1/certs/{id}` | 删除证书 |
| GET | `/api/v1/certs/{id}/cert` | 下载公共证书 |
| GET | `/api/v1/settings` | 读取设置 |
| PUT | `/api/v1/settings` | 保存设置 |
| POST | `/api/v1/settings/reset` | 恢复默认设置 |
| POST | `/api/v1/settings/backup` | 备份数据库 |
| GET | `/api/v1/logs?since=&limit=&level=&q=&from=&to=` | 查询日志 |
| GET | `/api/v1/logs/download?...` | 下载日志文本 |
| POST | `/api/v1/logs/clear` | 清空日志 |
| POST | `/api/v1/token/rotate` | 轮换 token |

错误响应统一 `{"error":"..."}`；未登录 401，参数错误 400，业务冲突 409。

### 7.6 SSE

事件：

| 事件 | data | 触发 | 模式 |
|---|---|---|---|
| `runtime:state` | `RuntimeState` | 子进程状态变化 | server/client |
| `runtime:log` | `{lines:LogEntry[]}` | 日志批量 | server/client |
| `runtime:cleared` | `null` | 清空日志 | server/client |
| `clients:changed` | `null` | 用户 CRUD | server |
| `certs:changed` | `null` | 证书变更 | server |
| `settings:changed` | `null` | 服务端设置保存 | server |
| `profiles:changed` | `null` | 客户端 profile 变更 | client |
| `settings:changed` | `Settings` | 客户端设置保存/主题切换 | client |

格式：

```text
event: runtime:log
data: {"lines":[...]}

```

每 15 秒发送 `: ping` 心跳。SSE 依赖登录 Cookie。

---

## 8. 客户端 Web 端

### 8.1 前端资产复用

- 规范源：`desktop/frontend/`。
- 复制目标：`webui/client/assets/`，包含 `index.html`、`css/`、`js/`。
- 不修改 `desktop/frontend` 的任何 HTML/CSS/JS。
- 提供 `webui/client/assets/wails/runtime.js`，不参与同步。
- 同步工具：`webui/tools/syncfrontend`，使用 `os.CopyFS`；命令：

```bash
go run ./webui/tools/syncfrontend
```

- 测试 `webui/client/assets_sync_test.go`：逐字节比较同名文件，排除 `wails/runtime.js`；不一致时提示运行同步命令。

### 8.2 Wails Runtime Shim

```js
// webui/client/assets/wails/runtime.js
export const Call = {
  async ByName(method, ...args) {
    const res = await fetch("/api/v1/rpc", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Requested-With": "XMLHttpRequest",
      },
      body: JSON.stringify({ method, args }),
    });
    if (res.status === 401) {
      location.href = "/login";
      throw new Error("未登录");
    }
    const body = await res.json();
    if (body.error) throw new Error(body.error);
    return body.result;
  },
};

export const Events = {
  On(name, callback) { /* EventSource 订阅，返回取消函数 */ },
  OffAll() { /* 关闭 EventSource */ },
};
```

语义必须与 Wails 一致：`Events.On` 返回取消订阅函数；回调收到 `{name, data}`；`OffAll` 关闭所有订阅。

事件映射：

| 事件 | data |
|---|---|
| `runtime:state` | `RuntimeState` |
| `runtime:log` | `{lines: LogEntry[]}` |
| `runtime:cleared` | `null` |
| `profiles:changed` | `null` |
| `settings:changed` | `Settings` |

### 8.3 RPC 协议与方法

```http
POST /api/v1/rpc
Content-Type: application/json
X-Requested-With: XMLHttpRequest

{"method":"main.ProfileService.List","args":[]}
```

响应：

```json
{"result": [...]}
{"error": "配置不存在: xxx"}
```

业务错误统一 HTTP 200 + `error`，仅未登录/会话失效使用 401。

必须实现的方法：

| 服务 | 方法 |
|---|---|
| ProfileService | `List`、`Get(id)`、`Save(profile)`、`Delete(id)`、`ExportConfig(id)`、`DecodeConfig(token)`、`Duplicate(id)` |
| RuntimeService | `GetState()`、`Activate(profileId)`、`Stop()`、`Restart()`、`MeasureLatency()`、`GetLogs(limit)`、`ClearLogs()` |
| SettingsService | `Get()`、`Save(settings)`、`SetTheme(theme)` |
| UpdateService | `VersionInfo()`、`Check()`、`Install()`、`Restart()`、`OpenReleasePage()` |
| SystemService | `FrontendReady(mode)`、`GetInfo()`、`OpenDataDir()`、`OpenInstallDir()`、`OpenURL(url)` |

行为：

- Profile 的 JSON 结构与 `desktop/internal/store/models.go` 完全一致。
- 校验/渲染逻辑复制/平移 `desktop/internal/trojan/config.go`。
- 分享令牌复制/平移 `desktop/internal/share/share.go`，保持 `TGD1:` 前缀和固定 key。
- `GetLogs` 从客户端 `logs/` 磁盘目录查询；`ClearLogs` 删除日志文件并推送 `runtime:cleared`。
- `UpdateService.Check` 返回 `{currentVersion, available:false}`；`Install`/`Restart` 返回“Web 模式不支持自动更新”。
- `SystemService.OpenURL` 只允许 https，在管理端主机执行。
- `FrontendReady` no-op，可记录日志。

### 8.4 客户端数据与运行

- `profiles` 表：`id`、`name`、`config_json`（与 `ProfileConfig` 一致）、时间戳。
- `client_config` 表：单行 `Settings` JSON + `logRetentionDays`。
- `web_meta`：token/session/schema。
- 日志文件：数据库同目录 `logs/YYYY-MM-DD.log`，自动创建，默认保留 1 天。
- 激活 profile：从 `profiles` 读取，内存生成 JSON，stdin 启动子进程；不写运行配置文件。
- 本期不自动迁移 desktop 的 `profiles.json` / `settings.json`；首次启动 `profiles` 为空。desktop 的 JSON 模型只作为字段和校验参考。
- `RuntimeState`：`pid` 为子进程 PID；`binaryPath` 为当前可执行文件；`localAddr`/`serverAddr` 来自 profile。
- 自动启动：`autoStart && lastProfileId` 时，管理端启动后激活。
- 停止/重启/退出清理遵循 3.3 节。

### 8.5 登录页与静态资源

- 登录页放 `webui/client/login/`，单独 embed；token 输入 + 提交 + 错误提示；成功后跳转 `/`。
- 静态资源使用 `http.FileServer(http.FS(embedFS))`：
  - 禁止目录列表，只允许 GET/HEAD。
  - `Cache-Control: no-store`。
  - `/wails/runtime.js` 返回 `text/javascript; charset=utf-8`。
  - SPA 使用 hash 路由，不需要 catch-all；`/` 和 `/index.html` 返回 index。
  - 未登录时 `/` 返回登录页；静态 JS/CSS 始终可访问。

---

## 9. 日志子系统

### 9.1 写入链路

```text
核心 stdout/stderr
  -> 按行读取（单行最大 1 MiB，超出截断）
  -> 解析级别（复用 desktop ParseLogLine 思路）
  -> 有界队列（容量 2048，队列满丢弃，绝不阻塞核心管道）
  -> 每 200ms 或 128 条批量追加到 `<data>/<server|client>/logs/YYYY-MM-DD.log`
  -> 同时经 SSE `runtime:log` 推送
```

- 日志目录与 `trojan-go.db` 同目录，启动时自动创建 `logs/`，目录 `0700`，日志文件 `0600`。
- 每行格式：`YYYY-MM-DD HH:MM:SS.mmm [LEVEL] [source] [stream] text`（本地时间；换行替换为空格），查询时逐行解析回 `LogEntry`。
- 日志文件按本地日期归类，跨天自动写入新的一天文件。

### 9.2 保留与清理

- 服务端：`server_config.log_retention_days` 默认 1，范围 1-365。
- 客户端：`client_config.logRetentionDays` 默认 1。
- 后台设置保存后立即生效，启动时清理一次，之后每小时按当前保留天数清理：删除整天已超出保留窗口的 `YYYY-MM-DD.log` 文件。按 24 小时滚动语义，保留 1 天最多保留今昨两个文件。
- 只清理符合 `YYYY-MM-DD.log` 的文件，不影响 `daemon.log` 等其他文件。
- 管理端启动时执行 `DROP TABLE IF EXISTS logs`，自动删除旧版本 SQLite 中的 `logs` 表。

### 9.3 查询与清空

- 服务端 REST：`GET /api/v1/logs?since=&limit=&level=&q=&from=&to=`，按天文件顺序读取并逐行解析；无 `since` 返回最近 `limit` 条，有 `since` 按其后的前 `limit` 条返回，结果按 `id` 升序；`q` 为不区分大小写子串匹配。
- 响应：

```json
{
  "items": [
    {"id": 1, "ts": 1764547200000, "level": "INFO", "stream": "stdout", "source": "core", "text": "..."}
  ],
  "nextId": 1
}
```

- `GET /api/v1/logs/download?...` 返回文本附件。
- `POST /api/v1/logs/clear` 删除 `logs/` 下全部按天日志文件，UI 二次确认。
- 客户端通过 RPC `GetLogs(limit)` / `ClearLogs()` 读写自己的 `logs/` 目录。

---

## 10. 代码结构与修改点

### 10.1 新增包

```text
webui/
├── internal/
│   ├── auth/          # token、Cookie、限流、中间件
│   ├── httpx/         # JSON、错误、Body 限制、安全头
│   ├── logstore/      # logs 按天文件写入、查询、清理
│   ├── loghub/        # 环形缓冲、SSE 批量
│   ├── browser/       # 打开 URL/目录
│   └── assetsync/     # 前端同步/比较辅助
├── server/
│   ├── assets.go      # go:embed assets
│   ├── assets/        # 服务端 UI
│   ├── command.go
│   ├── app.go
│   ├── db.go
│   ├── settings.go
│   ├── certs.go
│   ├── clients.go
│   ├── core.go
│   ├── grpc.go
│   ├── logs.go
│   └── api.go
├── client/
│   ├── assets.go
│   ├── assets/        # desktop 前端副本 + wails/runtime.js
│   ├── login/
│   ├── command.go
│   ├── app.go
│   ├── db.go
│   ├── store.go
│   ├── runtime.go
│   ├── services.go
│   └── rpc.go
└── tools/
    └── syncfrontend/
```

### 10.2 现有文件修改

| 文件 | 修改 |
|---|---|
| `main.go` | `flag.Parse()` 前增加子命令预扫描 |
| `option/command.go` | 新增命令注册表 |
| `proxy/option.go` | 删除 `-config` flag 与 PROXY handler 的文件配置加载入口；保留 `-stdin-format` / `-stdin-suppress-hint` |
| `component/web.go` | 新增 build tag `web || full`，blank import server/client |
| `tunnel/tls/config.go` | 增加 `CertPEM` / `KeyPEM` 内联 PEM 字段 |
| `tunnel/tls/server.go` | `loadKeyPair` 支持内联 PEM；内联模式跳过文件热加载 |
| `statistic/memory/memory.go` | `AddIP/DelIP` 始终记录 IP；仅按 `maxIPNum` 限制 |
| `statistic/sqlite/sqlite.go` | 启用 WAL/busy_timeout；保持现有 `users` 表和 reload 语义 |
| `build.sh` / `build.cmd` | 帮助文本补充 `web` 标签 |
| `README.md` | 完成后补使用说明 |

**禁止修改**：`desktop/` 模块；`proxy/option.go` 的 stdin 行为（仅允许删除 `-config` 入口）；现有 gRPC proto。

### 10.3 TLS 内联 PEM

1. `tunnel/tls/config.go`：

```go
CertPEM string `json:"cert_pem" yaml:"cert-pem"`
KeyPEM  string `json:"key_pem" yaml:"key-pem"`
```

2. `tunnel/tls/server.go` 增加 `loadKeyPairFromPEM(certPEM, keyPEM, password string)`：
   - 密码非空时先解密 key PEM。
   - `tls.X509KeyPair` 成功后解析 leaf。
3. `NewServer`：
   - `CertPEM` 或 `KeyPEM` 非空时使用内联 PEM；
   - 否则沿用文件路径，兼容旧配置。
4. 只有文件模式启动 `checkKeyPairLoop`；内联 PEM 的 `cert_check_rate` 固定 0，证书变更通过重启核心生效。
5. 私钥只存在于子进程内存和 SQLite，不写临时文件。

### 10.4 构建标签

```go
// component/web.go
//go:build web || full

package build

import (
    _ "github.com/p4gefau1t/trojan-go/webui/client"
    _ "github.com/p4gefau1t/trojan-go/webui/server"
)
```

- `full` 默认包含 Web。
- `mini` 默认不包含；强行 `mini,web` 时服务端缺少 `api`，UI 提示“当前构建未包含 API 组件”。
- 构建命令：

```bash
CGO_ENABLED=0 go build -tags full .
CGO_ENABLED=0 go build -tags "client,web" .
CGO_ENABLED=0 go build -tags "server,web,api,sqlite" .
CGO_ENABLED=0 go test ./...
```

---

## 11. 实施顺序

| 阶段 | 内容 | 完成条件 |
|---|---|---|
| M1 | 子命令、数据目录、两端 SQLite 建表/默认值/token、登录页、静态资源、子进程 stdin 管理、logstore/loghub | `trojan-go server/client` 能启动并登录，日志落盘 |
| M2 | 客户端 Web：Wails shim、RPC、profiles/client_config、资产同步、子进程状态机 | 复用 desktop 页面完成基本客户端操作 |
| M3 | 服务端核心：内联 PEM、证书入库/应用、设置、gRPC 客户端、用户 CRUD、总览 | 上传证书后核心启动；用户流量管理可用 |
| M4 | 安全加固、日志查询/清理/保留、跨平台进程清理、构建脚本、文档 | 全部测试通过，发布 `full` 产物 |

---

## 12. 测试与验收

### 12.1 单元测试

| 包 | 必须覆盖 |
|---|---|
| `webui/internal/auth` | token 比较、持久会话、退出/轮换失效、会话 token 哈希存储、限流、401 |
| `webui/internal/logstore` | 批量写、按天文件、游标分页、级别/关键字/时间过滤、1 天清理、并发 |
| `webui/internal/loghub` | 环形缓冲、SSE 批量、清空、并发 |
| `webui/server/db` | 建表、WAL、默认值、迁移、token/session/bootstrap |
| `webui/server/settings` | 读写、校验、默认值、核心 JSON 生成 |
| `webui/server/certs` | PEM 配对、过期拒绝、激活切换、私钥不返回 |
| `webui/server/clients` | CRUD、quota=-1/0、重置、核心在线/离线 |
| `webui/server/api` | 登录、Cookie、CRUD、Body 限制、SSE、日志 |
| `webui/server/core` | stdin JSON、fake runner 状态机、`waiting_cert`、重启 |
| `webui/client/store` | profiles/settings SQLite、schema、JSON 形状 |
| `webui/client/runtime` | 启动/停止/重启、日志解析、stdin 配置 |
| `webui/client/rpc` | 方法分发、参数错误、业务错误、401 |
| `webui/client` | 前端资产一致性 |
| `tunnel/tls` | 内联 PEM、带密码私钥、文件模式兼容 |

### 12.2 集成测试

- 临时目录启动管理端（`httptest` 或 `127.0.0.1:0`），从 DB 读 token 登录并调用 API。
- 服务端首次启动：自动建 DB、默认配置、token、引导用户；无证书 -> `waiting_cert`。
- 上传测试证书并应用 -> 核心启动；gRPC 合并可用；重启后用户/证书仍在。
- 修改设置并重启；错误设置时管理端仍可用并显示日志。
- 运行产生日志 -> 重启管理端 -> 历史日志仍可查；写入过期日志 -> 清理任务删除。
- 客户端：fake 子进程测 RPC；真实子进程用不存在的服务器地址，验证状态和日志；重启后日志仍可查。
- 跨平台 CI：`windows-latest`、`ubuntu-latest`、`macos-latest` 编译 + 单元测试；E2E 可在 Linux。

### 12.3 手工验收

- [ ] 三平台首次 `trojan-go server`：建 DB、生成 token/引导密码，无配置文件/证书文件，状态 `waiting_cert`。
- [ ] 上传证书并应用，核心启动，trojan 客户端可连，UI 显示流量/速度/IP。
- [ ] 新增用户、修改配额/限速，核心在 `check-rate` 后生效。
- [ ] 证书变更后重启核心，TLS 使用新证书。
- [ ] 修改设置并重启；错误配置不杀管理端。
- [ ] 服务端日志重启后仍可查；保留期改为 1 天后旧日志被清理。
- [ ] 删除 DB 后重启，token/引导用户重新生成，证书为空。
- [ ] `trojan-go client` 首次登录，新建/导入 profile，激活，本地 SOCKS/HTTP 可用，日志持久化。
- [ ] 客户端清空日志、1 天清理生效。
- [ ] 分享令牌导出/导入与 desktop 互通。
- [ ] 停止/重启客户端，子进程不残留。
- [ ] 反向代理 HTTPS + SSE、Cookie Secure、远程绑定警告正常。
- [ ] token 轮换后旧会话失效，`-show-token`/`-reset-token` 正常。

---

## 13. 已知约束与源码锚点

- 子命令必须预扫描：`main.go:26-39`、`option/option.go:5-29`；`flag.Parse()` 不会解析子命令后的 flag。
- stdin 配置：`proxy/option.go:98-101`、`:113-143`。
- 核心会 `log.Fatal`/panic：`proxy/stack.go:19-55`、`log/golog/golog.go:386-404`、`common/error.go:28-33`；必须隔离进程。
- 服务端 SQLite 认证器：`statistic/sqlite/sqlite.go:22-88`；`quota=0` 禁用，`quota<0` 不限。
- gRPC：`api/service/server.go:27-182`；`Add` 必须带非 nil `SpeedLimit`，`Modify` 的 `IpLimit` 无条件应用。
- 在线判断：`statistic/memory/memory.go:50-69` 当前在不限 IP 时不记录 IP，必须修正。
- TLS：`tunnel/tls/config.go:24-42`、`tunnel/tls/server.go:232-277`、`:379-386`。
- desktop 是独立 module：`desktop/go.mod`；不能直接 import，必须复制适配。
- desktop 前端依赖：`desktop/frontend/js/api.js:4-39`；只需 `/wails/runtime.js` 的 `Call.ByName` 与 `Events.On/OffAll`。
- SQLite 并发：管理端与核心同时打开同一 DB；必须 WAL + `busy_timeout` + 重试。
- 日志敏感：核心会打印用户哈希（`tunnel/trojan/server.go:72`）；禁止把 token/密码/私钥写入日志。
- Windows 进程清理用 Job Object；Unix 用进程组，Linux 可加 `Pdeathsig`。
- 前端资产同步必须由测试兜底，避免 `desktop/frontend` 与 `webui/client/assets` 漂移。
