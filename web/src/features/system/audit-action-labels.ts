import {enumLabel} from "@/lib/format";

/** 语义动作名（dot 分隔）到中文标签的精确映射。 */
export const exactActionLabels: Record<string, string> = {
  "today_stats.batch.create": "批量读取今日统计",
  "auth.login": "登录系统",
  "auth.logout": "退出登录",
  "auth.register": "注册账号",
  "session.login": "登录中控台",
  "session.logout": "退出中控台",
  "operator.bootstrap": "初始化首个站长账号",
  "issue.retry_bonus": "重试邀请附带余额到账",
  "key.purpose": "修改 Key 用途",
  "gate.pair": "配对站点 Gate",
  "gate.revoke": "吊销站点 Gate",
  "site.write": "更新站点信息",
  "site.create": "新增站点",
  "site.delete": "删除站点",
  "user.action": "执行用户批量操作",
  "user.adjust_balance": "调整用户余额",
  "user.disable": "停用用户",
  "user.enable": "启用用户",
  "user.set_group_rate": "设置用户专属倍率",
  "user.reset_limits": "重置用户限额",
  "account.action": "执行上游账号操作",
  "account.update": "更新上游账号",
  "account.enable": "启用上游账号",
  "account.disable": "停用上游账号",
  "account.delete": "删除上游账号",
  "account.test": "测试上游账号",
  "account.sync_rate": "同步上游账号倍率",
  "account.sync_models": "同步上游账号模型",
  "pool.account.recover": "恢复上游账号",
  "pool.account.clear_error": "清除上游账号错误",
  "pool.account.clear_rate_limit": "解除上游账号限流",
  "pool.account.reset_quota": "重置上游账号配额",
  "pool.account.batch_clear_error": "批量清除上游账号错误",
  "pool.account.batch_refresh": "批量刷新上游账号",
  "pool.passthrough.delete": "删除错误透传规则",
  "pool.tls_profile.delete": "删除 TLS 指纹配置",
  "observe.ops.request_errors.resolve": "标记请求错误已处理",
  "observe.ops.upstream_errors.resolve": "标记上游错误已处理",
  "job.plan": "创建批量任务计划",
  "job.execute": "执行批量任务",
  "job.retry": "重试批量任务站点项",
  "template.create": "创建配置模板",
  "template.update": "更新配置模板",
  "upgrade.plan": "创建升级计划",
  "upgrade.start": "开始升级计划",
  "upgrade.pause": "暂停升级计划",
  "upgrade.resume": "继续升级计划",
  "upgrade.auto_pause": "健康闸门自动暂停升级",
  "subscriptions.delete": "删除订阅",
  "pool.group.rpm_overrides.set": "设置分组 RPM 覆写",
  "pool.group.rpm_overrides.clear": "清空分组 RPM 覆写",
  "users.auth_identities.bind": "绑定用户认证身份",
  "observe.dashboard.aggregation.backfill": "触发经营看板汇总回填",
  "payment.config.update": "更新支付全局配置",
  "payment.plans.create": "创建订阅套餐",
  "payment.plans.update": "更新订阅套餐",
  "payment.plans.delete": "删除订阅套餐",
  "payment.providers.create": "创建支付实例",
  "payment.providers.update": "更新支付实例",
  "payment.providers.delete": "删除支付实例",
};

/**
 * 后端注册的全部写操作路由模板（`METHOD /api/...`）到中文名称的映射。
 * 新增后端写路由时必须同步补齐，由 `web/tests/audit-action-labels.test.mjs` 机械校验。
 */
