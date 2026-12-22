# Sub2API 管理面板

这是 Sub2API 管理面板的独立项目。同一二进制按角色运行：

- `center`（多站中控台）：只面向站长与运营，管理多个 Sub2API 站点、供应商、账本、批量任务与升级计划；不提供终端用户页面与接口。
- `gate`（站点代理）：部署在各站点主机上，主动连接中控台，在本机以只读库角色汇总并经官方管理接口执行写操作。
- `standalone`（单站接管）：同机启动中控台与本机 Gate 并整体接管官方面板（覆盖管理端与终端用户端全部页面），官方 Sub2API 仅监听本机回环作后端与网关。

所有官方数据写入均经站点本机 Gate 调用官方管理接口完成，严禁直接写官方数据库。

## 构建

需要 Go 1.27、Node.js 26 和 pnpm 10。从仓库根目录运行下列命令。Windows 下将 Go 输出文件命名为 `sub2api-panel.exe`。

```sh
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go build -tags panel_release -o sub2api-panel .
```

正式二进制内嵌前端。调试构建可省略 `panel_release` 标签，并通过 `PANEL_WEB_DIST` 指向静态文件。配置 `PANEL_REDIS_URL` 时，会话（由 `PANEL_SESSION_SECRET` 或默认 `PANEL_SECRET_KEY` 签名加密）与运行态协同状态持久化在 Redis（`sub2api-panel:` 键前缀 + ACL），服务重启后保持登录态；未配置 Redis 时会话仅用于受限场景（如单机测试）。站点主数据、账本、审计和运行配置统一保存在 PostgreSQL 中。

`sub2api-panel --help` 查看命令，`sub2api-panel version` 查看版本。下载对应平台与架构的发布包后，先对照发布的 `checksums.txt` 验证压缩包。面板的 `update check` 和 `update install` 使用本地 JSON 清单，其字段为 `version`、`os`、`arch` 和候选二进制的 `sha256`。安装命令需要指定现行二进制路径，恢复时使用 `update rollback --target`。更换前停止服务管理器中的面板进程，更换完成后启动。官方实例版本在「设置 → 系统信息」查看和管理。

Linux systemd 的正式版本规则、面板在线更新、首次部署与故障恢复见[面板发布与生产升级](docs/panel-release.md)。

## 开发

修改 `ent/schema/*.go` 或 `official/schema/*.go` 后，使用共享入口 `internal/entgen/cmd/entc.go` 重新生成对应代码（依赖 `go.mod` 中锁定的 `entgo.io/ent v0.14.6` 与 `toolchain go1.27.5`）：

```sh
GOTOOLCHAIN=go1.27.5 go generate ./ent
GOTOOLCHAIN=go1.27.5 go generate ./official
```

Windows PowerShell：

```powershell
$env:GOTOOLCHAIN='go1.27.5'; go generate ./ent; go generate ./official
```

`internal/entgen/cmd/entc.go` 会校验宿主 Go 主次版本是否与 `go.mod` 声明的 `toolchain go1.27.5` 一致：版本不符且未设置 `GOTOOLCHAIN=local` 时自动以 `GOTOOLCHAIN=go1.27.5` 重新执行；设置了 `GOTOOLCHAIN=local` 时直接失败。

## 同机 HTTPS 与反向代理部署

### 单站接管模式（`standalone`）

单站模式下，站点公开域名指向面板，官方 Sub2API **只监听本机回环地址**（示例 `127.0.0.1:8080`），自带前端不再对外。站点入口反向代理把官方网关路径直转本机官方，其余页面与 `/api/*` 全部转到面板（示例 `127.0.0.1:8741`）。网关路径清单依据 `Wei-Shaw/sub2api` 的 `backend/internal/server/routes/gateway.go` 核实（含 `/v1/*`、`/v1beta/*`、`/antigravity/{v1,v1beta}/*`、`/antigravity/models`、`/backend-api/codex/*` 及根路径兼容别名；`/models` 注意避免误匹配面板页面 `/model-plaza`）。

**Caddy 示例**（与 [`deploy/Caddyfile.example`](deploy/Caddyfile.example) 同步）：

