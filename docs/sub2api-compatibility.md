# Sub2API v0.2.30 兼容性调查

源码基线为正式版 `v0.2.30`，对应提交 `bbdd6de93857a7c3c1a678488f9a963ba4406896`（支持范围 `v0.2.22` 至 `v0.2.30`；相比 `v0.2.23` 共 724 次提交，仅新增一条迁移 `243_ollama_cloud_channel_monitor_provider.sql`，最高迁移编号仍为 `252_*`）。多站模式（`center`）通过独立中控台与各站点本机 `gate` 管理多台实例；单站模式（`standalone`）由面板在同一域名整体接管官方面板，官方实例仅监听本机回环并继续负责用户身份、账户余额、订阅、Key、计费记录和上游调度。 [官方版本](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.30)

## 面板依赖的官方接口

以下管理和用户端点均位于 `/api/v1`。普通用户与子管理员使用自己的官方账号。子管理员的发码授权和额度存于面板的 PostgreSQL，主管理操作使用操作者自己的官方管理员会话。管理员首次登录后在新版工作区阅读官方承诺，并通过 `GET /admin/compliance` 和 `POST /admin/compliance/accept` 完成确认。

| 操作 | 官方接口与边界 |
|---|---|
| 登录与认证 | 认证模块负责中控台会话；开通和补充发码额度使用 `/user/totp/step-up`。面板后端密封官方令牌，浏览器不存明文凭据。 |
| 管理员代管密钥 | 管理员查看用户名下密钥时显示掩码，可经官方接口改绑分组。`center` 不提供终端用户个人 Key 管理；`standalone` 通过同源白名单代理 `/api/user/keys*` 接管。 |
| 公告、优惠码与返利管理 | 管理员通过 `/admin/announcements` 管理公告、通过 `/admin/promo-codes` 管理注册优惠码（列表仅展示掩码，创建后提供一次复制）、通过 `/admin/affiliates` 管理推广返利。`center` 不提供终端用户公告/兑换/返利页面；`standalone` 通过用户白名单接口按官方开关接管。 |
| 渠道监控 | 管理员通过 `/channels/status` 查看智能巡检与渠道监控，并通过 `/admin/channel-monitors` 新增、编辑、删除主动监控规则。`standalone` 按官方开关提供模型广场与可用渠道页面。 |
| 操作审计和风控 | `/admin/audit-logs` 提供筛选、摘要详情和 TOTP 清空。`/admin/risk-control` 提供审核引擎和模式、拦截反馈、记录保留、分页记录及解封。面板响应剥离请求体、原始提示词和原始错误。 |
| 账号配置与计费探测 | `/admin/accounts/data` 用于账号配置导入和导出。面板剥离导出凭据及可能包含代理认证的标识。CRS 同步调用 `/admin/accounts/sync/crs` 的预览和确认接口。兼容 Sub2API 的余额查询使用 `/v1/usage`，Token 计费倍率使用 `/v1/sub2api/billing`。 |
| 支付订单管理 | 管理员在 `/admin/orders` 筛选和查看订单。取消、重试入账、发起退款和查询退款状态走官方 `/admin/payment/orders`。官方校验订单状态及支付实例的退款能力。`center` 不提供终端用户购买页。 |
| 备份与恢复 | 管理员在 `/admin/backups` 管理官方数据库备份。启用官方敏感操作二次验证时，创建、下载、恢复及保存对象存储沿用官方二次验证，恢复还校验管理员密码。备份文件下载使用官方按需生成的短期链接。 |
| 内置模块与官方网关插件 | 面板只保留编译期内置模块（`internal/pluginrt`，配置保存在 `PANEL_DATA_DIR/managed/*.toml`），不提供外部插件市场。官方网关开启插件管理时，管理员通过 `/admin/plugins` 管理官方插件状态与脱敏配置（保存时服务端合并未改动的密钥）。 |
| 发码与官方卡密池 | 所有站点写操作均由目标站点本机 `gate` 使用站点管理密钥调用官方 `/admin/redeem-codes/generate`（带 `Idempotency-Key`）与 `/admin/redeem-codes`（历史卡密在面板侧强制掩码，明文仅创建响应展示一次）。中控台仅维护发码额度账本，不保存站点管理密钥明文。 |
| 实时运维与排障 (Ops) | 管理员通过 `/admin/ops/*` 与 `/admin/dashboard/*` 读取实时并发、账号可用性、吞吐/错误趋势、请求追踪、分层错误诊断（剥离原始错误载荷）以及告警规则、静默和通知阈值设置；实时并发经面板 5 秒共享采样签名 SSE 下发。 |
| 渠道、分组与上游号池 | 管理员通过 `/admin/groups`（含 `/capacity-summary`、`/composite-routes`、`/rate-multipliers`）、`/admin/channels`、`/admin/accounts` 和 `/admin/proxies` 协同管理分组调价、复合路由、上游账号与代理节点。各平台 OAuth 授权码交换与凭据落库在 `serve` 进程内闭环完成，上游令牌不经手浏览器。 |
| 用户、订阅与全站用量 | 管理员通过 `/admin/users`（含余额调整与流水、名下 Key 改绑）、`/admin/subscriptions`（单人/批量分配、续期、重置、撤销）与 `/admin/usage`（支持全站汇总及按用户、分组、账号、Key、模型组合下钻）完成运营管理。 |