export const routeActionLabels: Record<string, string> = {
  // 初始化与会话
  "POST /api/setup/init": "发起中控台初始化",
  "POST /api/setup/confirm": "确认初始化首个站长",
  "POST /api/session/login": "登录中控台",
  "POST /api/session/verify": "验证登录动态码",
  "POST /api/session/logout": "退出中控台",
  "DELETE /api/session/devices": "下线其他全部登录设备",
  "DELETE /api/session/devices/{id}": "下线登录设备",

  // 个人账户与安全设置
  "PUT /api/settings/profile": "更新个人资料",
  "PUT /api/settings/password": "修改登录密码",
  "POST /api/settings/totp/setup": "发起两步验证绑定",
  "POST /api/settings/totp/enable": "启用两步验证",
  "POST /api/settings/totp/disable": "停用两步验证",

  // 问题工单与发码授权
  "POST /api/issues": "提交问题反馈",
  "POST /api/admin/issues/{operation}/resolve": "标记问题已处理",
  "POST /api/admin/issues/{operation}/retry-bonus": "重试邀请附带余额到账",
  "POST /api/admin/accounts/upstream-billing-probe/group-preview": "预览上游计费分组同步",
  "PUT /api/admin/grants/{user}": "配置发码额度授权",
  "DELETE /api/admin/grants/{user}": "删除发码额度授权",

  // 多站中控（Fleet）
  "POST /api/fleet/sites/pairing": "生成站点 Gate 配对凭证",
  "PATCH /api/fleet/sites/{site_key}": "更新站点信息",
  "POST /api/fleet/accounts/{site_key}/{account_id}/actions": "执行上游账号操作",
  "POST /api/fleet/users/actions": "执行跨站用户批量操作",
  "PUT /api/fleet/keys/{site_key}/{key_id}/purpose": "修改 Key 用途",
  "POST /api/fleet/jobs/plan": "创建批量任务计划",
  "POST /api/fleet/jobs/{plan_id}/execute": "执行批量任务",
  "POST /api/fleet/jobs/{id}/items/{site_key}/retry": "重试批量任务站点项",
  "POST /api/fleet/templates": "创建配置模板",
  "PUT /api/fleet/templates/{id}": "更新配置模板",
  "POST /api/fleet/upgrades/plan": "创建升级计划",
  "POST /api/fleet/upgrades/{id}/start": "开始升级计划",
  "POST /api/fleet/upgrades/{id}/pause": "暂停升级计划",
  "POST /api/fleet/upgrades/{id}/resume": "继续升级计划",

  // 上游账号
  "POST /api/admin/accounts": "创建上游账号",
  "PUT /api/admin/accounts/{id}": "更新上游账号",
  "DELETE /api/admin/accounts/{id}": "删除上游账号",
  "POST /api/admin/accounts/{id}/duplicate": "复制上游账号",
  "POST /api/admin/accounts/{id}/balance": "刷新上游账号余额",
  "PUT /api/admin/accounts/{id}/balance-settings": "更新账号余额阈值设置",
  "POST /api/admin/accounts/{id}/balance-settings": "保存账号余额阈值设置",
  "POST /api/admin/accounts/{id}/models/sync": "同步上游账号模型",
  "POST /api/admin/accounts/{id}/revert-proxy-fallback": "恢复账号原始代理",
  "POST /api/admin/accounts/{id}/scheduled-tests": "创建账号定时测试",
  "PUT /api/admin/accounts/{id}/scheduled-tests/{plan}": "更新账号定时测试",
  "DELETE /api/admin/accounts/{id}/scheduled-tests/{plan}": "删除账号定时测试",
  "POST /api/admin/accounts/{id}/test": "测试上游账号",
  "PUT /api/admin/accounts/{id}/scheduling": "调整账号调度状态",
  "POST /api/admin/accounts/{id}/recover": "恢复上游账号",
  "POST /api/admin/accounts/{id}/clear-error": "清除上游账号错误",
  "POST /api/admin/accounts/{id}/clear-rate-limit": "解除上游账号限流",
  "POST /api/admin/accounts/{id}/reset-quota": "重置上游账号配额",
  "POST /api/admin/accounts/{id}/refresh": "刷新上游账号凭证",
  "DELETE /api/admin/accounts/{id}/temp-unschedulable": "解除临时不可调度",
  "POST /api/admin/accounts/{id}/cooldown-rules": "添加账号冷却规则",
  "POST /api/admin/accounts/{id}/set-privacy": "设置账号隐私模式",
  "POST /api/admin/accounts/{id}/shadow": "切换账号影子模式",
  "POST /api/admin/accounts/{id}/probe": "探测上游账号",
  "POST /api/admin/accounts/{id}/probe-pass": "签发账号探测通行证",
  "POST /api/admin/accounts/batch": "批量创建上游账号",
  "POST /api/admin/accounts/batch-clear-error": "批量清除上游账号错误",
  "POST /api/admin/accounts/batch-delete": "批量删除上游账号",
  "POST /api/admin/accounts/batch-refresh": "批量刷新上游账号",
  "POST /api/admin/accounts/bulk-update": "批量更新上游账号",
  "POST /api/admin/accounts/check-mixed-channel": "检查混合渠道风险",
  "POST /api/admin/accounts/data/export": "导出上游账号数据",
  "POST /api/admin/accounts/data/import": "导入上游账号数据",
  "POST /api/admin/accounts/import": "批量导入上游账号",
  "POST /api/admin/accounts/oauth/start": "发起 OAuth 账号授权",
  "POST /api/admin/accounts/oauth/complete": "完成 OAuth 账号授权",
  "POST /api/admin/accounts/oauth/cookie-auth": "通过 Cookie 授权账号",
  "POST /api/admin/accounts/quota/batch": "批量查询账号配额",
  "POST /api/admin/accounts/sync/crs": "从 CRS 同步账号",
  "POST /api/admin/accounts/sync/crs/preview": "预览 CRS 账号同步",

  // 调度分组、渠道与上游规则
  "POST /api/admin/groups": "创建调度分组",
  "PUT /api/admin/groups/{id}": "更新调度分组",
  "DELETE /api/admin/groups/{id}": "删除调度分组",
  "PUT /api/admin/groups/sort-order": "调整调度分组排序",
  "POST /api/admin/groups/{id}/duplicate": "复制调度分组",
  "PUT /api/admin/groups/{id}/rate-multipliers": "设置分组倍率",
  "DELETE /api/admin/groups/{id}/rate-multipliers": "清除分组倍率",
  "POST /api/admin/groups/{id}/composite-routes": "创建复合路由",
  "POST /api/admin/groups/{id}/composite-routes/preview": "预览复合路由",
  "PUT /api/admin/groups/{id}/composite-routes/{route}": "更新复合路由",
  "DELETE /api/admin/groups/{id}/composite-routes/{route}": "删除复合路由",
  "POST /api/admin/groups/{id}/probe": "探测调度分组",
  "POST /api/admin/groups/{id}/probe-pass": "签发分组探测通行证",
  "POST /api/admin/channels": "创建渠道",
  "PUT /api/admin/channels/{id}": "更新渠道",
  "DELETE /api/admin/channels/{id}": "删除渠道",
  "POST /api/admin/channel-monitors": "创建渠道监控规则",
  "PUT /api/admin/channel-monitors/{id}": "更新渠道监控规则",
  "DELETE /api/admin/channel-monitors/{id}": "删除渠道监控规则",
  "POST /api/admin/error-passthrough-rules": "创建错误透传规则",
  "PUT /api/admin/error-passthrough-rules/{id}": "更新错误透传规则",
  "DELETE /api/admin/error-passthrough-rules/{id}": "删除错误透传规则",
  "POST /api/admin/tls-fingerprint-profiles": "创建 TLS 指纹配置",
  "PUT /api/admin/tls-fingerprint-profiles/{id}": "更新 TLS 指纹配置",
  "DELETE /api/admin/tls-fingerprint-profiles/{id}": "删除 TLS 指纹配置",

  // 代理节点
  "POST /api/admin/proxies": "创建代理节点",
  "PUT /api/admin/proxies/{id}": "更新代理节点",
  "DELETE /api/admin/proxies/{id}": "删除代理节点",
  "POST /api/admin/proxies/{id}/test": "测试代理节点",
  "POST /api/admin/proxies/{id}/quality-check": "检测代理节点质量",
  "POST /api/admin/proxies/batch": "批量创建代理节点",
  "POST /api/admin/proxies/batch-delete": "批量删除代理节点",
  "POST /api/admin/proxies/import": "导入代理节点",

  // 用户、属性、API Key 与订阅
  "POST /api/admin/users": "创建用户",
  "PUT /api/admin/users/{user}": "更新用户",
  "DELETE /api/admin/users/{user}": "删除用户",
  "PUT /api/admin/users/{user}/private-groups": "更新用户私有分组",
  "POST /api/admin/users/{user}/replace-group": "替换用户分组",
  "PUT /api/admin/users/{user}/platform-quotas": "更新用户平台配额",
  "POST /api/admin/users/{user}/platform-quotas/reset": "重置用户平台配额",
  "PUT /api/admin/users/{user}/attributes": "更新用户属性",
  "POST /api/admin/users/{user}/balance": "调整用户余额",
  "POST /api/admin/users/batch-limits": "批量调整用户限额",
  "POST /api/admin/users/batch-disable": "批量停用用户",
  "POST /api/admin/users/batch-enable": "批量启用用户",
  "POST /api/admin/user-attributes": "创建用户属性定义",
  "PUT /api/admin/user-attributes/reorder": "调整用户属性排序",
  "PUT /api/admin/user-attributes/{id}": "更新用户属性定义",
  "DELETE /api/admin/user-attributes/{id}": "删除用户属性定义",
  "PUT /api/admin/api-keys/{id}": "更新 API Key",
  "DELETE /api/admin/api-keys/{id}": "删除 API Key",
  "POST /api/admin/subscriptions/assign": "分配用户订阅",
  "POST /api/admin/subscriptions/bulk-assign": "批量分配订阅",
  "POST /api/admin/subscriptions/bulk-action": "批量操作订阅",
  "POST /api/admin/subscriptions/{id}/extend": "续期订阅",
  "POST /api/admin/subscriptions/{id}/reset-quota": "重置订阅配额",
  "POST /api/admin/subscriptions/{id}/revoke": "撤销订阅",
  "POST /api/admin/subscriptions/{id}/restore": "恢复订阅",

  // 推广返利
  "POST /api/admin/affiliates/users/batch-rate": "批量设置返利比例",
  "POST /api/admin/affiliates/users/{user}/withdraw": "执行返利提现",
  "PUT /api/admin/affiliates/users/{user}": "更新推广用户设置",
  "DELETE /api/admin/affiliates/users/{user}": "清除推广用户关系",

  // 兑换码、优惠码与支付订单
  "POST /api/admin/redeem-codes/generate": "生成兑换码",
  "POST /api/admin/redeem-codes/create-and-redeem": "创建并为用户兑换",
  "POST /api/admin/redeem-codes/{id}/expire": "作废兑换码",
  "DELETE /api/admin/redeem-codes/{id}": "删除兑换码",
  "POST /api/admin/redeem-codes/batch-delete": "批量删除兑换码",
  "POST /api/admin/redeem-codes/batch-update": "批量更新兑换码",
  "POST /api/admin/promo-codes": "创建优惠码",
  "PUT /api/admin/promo-codes/{id}": "更新优惠码",
  "DELETE /api/admin/promo-codes/{id}": "删除优惠码",
  "POST /api/admin/payment/orders/{id}/{action}": "处理支付订单",
  "POST /api/admin/payment/orders/{id}/refund/query": "查询支付退款状态",

  // 上游账本
  "POST /api/admin/ledger/accounts/{id}/events": "新增账本流水",
  "PATCH /api/admin/ledger/accounts/{id}/events/{event}": "修改账本流水",
  "DELETE /api/admin/ledger/accounts/{id}/events/{event}": "作废账本流水",
  "POST /api/admin/ledger/alerts/read-all": "全部账本告警标为已读",
  "POST /api/admin/ledger/alerts/{id}/read": "标记账本告警已读",
  "POST /api/admin/ledger/alerts/{id}/dismiss": "忽略账本告警",
  "PUT /api/admin/ledger/settings": "更新账本设置",
  "POST /api/admin/ledger/probe": "探测上游账本站点",

  // 用量清理、运维告警与巡检
  "POST /api/admin/usage/cleanup-tasks": "创建用量清理任务",
  "POST /api/admin/usage/cleanup-tasks/{id}/cancel": "取消用量清理任务",
  "PUT /api/admin/ops/request-errors/{id}/resolve": "标记请求错误已处理",
  "PUT /api/admin/ops/upstream-errors/{id}/resolve": "标记上游错误已处理",
  "POST /api/admin/ops/alert-rules": "创建告警规则",
  "PUT /api/admin/ops/alert-rules/{id}": "更新告警规则",
  "DELETE /api/admin/ops/alert-rules/{id}": "删除告警规则",
  "PUT /api/admin/ops/alert-events/{id}/status": "更新告警事件状态",
  "POST /api/admin/ops/alert-silences": "创建告警静默",
  "PUT /api/admin/ops/settings": "更新运维监控设置",
  "POST /api/admin/ops/runtime/logging/reset": "重置运行日志级别",
  "PUT /api/admin/ops/runtime/alert": "更新告警评估器运行时设置",
  "POST /api/admin/ops/system-logs/cleanup": "清理系统日志",
  "POST /api/admin/patrol/policies": "创建巡检策略",
  "PUT /api/admin/patrol/policies/{id}": "更新巡检策略",
  "DELETE /api/admin/patrol/policies/{id}": "删除巡检策略",
  "POST /api/admin/patrol/policies/{id}/mint-key": "生成巡检专用 Key",
  "POST /api/admin/patrol/policies/{id}/run": "立即执行巡检策略",
  "POST /api/admin/patrol/templates": "创建探测模板",
  "PUT /api/admin/patrol/templates/{id}": "更新探测模板",
  "DELETE /api/admin/patrol/templates/{id}": "删除探测模板",

  // 系统设置、备份、内容安全与审计
  "PUT /api/admin/settings/{section}": "更新站点设置",
  "POST /api/admin/settings-tools/mail/test-connection": "测试邮件服务器连接",
  "POST /api/admin/settings-tools/mail/send-test": "发送测试邮件",
  "PUT /api/admin/settings-tools/mail/templates/{event}/{locale}": "保存邮件模板",
  "POST /api/admin/settings-tools/mail/templates/{event}/{locale}/preview": "预览邮件模板",
  "POST /api/admin/settings-tools/mail/templates/{event}/{locale}/restore": "恢复默认邮件模板",
  "POST /api/admin/settings-tools/system/{action}": "执行官方系统维护操作",
  "POST /api/admin/settings-tools/panel-update": "提交面板更新",
  "POST /api/admin/settings-tools/admin-key/rotate": "轮换站点管理密钥",
  "DELETE /api/admin/settings-tools/admin-key": "删除站点管理密钥",
  "POST /api/admin/settings-tools/access-keys": "创建管理访问密钥",
  "PUT /api/admin/settings-tools/access-keys/{id}": "更新管理访问密钥",
  "DELETE /api/admin/settings-tools/access-keys/{id}": "删除管理访问密钥",
  "POST /api/admin/settings-tools/access-keys/{id}/{action}": "执行访问密钥操作",
  "DELETE /api/admin/settings-tools/access-keys/{id}/{action}": "撤销访问密钥权限",
  "PUT /api/admin/builtin-modules/{id}": "更新内置模块配置",
  "POST /api/admin/gateway-plugins/upload": "上传站点网关插件",
  "POST /api/admin/gateway-plugins/{id}/enable": "启用站点网关插件",
  "POST /api/admin/gateway-plugins/{id}/disable": "停用站点网关插件",
  "DELETE /api/admin/gateway-plugins/{id}": "卸载站点网关插件",
  "PUT /api/admin/gateway-plugins/{id}/config": "更新站点网关插件配置",
  "POST /api/admin/gateway-plugins/{id}/test": "测试站点网关插件",
  "POST /api/admin/announcements": "发布公告",
  "PUT /api/admin/announcements/{id}": "更新公告",
  "DELETE /api/admin/announcements/{id}": "删除公告",
  "POST /api/admin/compliance/accept": "确认合规声明",
  "POST /api/admin/audit-logs/clear": "清空审计日志",
  "POST /api/admin/backups": "创建系统备份",
  "PUT /api/admin/backups/s3-config": "更新备份存储配置",
  "POST /api/admin/backups/s3-config/test": "测试备份存储连接",
  "PUT /api/admin/backups/schedule": "更新自动备份计划",
  "DELETE /api/admin/backups/{id}": "删除系统备份",
  "POST /api/admin/backups/{id}/download-url": "生成备份下载链接",
  "POST /api/admin/backups/{id}/restore": "恢复系统备份",
  "PUT /api/admin/backups/image-storage": "更新图片存储配置",
  "POST /api/admin/backups/image-storage/test": "测试图片存储连接",
  "PUT /api/admin/data-management/config": "更新增强备份代理配置",
  "POST /api/admin/data-management/sources/{source_type}/profiles": "新建备份源配置档",
  "PUT /api/admin/data-management/sources/{source_type}/profiles/{profile_id}": "更新备份源配置档",
  "DELETE /api/admin/data-management/sources/{source_type}/profiles/{profile_id}": "删除备份源配置档",
  "POST /api/admin/data-management/sources/{source_type}/profiles/{profile_id}/activate": "启用备份源配置档",
  "POST /api/admin/data-management/s3/test": "测试增强备份 S3 连接",
  "POST /api/admin/data-management/s3/profiles": "新建增强备份 S3 配置档",
  "PUT /api/admin/data-management/s3/profiles/{profile_id}": "更新增强备份 S3 配置档",
  "DELETE /api/admin/data-management/s3/profiles/{profile_id}": "删除增强备份 S3 配置档",
  "POST /api/admin/data-management/s3/profiles/{profile_id}/activate": "启用增强备份 S3 配置档",
  "POST /api/admin/data-management/backups": "创建增强备份作业",
  "PUT /api/admin/risk-control/config": "更新内容风控配置",
  "POST /api/admin/risk-control/users/{id}/unban": "解除风控封禁",
  "POST /api/admin/risk-control/api-keys/test": "测试风控 API Key",
  "DELETE /api/admin/risk-control/hashes": "删除风控哈希记录",
  "DELETE /api/admin/risk-control/hashes/all": "清空风控哈希记录",
  "PUT /api/admin/prompt-audit/config": "更新提示词审计配置",
  "POST /api/admin/prompt-audit/endpoints/probe": "探测提示词审计端点",
  "DELETE /api/admin/prompt-audit/events/{id}": "删除提示词审计记录",
  "POST /api/admin/prompt-audit/events/batch-delete": "批量删除提示词审计记录",
  "POST /api/admin/prompt-audit/events/delete-preview": "预览按条件删除审计记录",
  "POST /api/admin/prompt-audit/events/delete-by-filter": "按条件删除提示词审计记录",

  // 订阅、分组、用户、经营看板与支付配置扩展
  "DELETE /api/admin/subscriptions/{id}": "删除订阅",
  "PUT /api/admin/groups/{id}/rpm-overrides": "设置分组 RPM 覆写",
  "DELETE /api/admin/groups/{id}/rpm-overrides": "清空分组 RPM 覆写",
  "POST /api/admin/users/{user}/auth-identities": "绑定用户认证身份",
  "POST /api/admin/dashboard/aggregation/backfill": "触发经营看板汇总回填",
  "PUT /api/admin/payment/config": "更新支付全局配置",
  "POST /api/admin/payment/plans": "创建订阅套餐",
  "PUT /api/admin/payment/plans/{id}": "更新订阅套餐",
  "DELETE /api/admin/payment/plans/{id}": "删除订阅套餐",
  "POST /api/admin/payment/providers": "创建支付实例",
  "PUT /api/admin/payment/providers/{id}": "更新支付实例",
  "DELETE /api/admin/payment/providers/{id}": "删除支付实例",
};