```caddyfile
site.example.com {
    @internal path /internal /internal/*
    respond @internal 404

    @maintenance file {
        root /var/lib/sub2api-panel-maintenance
        try_files /active
    }
    respond @maintenance "面板更新维护中，请稍后刷新页面并重新登录。" 503

    @gateway path \
        /v1 /v1/* \
        /v1beta /v1beta/* \
        /antigravity/v1 /antigravity/v1/* \
        /antigravity/v1beta /antigravity/v1beta/* \
        /antigravity/models \
        /backend-api/codex /backend-api/codex/* \
        /responses /responses/* \
        /alpha/search \
        /models /models/* \
        /messages/count_tokens \
        /chat/completions \
        /embeddings \
        /images/generations /images/generations/async \
        /images/edits /images/edits/async \
        /images/tasks/* \
        /videos /videos/* \
        /tts /stt \
        /custom-voices /custom-voices/* \
        /realtime \
        /web_search /x_search \
        /api/event_logging/batch \
        /api/v1/mcp /api/v1/mcp/* \
        /.well-known/oauth-protected-resource /.well-known/oauth-protected-resource/* \
        /.well-known/oauth-authorization-server \
        /api/v1/plugin-ui/* \
        /setup/status
    reverse_proxy @gateway 127.0.0.1:8080 {
        flush_interval -1
    }

    reverse_proxy 127.0.0.1:8741 {
        flush_interval -1
    }
}
```

**Nginx 示例**：

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl http2;
    server_name site.example.com;

    # ssl_certificate / ssl_certificate_key 按实际证书路径配置

    location = /internal { return 404; }
    location ^~ /internal/ { return 404; }

    # 网关路径直达本机官方 Sub2API（仅监听回环）
    location ~ ^/(v1|v1beta|antigravity/(v1|v1beta)|backend-api/codex|responses|videos|custom-voices)(/|$) {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_buffering off;
        proxy_read_timeout 600s;
    }

    location ~ ^/(antigravity/models|alpha/search|messages/count_tokens|chat/completions|embeddings|images/(generations(/async)?|edits(/async)?|tasks/.+)|tts|stt|realtime|web_search|x_search|api/event_logging/batch|setup/status)$ {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_buffering off;
        proxy_read_timeout 600s;
    }

    # 精确匹配 /models 与 /models/*，避免误拦截面板 /model-plaza
    location = /models { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1; proxy_set_header Host $host; }
    location ^~ /models/ { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1; proxy_set_header Host $host; }

    # 官方 MCP 协议与 OAuth 发现端点直达本机官方 Sub2API，不经过面板
    location = /api/v1/mcp {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_read_timeout 600s;
    }
    location ^~ /api/v1/mcp/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_read_timeout 600s;
    }
    location = /.well-known/oauth-protected-resource { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1; proxy_set_header Host $host; }
    location ^~ /.well-known/oauth-protected-resource/ { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1; proxy_set_header Host $host; }
    location = /.well-known/oauth-authorization-server { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1; proxy_set_header Host $host; }

    # 网关插件隔离 UI 静态资源直达本机官方 Sub2API
    location ^~ /api/v1/plugin-ui/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
    }

    # 其余页面与 /api/* 全部交给面板（SSE 需关闭缓冲）
    location / {
        proxy_pass http://127.0.0.1:8741;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_buffering off;
        proxy_read_timeout 300s;
    }
}
```

### 多站中控台模式（`center`）

`center` 使用独立 HTTPS 域名，仅将面板域名转发到中控台回环监听地址；各 Sub2API 站点保留原有入口，通过本机 `gate` 主动连入中控台。

| 环境变量 | 角色 | 示例或说明 |
|---|---|---|
| `PANEL_ROLE` | `center` / `standalone` | systemd 单元必填。`sub2api-panel-serve.service` 启动时传入的子命令，取值为 `standalone` 或 `center` |
| `PANEL_DATABASE_URL` | `center` / `standalone` / `migrate` | PostgreSQL 连接串；`migrate` 使用管理角色，运行进程使用受限角色 |
| `PANEL_ADDR` | `center` / `standalone` | 回环监听地址，如 `127.0.0.1:8741` |
| `PANEL_ORIGIN` | `center` / `standalone` | 浏览器访问源：`standalone` 为站点域名（如 `https://site.example.com`），`center` 为中控台域名 |
| `PANEL_OFFICIAL_ORIGIN` | `center` / `standalone` | `standalone` 为本机官方回环地址（如 `http://127.0.0.1:8080`）；`center` 为外部 HTTPS 地址 |
| `PANEL_SECRET_KEY` | `center` / `standalone` | 至少 32 字符随机主密钥，可用 `openssl rand -hex 32` 生成；用于加密 TOTP 密钥、Gate 指令与配对密钥、上游余额配置、计算账本 HMAC 指纹，并在未设 `PANEL_SESSION_SECRET` 时作为会话加密/签名密钥 |
| `PANEL_SESSION_SECRET` | `center` / `standalone` | 可选。会话加密/签名密钥（至少 32 字符） |
| `PANEL_REDIS_URL` | `center` / `standalone` | 可选。Redis 连接串（配合 `sub2api-panel:` 键前缀与 ACL），承载会话、挑战、限流、租约锁与 SSE Pub/Sub |
| `PANEL_WEB_DIST` | `center` / `standalone` | 调试构建的外置前端目录，例如 `/opt/sub2api-panel/web/dist` |
| `PANEL_DATA_DIR` | `center` / `standalone` | 内置模块配置（`managed/*.toml`）与本机 Gate 数据目录（默认 `./data`） |
| `GATE_DATA_DIR` | `gate` / `standalone` | Gate 配置、设备私钥与本地管理密钥目录（`standalone` 默认 `$PANEL_DATA_DIR/gate`） |
| `PANEL_USAGE_TIMEZONE` | `center` / `standalone` | 用量日期与趋势使用的 IANA 时区，默认 `Asia/Shanghai` |
| `PANEL_UPDATE_SOCKET` | `center` / `standalone` | 可选。独立更新执行器 UNIX socket 路径，例如 `/run/sub2api-panel-updater.sock` |