[认证路由](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/server/routes/auth.go) · [用户路由](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/server/routes/user.go) · [管理路由](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/server/routes/admin.go) · [发码处理](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/handler/admin/redeem_handler.go#L131) · [注册事务](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/service/auth_service.go#L1302)

## 发码密钥

`v0.2.30` 支持细粒度管理密钥，但权限目录仍没有 `POST /admin/redeem-codes/generate`。站点本机 `gate` 需在本地配置具备发码权限的管理密钥，中控台不持有、不转发该密钥明文。官方权限目录将来加入发码后，可复验只发码密钥并替换。 [权限目录](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/pkg/adminaccess/catalog.go) · [管理密钥校验](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/server/middleware/admin_auth.go#L258)

`v0.2.30` 已不能新建旧式全局密钥，只能经 `POST /admin/settings/admin-api-keys` 创建带权限的密钥，且权限目录里不包含 redeem generate；旧版全局密钥仅能重新生成或删除已有记录。轮换某站点的本机管理密钥时，先签发新密钥，再更新该站点主机 `gate` 配置并重启 `gate`，验证发码与查询成功后再吊销旧密钥。 [官方旧版密钥处理](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/handler/admin/setting_handler_runtime.go)

## 版本识别与支持范围

- Gate 优先读取本机官方 `GET /api/v1/settings/public` 返回的 `version` 作为权威版本（来源标记 `public_settings`），并通过单槽位有界内存缓存避免重复请求（默认 5 分钟 TTL，空闲零写入）。
- 由于 `v0.2.23` 至 `v0.2.30` 的最高迁移前缀同为 `252_*`，仅在公开设置不可读时才回退至 `schema_migrations` 前缀推断，并标记来源为 `migrations_inferred`（短 TTL 30 秒），前端站点列表与详情页显式显示「推断」标识。
- 当前支持与升级计划目标版本校验范围统一为 `v0.2.22` 至 `v0.2.30`，低于 `0.2.22` 或高于 `0.2.30` 一律拒绝。

## step-up 二次验证边界

- `v0.2.30` 默认关闭 step-up（已修复解析 Bug，提交 `e5cd8ff`）。开启后，使用 `admin_api_key` 调用敏感接口会返回 `403 STEP_UP_ADMIN_API_KEY_FORBIDDEN`。
- 受影响的接口：数据导出、备份、S3 对象存储配置、插件管理、创建管理员与给用户提权、切换 `step_up` 开关。
- `/admin/settings/admin-api-key*` 始终拒绝 `admin_api_key`，返回 `403 FORBIDDEN`。

## v0.2.30 新增项与数据语义

### 新增可选字段与接口

- 账号创建/更新：`upstream_billing_group_sync_enabled`（`*bool`）；新增 `POST /admin/accounts/upstream-billing-probe/group-preview` 用于保存前或已保存账号预览上游分组名称与备注。
- 风控配置：`PUT /admin/risk-control/config` 新增 `excluded_account_ids`（`*[]int64`）；新增 `GET /admin/risk-control/accounts/search`（支持 `search`、`all_groups`、`group_ids`、`limit`）。
- 代理列表响应新增 `latency_checked_at`，前端展示「检测于」相对时间。
- 渠道监控 provider 新增 `ollama_cloud`。
- `PUT /admin/payment/config` 放行 `recharge_bonus_tiers`（`min_amount_micros` → 官方 `min_amount`，`bonus_percent` 整数 0–1000 且 `discount` 模式下 `< 100`）、`recharge_bonus_mode`（`bonus` / `discount`）、`recharge_bonus_notice`（Markdown 公告，最多 10000 字符）。
- 用户端 `/usage` 新增可选字段 `response_model`，仅当与请求 `model` 不同时在用量详情中展示「实际响应模型」。
- 官方 `user.go`、`auth.go`、`payment.go`、`mcp.go`、`model_plaza.go` 路由文件在 `v0.2.23` 与 `v0.2.30` 间字节级一致。

### `redeem_codes` 语义

- 列：`id`、`code`、`type`、`value`（`numeric(20,8)`）、`status`、`used_by`、`used_at`、`created_at`、`notes`、`group_id`、`validity_days`、`expires_at`。无 `updated_at` 与 `batch_id`，且 `used_at` 无索引（现有索引仅覆盖 `expires_at`、`group_id`、`status`、`used_by`）。
- `type` 取值：`balance` / `concurrency` / `subscription` / `invitation`、`affiliate_balance`、`admin_balance`（管理员调余额写入，`used_by` 为目标用户，`value` 为差额，不记录操作者）、`admin_concurrency`；支付履约生成的卡密格式为 `PAY-<orderID>-*`。
- 激活增量采集必须按 `(used_at, id)` 做游标，仅按 `id` 递增会漏掉历史卡密后续被激活的记录。
- 管理员调余额的操作者记录在 `audit_logs`（`actor_user_id`、`actor_email`、`actor_role`、`auth_method`、`credential_masked`、`path`、`request_body`、`extra`）；经 `admin_api_key` 调用时可通过 `extra.admin_key_id` 与 `extra.admin_key_name` 区分来源。
- 优惠码赠送余额写入 `promo_code_usages`（`promo_code_id`、`user_id`、`bonus_amount`、`used_at`）并直接计入 `users.balance`，不写入 `redeem_codes`。
- 邀请码注册时在同一事务内将 `type=invitation` 的码置为 `status=used`、`used_by=新用户`、`used_at=now()`。

### `payment_orders` 语义

- `amount`：到账总额，已乘 `BALANCE_RECHARGE_MULTIPLIER`，`bonus` 模式下包含赠送部分。
- `bonus_amount`：其中赠送部分。
- `pay_amount`：实付金额（含手续费），成功回调时会被网关实收覆盖。
- `refund_amount`：按 `amount` 口径记录的退款额。
- 表中无独立币种列；币种保存在 `provider_snapshot.currency` 中，缺失时默认 `CNY`。
- 关联设置项：`BALANCE_RECHARGE_MULTIPLIER`（默认 `1.0`）、`RECHARGE_FEE_RATE`、`RECHARGE_BONUS_MODE`（`bonus` | `discount`）、`RECHARGE_BONUS_TIERS`、`RECHARGE_BONUS_NOTICE`、`SUBSCRIPTION_USD_TO_CNY_RATE`。

## Key 用量与历史范围

- 持有有效网关 Key 时，可在单站公开入口 `/key-usage` 查询用量摘要、每日趋势和模型汇总。面板经同源 `GET /api/public/key-usage`（按 IP 限流并转换微单位）转发到本机官方网关 `GET /v1/usage`；API Key 仅通过请求头传递，不回显或写日志。用量统计部分失败时仍可能返回余额或配额。逐笔记录由用户接口提供。 [网关用量](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/handler/gateway_handler.go#L1594)
- 用户登录后，`GET /api/v1/usage` 提供分页明细，`GET /api/v1/usage/dashboard/snapshot-v2` 提供每日趋势和按请求模型汇总。两者都可接受数字 `api_key_id`，官方按当前会话校验归属。面板统一传入统计时区，用 `actual_cost` 显示实际扣费，并单列缓存读写 Token。 [用户用量处理](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/backend/internal/handler/usage_handler.go)
- 官方配置 `dashboard_aggregation.retention.usage_logs_days` 默认 `90`。实际可查范围取决于实例配置及已执行的清理。面板的汇总查询最多 90 天，逐笔记录可分页查全部仍保留的记录。 [官方配置](https://github.com/Wei-Shaw/sub2api/blob/v0.2.30/deploy/config.example.yaml#L824)

## 上游账本依赖的接口与字段

账本对账（见 ADR 0010）依赖下列官方与第三方接口。

- 官方只读库 `usage_logs` 新增读取 `total_cost`、`account_rate_multiplier`、`account_stats_cost`（可空 `NUMERIC(20,10)`，迁移 `101_add_account_stats_pricing.sql`）、`billing_type`、`duration_ms`。未接只读库时，按天退回 `GET /admin/usage/stats`，其次 `GET /admin/accounts/:id/stats`。
- `GET /v1/usage` 读取 `balance`、`remaining`、`usage.total.actual_cost`、`quota.limit`。
- `GET /v1/sub2api/billing` 需要 Sub2API v0.1.157 及以上。
- 账号详情 `GET /admin/accounts/:id` 对 apikey 账号只返回 `has_api_key`，不返回 `api_key`，`base_url` 原样返回。需要读取上游账号密钥以复用账本采样或对账时，仅允许服务端在信任边界内调用 `GET /admin/accounts/data`，明文凭证只在服务端参与校验或加密落库，永不返回给浏览器或写入日志。
- New API：`GET /api/status`（`quota_per_unit`）、`GET /api/usage/token/`（`data.user_quota.total_available`、`data.total_used`）、`GET /api/user/self`（`quota`、`used_quota`，访问令牌加 `New-Api-User` 头）、`GET /api/log/self`。令牌页路径为 `/keys`，依据其前端 `_authenticated/keys` 路由目录推断，未读到路由声明本身。
- One API：`GET /api/status`、`GET /api/user/self`、`GET /api/log/self`，没有 `/api/usage/token`。令牌页路径为 `/token`。
- Sub2API 令牌页路径为 `/keys`，前端路由声明见 `frontend/src/router/index.ts:207`（`path: '/keys'`，组件 `KeysView.vue`）。
- 未接官方只读库时的按天退回：选用 `GET /admin/accounts/:id/stats?days=N`（N 取 1 到 90，默认 30），返回 `history[]`，每项含 `date`、`requests`、`cost`、`actual_cost`（账号口径）、`user_cost`（用户口径）。面板把 `actual_cost` 作为预计花费、`user_cost` 作为本站收入，只在账号序列接口按天请求时用管理员会话补，不落库，上游真实扣费留空，`granularity` 返回 `day`。未选 `GET /admin/usage/stats`：它是全站聚合，只给总额，没有按天明细。后台汇总没有管理员令牌，所以这条退回不进入小时汇总与告警。字段依据 `usagestats.AccountUsageHistory`，未在真实实例上验证。
- 上述第三方接口来自对 GitHub 源码的调查，未在真实实例上验证，升级时需复核。

## 官方接口已知行为与统计兜底

- `GET /admin/redeem-codes/stats` 与 `GET /admin/groups/:id/stats` 在对齐的官方版本源码中均为固定返回全零的模拟接口（非真实数据库聚合）；面板禁止直接透传这两类统计响应，对应统计改为基于面板 PostgreSQL 账本/记录、官方只读库或显式缺失状态计算。
- `GET /admin/settings` 返回的 `openai_advanced_scheduler_effective_weight_*` 反映官方配置或内置默认值，不等同于非空运行时动态覆写。

## 版本切换

升级官方实例时，在一次性实例重跑 `TestOfficialCompatibility`，核对登录与 TOTP、Key 用量、邀请码注册及复用、余额码兑换和账号调度。供应商相关的测活事件和人机验证还需要用部署环境选定的供应商实测。根目录 README 记录测试实例配置方式。