const resourceLabels: Record<string, string> = {
  users: "用户", user: "用户",
  accounts: "上游账号", account: "上游账号",
  groups: "调度分组", group: "调度分组",
  proxies: "代理节点", proxy: "代理节点",
  api_keys: "API Key", api_key: "API Key", keys: "API Key", key: "API Key",
  subscriptions: "订阅", subscription: "订阅",
  redeem_codes: "兑换码", redeem_code: "兑换码", redeem: "兑换",
  promo_codes: "优惠码", promo_code: "优惠码",
  settings: "系统设置", setting: "系统设置",
  announcements: "公告", announcement: "公告",
  audit_logs: "审计日志", audit_log: "审计日志",
  today_stats: "今日统计",
  usage: "用量记录", usage_logs: "用量记录",
  payment: "支付订单", orders: "订单", order: "订单",
  affiliates: "推广返利", affiliate: "推广返利",
  plugins: "插件", plugin: "插件",
  backups: "备份", backup: "备份",
  risk_control: "内容风控",
  prompt_audit: "提示词审计",
  auth: "身份认证", session: "会话",
  channels: "渠道", channel: "渠道",
  upstream: "上游",
  models: "模型目录", model: "模型",
  totp: "两步验证",
  passkeys: "通行密钥", passkey: "通行密钥",
  access_keys: "管理访问密钥", access_key: "管理访问密钥",
  ops: "运维监控",
  site: "站点", sites: "站点",
  gate: "站点 Gate",
  upgrade: "升级",
  batch: "批量任务",
  ledger: "账本",
};