```sh
./sub2api-panel migrate
# 单站接管
./sub2api-panel standalone
# 或多站中控台（各站点主机另行运行 ./sub2api-panel gate）
./sub2api-panel center
```

站点管理密钥只保存在站点本机的 Gate 配置中，不上传中控台、不离开站点主机。单站模式下直接使用官方站点账号登录（管理员进入管理端、普通用户进入用户端）；多站模式下使用中控台操作者账号，已开启 TOTP 的账号执行敏感写操作时需完成二次验证。

## 发码和核对

注册邀请码在官方开启邀请码注册后可用，每张有效 7 天。余额码每张有效 30 天。用户获得邀请码张数后可以发邀请码，获得余额码预算和允许面额后可以发余额码。额度独立于用户账户余额。面板将余额按美分预扣，官方确定拒绝时退回。撤权会清除旧授权下尚可使用的额度。

遇到结果待核对时，主管理员从发码记录和官方服务器日志对照请求编号，确认创建结果后填入官方码 ID，或确认未生成后释放预扣。发码页面只在生成成功时展示码本身。面板和发码进程均输出 JSON 日志，响应的 `X-Request-ID` 将面板、发码审计和官方请求关联起来。

## 验证

从仓库根目录运行 `go test ./...`。所有 PostgreSQL 集成测试统一经 `internal/platform/pgtest` 获取 `PANEL_TEST_DATABASE_URL` 并创建随机临时 schema（测完自动 `DROP SCHEMA CASCADE`；若 URL 已带 `search_path` 则原样使用），覆盖迁移升级、会话持久化、Gate 指令加密、用量汇总、权限、站点调用与账号管理。**收口验收必须携带 `PANEL_CHECK_ENT=1` 与 `PANEL_REQUIRE_DB_TESTS=1`**：`PANEL_CHECK_ENT=1` 同时启用 `./ent` 的 `TestEntGenerateConsistency` 与 `./official` 的 `TestOfficialGenerateConsistency`（在临时目录重新执行 `internal/entgen/cmd/entc.go` 并分别与仓库 `ent/`、`official/` 逐文件对比，日常 `go test ./...` 跳过以节省时间与内存）；当缺少 `PANEL_TEST_DATABASE_URL` 时，所有 PG 集成测试都会直接失败而不是静默跳过：

