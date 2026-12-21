# PostgreSQL 角色边界

迁移使用独立管理连接执行一次：

```sh
sub2api-panel migrate
```

生产环境将运行进程与迁移角色分离（ADR 0012 合并了原独立发码进程，发码执行下沉至各站点 Gate，中控台仅保留发码额度账本）：

- `panel_serve`：`runtime_settings`、`panel_sessions`、`usage_*`、`patrol_*`、`probe_templates`、`ledger_*`、`site_*`、`sites`、`gate_*`、`operators*`、`audit_events` 以及 `grants`、`issues`、`grant_audits` 的读写权限，具体清单见 [PostgreSQL 部署授权](../deploy/postgres-grants.sql)。
- 迁移角色：拥有 schema migration 所需的 DDL 权限，不用于运行进程。

角色权限应通过部署脚本或 DBA 变更管理维护，不在应用启动时自动授予。备份使用 PostgreSQL 原生逻辑或物理备份，恢复后先运行 `panel migrate` 校验 schema，再启动面板进程。RC 不提供 SQLite 导入、回退或双写路径。