const verbLabels: Record<string, string> = {
  read: "查询", list: "列表查询", get: "查看",
  create: "创建", add: "新增",
  update: "更新", edit: "编辑", patch: "修改",
  delete: "删除", remove: "移除",
  batch: "批量",
  sync: "同步", test: "测试",
  enable: "启用", disable: "停用",
  revoke: "撤销", restore: "恢复", extend: "续期",
  generate: "生成", export: "导出", clear: "清空",
  login: "登录", logout: "退出", reset: "重置",
  ban: "封禁", unban: "解封",
  refund: "退款", cancel: "取消", retry: "重试",
  pair: "配对", execute: "执行",
};

const methodLabels: Record<string, string> = {
  GET: "查询",
  POST: "提交操作",
  PUT: "更新配置",
  PATCH: "局部修改",
  DELETE: "删除记录",
};

type CompiledRouteMatcher = {
  method: string;
  segments: string[];
  label: string;
  literalCount: number;
};

const compiledRouteMatchers: CompiledRouteMatcher[] = Object.entries(routeActionLabels)
  .map(([pattern, label]) => {
    const spaceIdx = pattern.indexOf(" ");
    const method = pattern.slice(0, spaceIdx).toUpperCase();
    const segments = pattern.slice(spaceIdx + 1).split("/");
    const literalCount = segments.filter(s => s && !(s.startsWith("{") && s.endsWith("}"))).length;
    return {method, segments, label, literalCount};
  })
  // 优先匹配静态段更多的路由，避免 /batch 等静态路由被 /{id} 抢先命中。
  .sort((a, b) => b.literalCount - a.literalCount);