```sh
GOMEMLIMIT=8GiB PANEL_CHECK_ENT=1 PANEL_REQUIRE_DB_TESTS=1 PANEL_TEST_DATABASE_URL='postgres://panel:panel-dev-only@127.0.0.1:28743/sub2api_panel_dev?sslmode=disable' go test -count=1 -p 2 ./...
```

上线前以选定的官方版本复验登录、TOTP、发码、注册、兑换和测活。官方开启人机验证的部署还需使用目标域名验证其配置的服务商。

可用一次性的官方测试实例运行 `go test -run '^TestOfficialCompatibility$' -v`。通过 `PANEL_TEST_OFFICIAL` 指定 API 源地址，通过 `PANEL_TEST_ADMIN_FILE` 指定仅供测试的 `{ "email": "…", "password": "…" }` 文件。使用尚未完成官方管理员确认、尚未启用 TOTP 的测试账号。此用例会提交官方确认、启用 TOTP、修改注册配置，并创建测试用户、管理密钥和账号。

### 新版面板入口

- 管理员在「站点公告」创建、投放和归档公告，在「卡密与优惠」统一管理发码、兑换码与注册优惠码并核对使用记录。
- 「上游账号」支持全量 12 平台与 6 种账号类型（含 Bedrock、Service Account、OAuth、Cookie 授权、直填 Token）、结构化防封控量与模型映射、账号配置导入、脱敏导出与 CRS 同步。
- 「调度分组」与「用户」提供独立多页签工作舱：分组覆盖路由兜底链、渠道模型定价、复合路由、专属倍率与统计；用户覆盖角色授权、API Key 代管、订阅批量分配、余额流水与自定义用户扩展属性。
- 「支付订单」向管理员提供订单筛选、详情、取消、入账重试和退款状态操作。退款使用官方配置的支付服务商。
- 「备份与恢复」使用可视化周期选择器管理官方数据库的对象存储、定时计划、月度归档、备份记录和下载。启用官方敏感操作二次验证时，保存对象存储、创建备份、获取下载链接和恢复需要验证器。恢复还需当前管理员密码。
- 「插件生态」管理编译期内置模块，并在官方网关开启插件管理时提供官方插件的安装、配置、启停、测试和卸载。官方网关配置编辑使用插件所需的完整 JSON。
- 「渠道健康」整合智能巡检 60 格脉搏矩阵与官方主动渠道监控规则。管理员可创建、编辑和删除主动监控规则，按检查模式提供探测端点或关联账号。

## Windows 本地预览

构建前端后，从仓库根目录运行下列命令。预览固定监听 `127.0.0.1:28741`，不会自动切换端口。测试夹具使用模拟上游、进程内真实 Gate（走 `internal/gate` 认证、心跳、长轮询与 `sitecall` 执行器路径，不新开端口）、`PANEL_TEST_DATABASE_URL` 指定的 PostgreSQL，以及可选的 `PANEL_TEST_REDIS_URL` 指定的 Redis（搭配 `deploy/test-redis.acl`，开发期常驻容器设为 `restart: no` 按需启停）。预览站点中 `site-caowo`、`site-hk-01`、`site-sg-02` 自动在线，`site-jp-03`（`0.2.19`，最旧版本）故意不启动 Gate 以验证离线态。预览账号为 `admin@example.test`（站长）、`ops@example.test`（全站运营）、`ops-site@example.test`（单站运营，仅授权 `site-caowo`）和 `viewer@example.test`（全站只读），测试密码均为 `fixture-password`（定义见 `internal/testkit/preview_fleet_seed.go`），均默认未开启 TOTP（免验证码登录）。

```powershell
$env:PANEL_TEST_BROWSER_ADDR = '127.0.0.1:28741'
# 示例：复用本机 dev 容器时同步传入 PostgreSQL 与 Redis（ACL 见 deploy/test-redis.acl）
# $env:PANEL_TEST_DATABASE_URL = 'postgres://panel:panel-dev-only@127.0.0.1:28743/sub2api_panel_dev?sslmode=disable'
# $env:PANEL_TEST_REDIS_URL = 'redis://panel:panel-dev-only@127.0.0.1:28744/0'
go test -run '^TestBrowserFixture$' -v -timeout 0
```

### 单站接管预览模式

设置 `PANEL_PREVIEW_MODE=standalone` 后，同一固定入口 `http://127.0.0.1:28741/` 会以 `standalone` 角色启动（默认仍为 `center` 多站中控台），由内置模拟上游提供官方接口（含公开设置、认证、TOTP、24 条用户接口、`/v1/usage`、模型广场与可用渠道）并只启动单站 `site-caowo` 的进程内 Gate。

预置官方账号（密码均为 `fixture-password`）：

- `admin@example.test`：官方管理员（已开启 TOTP，验证码 `123456`）
- `user@example.test`：普通用户（未开启 TOTP，免验证码登录）

```powershell
$env:PANEL_TEST_BROWSER_ADDR = '127.0.0.1:28741'
$env:PANEL_PREVIEW_MODE = 'standalone'
$env:PANEL_TEST_DATABASE_URL = 'postgres://panel:panel-dev-only@127.0.0.1:28743/sub2api_panel_dev?sslmode=disable'
# 可选：搭配 Redis 与 Vite 热更新
# $env:PANEL_TEST_REDIS_URL = 'redis://panel:panel-dev-only@127.0.0.1:28744/0'
# $env:PANEL_TEST_BROWSER_VITE = 'local'
go test -run '^TestBrowserFixture$' -v -timeout 0
```

### 接入真实快照上游（`PANEL_PREVIEW_UPSTREAM=snapshot`）

在已按下方「真实快照环境」启动本地 Sub2API `0.2.30` 快照后，设置 `PANEL_PREVIEW_UPSTREAM=snapshot`（默认 `mock`）即可让预览夹具的进程内真实 Gate 改连本地快照（官方 HTTP `127.0.0.1:28747`、只读库 `127.0.0.1:28745` 角色 `panel_official_ro`、管理密钥来自 `deploy/dev-snapshot/.runtime/admin-api-key.txt`）。缺 runtime 文件、缺 `SNAPSHOT_RO_PASSWORD` 或无法连接快照服务时直接失败退出，不会静默回落到模拟上游。快照模式自动使用独立的临时 PostgreSQL schema（退出即清理），不污染开发库 `public` 中默认 mock 数据。

- `center` + `snapshot`：保留模拟站点，同时新增 `site-snapshot` 在线接入真实快照数据。
- `standalone` + `snapshot`：整站接管快照实例，用户端白名单代理到 `http://127.0.0.1:28747`，可用快照用户邮箱与本地测试密码登录。

```powershell
$env:PANEL_TEST_BROWSER_ADDR = '127.0.0.1:28741'
$env:PANEL_PREVIEW_UPSTREAM = 'snapshot'
# center 或 standalone：
$env:PANEL_PREVIEW_MODE = 'center'
$env:PANEL_TEST_DATABASE_URL = 'postgres://panel:panel-dev-only@127.0.0.1:28743/sub2api_panel_dev?sslmode=disable'
# 可选：显式指定 runtime 目录（默认 deploy/dev-snapshot/.runtime）
# $env:PANEL_PREVIEW_SNAPSHOT_DIR = 'C:\develop\sub2api-panel\deploy\dev-snapshot\.runtime'
go test -run '^TestBrowserFixture$' -v -timeout 0
```

验收面板更新交互时，可为同一预览夹具设置 `PANEL_TEST_BROWSER_UPDATE=1`，以模拟发布、TOTP 提交和任务结果。