function matchRouteLabel(input: string): string | undefined {
  const direct = routeActionLabels[input];
  if (direct) return direct;
  const match = input.match(/^(GET|POST|PUT|PATCH|DELETE)\s+(\/\S*)$/i);
  if (!match) return undefined;
  const method = match[1].toUpperCase();
  const path = match[2].split("?")[0];
  const segments = path.split("/");
  for (const candidate of compiledRouteMatchers) {
    if (candidate.method !== method || candidate.segments.length !== segments.length) continue;
    let matched = true;
    for (let i = 0; i < segments.length; i += 1) {
      const want = candidate.segments[i];
      if (want.startsWith("{") && want.endsWith("}")) {
        if (!segments[i]) {
          matched = false;
          break;
        }
        continue;
      }
      if (want !== segments[i]) {
        matched = false;
        break;
      }
    }
    if (matched) return candidate.label;
  }
  return undefined;
}

export function formatAuditAction(action: string, method: string): string {
  const trimmed = action.trim();
  if (!trimmed) return methodLabels[method] ?? enumLabel(method);
  if (/[\u4e00-\u9fa5]/.test(trimmed)) return trimmed;
  const routeLabel = matchRouteLabel(trimmed);
  if (routeLabel) return routeLabel;
  const lower = trimmed.toLowerCase();
  if (exactActionLabels[lower]) return exactActionLabels[lower];
  const parts = lower.split(".").filter(Boolean);
  if (parts.length >= 2) {
    const verb = verbLabels[parts[parts.length - 1]] ?? parts[parts.length - 1];
    const target = parts.slice(0, -1).map(p => resourceLabels[p] ?? verbLabels[p] ?? p).join(" ");
    return `${verb}${target}`;
  }
  return resourceLabels[lower] ?? verbLabels[lower] ?? enumLabel(trimmed);
}