开发面板页面时，在宿主机用 `pnpm --dir web dev` 启动 Vite，再给同一个预览夹具设置 `PANEL_TEST_BROWSER_VITE=local`。在 Docker 里的夹具用 `PANEL_TEST_BROWSER_VITE=docker`。仍从 `http://127.0.0.1:28741` 打开面板。夹具转发前端模块和热更新连接，Vite 固定监听宿主机的 `127.0.0.1:28742`。Vite 停止后，重新加载页面即可使用已构建的前端。独立的验证码页面使用构建产物。

可将 `PANEL_TEST_BROWSER_USAGE_FILE` 指向本机脱敏 JSON，用它替换预览用量。文件是最大 32 MiB 的记录数组，每条包含 `id`、`user_id`（1–11 对应测试账号）、`api_key_id`（从 1000 起）、`created_at`（RFC 3339）、`model`、`input_tokens`、`output_tokens`、`cache_read_tokens`、`cache_creation_tokens` 和 `actual_cost`。样本包含的额外测试账号会出现在登录选项中。预览按记录的原始日期查询，可通过自定义区间查看历史样本。

可将 `PANEL_TEST_BROWSER_CATALOG_FILE` 指向脱敏管理样本 JSON。其数组字段为 `keys`、`groups`、`accounts`、`codes`、`announcements`，条目只接收 `status`、`platform`、`type`、`rate`、`priority` 和 `value`。预览生成本地名称和标识。两个样本文件均放在仓库之外。

## 真实快照环境

`deploy/dev-snapshot/` 提供一套可重建、断网、凭证已清洗的官方 Sub2API `0.2.30` 本地实例，用于面板 Gate 与预览针对真实数据量级的复测。

### 固定端口（仅绑定 `127.0.0.1`）

| 端口 | 服务 | 说明 |
| --- | --- | --- |
| `28745` | PostgreSQL 18 | 快照库容器（`sub2api-snapshot-pg`），供 Gate 只读直连 |
| `28746` | Redis 8 | 独立快照 Redis（`sub2api-snapshot-redis`），禁止复用 `28744` |
| `28747` | Sub2API 0.2.30 HTTP | 经转发容器 `sub2api-snapshot-proxy` 暴露；官方应用容器仅接入 `internal: true` 网络，无任何出网路由 |

所有容器均设置 `restart: "no"`。

### 重建与启停

快照文件与测试密码均通过环境变量传入，不得放入仓库。重建脚本严格保证「删卷 → 仅启 PG/Redis → `psql 18` 导入 → `sanitize.sql` 清洗 → 零敏感值校验 → 启动官方应用与转发容器」顺序：

```bash
export SNAPSHOT_FILE="/path/to/sub2api_snapshot.sql.gz"
export SNAPSHOT_ADMIN_PASSWORD="your-local-test-password"
bash deploy/dev-snapshot/restore.sh
```

启停已有环境（不再重新导入）：

```bash
docker compose -f deploy/dev-snapshot/compose.yaml --env-file deploy/dev-snapshot/.runtime/snapshot.env stop
docker compose -f deploy/dev-snapshot/compose.yaml --env-file deploy/dev-snapshot/.runtime/snapshot.env start
docker compose -f deploy/dev-snapshot/compose.yaml --env-file deploy/dev-snapshot/.runtime/snapshot.env down -v   # 清理容器与数据卷
```

数据库、Redis 与只读角色（`panel_official_ro`）口令首次重建时随机生成并保存在已忽略的 `deploy/dev-snapshot/.runtime/snapshot.env`。清洗与零敏感值校验通过后，脚本通过 `deploy/dev-snapshot/grants-ro.sql` 启用 `panel_official_ro` 登录并仅授予 `official/schema/*.go` 对应的 11 张表 `SELECT` 权限（同时启用 `default_transaction_read_only = on`）。默认会在启动后通过官方 `POST /api/v1/admin/settings/admin-api-keys` 创建一个全权限本地 scoped Admin API Key（`0.2.30` 已停用旧版 `admin-api-key/regenerate`），写入已忽略的 `deploy/dev-snapshot/.runtime/admin-api-key.txt`（设 `SNAPSHOT_GENERATE_KEY=0` 可跳过）。

### 生产 Gate 只读库配置与授权

正式 `gate` 与 `standalone` 角色启动时会通过统一装配逻辑接入官方只读库采集器（`usage_logs`、`users`、`api_keys`、`accounts`、`groups`、`redeem_codes`、`promo_code_usages`、`payment_orders` 等）。

1. **授权只读角色**（在官方 Sub2API 库上执行，口令通过环境变量传入，禁止写进仓库）：

   ```bash
   RO_ROLE=panel_official_ro RO_PASSWORD='***' \
     psql -v ON_ERROR_STOP=1 -h 127.0.0.1 -U sub2api -d sub2api -f deploy/official-grants-ro.sql
   ```

   `deploy/official-grants-ro.sql` 与 `deploy/dev-snapshot/grants-ro.sql` 由 `official/grants_guard_test.go` 机械门禁锁死，仅授予 `official/schema/*.go` 映射表的 `SELECT` 权限并强制 `default_transaction_read_only = on`。面板自身中心库的角色授权脚本仍为 `deploy/postgres-grants.sql`。

2. **配置只读库 DSN**（优先级：环境变量 > 本机 0600 文件 > `agent.json` 字段）：
   - 环境变量：`GATE_OFFICIAL_DATABASE_URL` 或 `GATE_OFFICIAL_DATABASE_URL_FILE`
   - `agent.json`：`official_database_url_file`（推荐，Linux/macOS 须为 `0600`/`0400`）或 `official_database_url`
   - 官方本机地址：`GATE_SITE_OFFICIAL_URL` / `site_official_url`（用于 `VersionResolver` 优先读取 `/api/v1/settings/public`，启动时先做版本兼容检查；不兼容则拒绝采集并在心跳上报原因）。
   - 若未配置只读库，管理通道照常运行，心跳会上报 `collector_state="unconfigured"`，并在站点详情页显示「未配置读库」。

3. **管理接口与宿主部署探测配置**（由 `gateexec.AttachLocalServices` 统一装配，`gate`、`standalone` 与预览夹具共用同一入口）：
   - 官方管理密钥文件：`GATE_SITE_ADMIN_KEY_FILE` 或 `agent.json` 的 `site_admin_key_file`（Linux/macOS 须为 `0600`/`0400`；管理密钥只留在本机，绝不上传中心）。
   - 官方本机地址：`GATE_SITE_OFFICIAL_URL` / `GATE_SITE_OFFICIAL_PORT`（默认 `http://127.0.0.1:8080`，仅允许回环地址）。
   - 可选部署探测路径（用于 `site.upgrade` / `site.rollback` 识别部署方式）：
     - `GATE_SITE_ONEPANEL_DB` / `site_onepanel_db`
     - `GATE_SITE_ONEPANEL_APPS_DIR` / `site_onepanel_apps_dir`
     - `GATE_SITE_COMPOSE_DIRS` / `site_compose_dirs`（环境变量用逗号分隔）
     - `GATE_SITE_SYSTEMD_UNITS` / `site_systemd_units`（环境变量用逗号分隔）
   - 能力缺失上报：若未配置官方地址或管理密钥，或当前宿主未注入 `UpgradeRunner`（当前版本尚未内置默认宿主备份/升级/回滚执行器）以及未实现的 `patrol.run` / `gate.uninstall`，对应指令会明确返回 `capability_unavailable` 受控错误码，并在心跳的 `missing_capabilities` 字段中上报，不静默、不 panic。
   - 升级与数据库回滚：数据库备份使用 `pg_dump -Fc --no-owner`（保留对象级 ACL）；数据库回滚分两步执行，`restore_db` 使用 `pg_restore --clean --if-exists --single-transaction --no-owner --no-acl --exit-on-error`，随后 `restore_acl` 从 `pg_restore -l` 清单中仅筛出对象 `ACL` 条目（排除 `DEFAULT ACL`）并用 `pg_restore -L <list> --single-transaction --no-owner --exit-on-error` 恢复。Compose 模式下清单生成与清理均在 PostgreSQL 容器内完成，不向宿主机落临时文件。若 `restore_acl` 失败，结果标记为 `acl_restore_failed` 并在心跳 `missing_capabilities` 上报 `upgrade_reason:acl_restore_failed`，需在站点库重跑 `deploy/official-grants-ro.sql`。
   - 回滚超时上限由中心在 `site.upgrade` / `site.rollback` 指令 payload 中通过 `max_db_rollback_timeout_sec` 统一下发（缺省或非正值将被 Gate 以 `invalid_input` 拒绝）；Gate 本机环境变量 `GATE_UPGRADE_MAX_ROLLBACK_TIMEOUT` 仅可调低该上限，无法高于中心下发值。

### 清洗清单

`deploy/dev-snapshot/sanitize.sql` 在官方应用首次启动前于单事务内执行：

- 清空表：`identity_adoption_decisions`、`auth_identity_channels`、`auth_identities`、`pending_auth_sessions`、`mcp_oauth_codes`、`mcp_oauth_credentials`、`mcp_oauth_grants`、`passkey_credentials`、`passkey_user_handles`、`payment_provider_instances`、`security_secrets`、`scoped_admin_api_keys`、`auth_cache_invalidation_outbox`、`idempotency_records`。
- `users`：密码统一改为 `SNAPSHOT_ADMIN_PASSWORD` 的 bcrypt（cost 10）哈希；清空并关闭 TOTP；关闭余额通知与额外邮箱。保留邮箱字段（环境已断网且 SMTP 已关闭）。
- `accounts`：`credentials` 中的凭证、令牌、客户端标识、邮箱与 `base_url`/`api_base_urls` 全部替换为 `SAN_*` 假值或空对象；`extra` 中邮箱、`crs_account_id` 替换并关闭自动重置与上游计费探测/同步开关；`schedulable=false`、`auto_pause_on_expired=false`。
- `proxies`：清空/替换账号密码并设为 `disabled`。
- `api_keys`、`deleted_api_key_audits`、`redeem_codes`、`promo_codes`：替换为唯一随机假值（`sk-san-*`、`SAN_DELKEY_*`、`SAN-*`、`SANP-*`），保留状态、面值与时间戳。
- `channel_monitors`、`channel_monitor_request_templates`、`sub2api_plugin_installations`、`gemini_cached_contents`、`scheduled_test_plans`、`ops_alert_rules`：密钥/请求头/令牌替换或清空并关闭启用开关。
- `payment_orders`、`audit_logs`、`ops_error_logs`：替换外部支付链接/二维码/快照、脱敏 `request_body` 与错误详情中的 `sk-*` / `Bearer *` 片段。
- `settings`：关闭支付、SMTP、Turnstile/验证码、第三方 OAuth/SSO、邮件通知、渠道监控与自动同步开关；清空对应密钥/地址/收件人；关闭 `ops_email_notification_config`、`web_search_emulation_config`、`upstream_billing_probe_settings`；删除 `notification_email_locale:email:*` 与旧 `admin_api_key`；将 `frontend_url`、`api_base_url` 指向 `http://127.0.0.1:28747`。

### 红线

- 真实快照文件、未脱敏导出、生成的 `config.yaml` / `admin-api-key.txt`、真实用户邮箱、Key、令牌与截图**严禁进入仓库、工作树、夹具、提交记录或报告正文**。
- 禁止复用或写入 `28744` 等其他已有开发容器（`sub2api-panel-dev-*`、`go-admin-*`、`kamal-*`）。

## 上游版本与源码来源

当前 API 基线为官方 `v0.2.30`（读库与接口兼容 `v0.2.22` 至 `v0.2.30`）。接口、权限和升级复验项见 [Sub2API 兼容性调查](docs/sub2api-compatibility.md)。

本仓库以原 `panel/` 工作树为初始快照，起点是面板提交 `b3d4879b1`，同时迁入其后的用量与界面改版。根目录保留原 Sub2API 工作树的 LGPL-3.0 许可证。从 Weir 复用的 UI 组件保留 [CodedThemes MIT 声明](web/src/ui/LICENSE)。 [官方 Sub2API](https://github.com/Wei-Shaw/sub2api)
