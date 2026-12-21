const UPGRADE_REASON_LABELS: Record<string, string> = {
  "upgrade_reason:deploy_unknown": "未检测到受支持的部署方式（1Panel / Docker Compose / systemd）",
  "upgrade_reason:backup_dir_unwritable": "备份目录不可写",
  "upgrade_reason:docker_unavailable": "缺少 Docker 或 Docker Compose 权限",
  "upgrade_reason:systemctl_unavailable": "缺少 systemctl 或无权限",
  "upgrade_reason:binary_unwritable": "官方程序目录不可写",
  "upgrade_reason:compose_unwritable": "compose 配置目录不可写",
  "upgrade_reason:pg_dump_unavailable": "缺少 pg_dump 备份工具",
  "upgrade_reason:official_url_missing": "未配置官方站点地址",
  "upgrade_reason:acl_restore_failed": "上次回滚后只读授权未恢复，需在站点重跑 deploy/official-grants-ro.sql",
};

export function hasMissingUpgradeCapability(caps: readonly string[] | undefined): boolean {
  if (!caps || caps.length === 0) return false;
  return caps.includes("site.upgrade");
}

export function describeMissingUpgradeReason(caps: readonly string[] | undefined): string {
  if (!caps || caps.length === 0) return "Gate 未启用升级能力";
  const reasons: string[] = [];
  for (const cap of caps) {
    const label = UPGRADE_REASON_LABELS[cap];
    if (label && !reasons.includes(label)) {
      reasons.push(label);
    }
  }
  return reasons.length > 0 ? reasons.join("、") : "Gate 未启用升级能力";
}

export function describeMissingCapabilities(caps: readonly string[] | undefined): string[] {
  if (!caps || caps.length === 0) return [];
  const capSet = new Set(caps);
  const out: string[] = [];

  if (capSet.has("site.upgrade")) {
    out.push(`无法升级：${describeMissingUpgradeReason(caps)}`);
  } else if (capSet.has("site.rollback")) {
    out.push("无法回滚：Gate 未启用回滚能力");
  }
  if (capSet.has("official_url")) {
    out.push("无法连接官方站点：未配置官方站点地址");
  }
  if (capSet.has("admin_api_key")) {
    out.push("无法执行管理操作：未配置官方管理密钥");
  }
  if (capSet.has("site.config_check") || capSet.has("site.config_apply")) {
    out.push("无法检查或应用配置模板");
  }
  if (capSet.has("patrol.run")) {
    out.push("暂不支持主动巡检");
  }
  if (capSet.has("gate.uninstall")) {
    out.push("暂不支持远程卸载 Gate");
  }

  for (const cap of caps) {
    if (
      cap in UPGRADE_REASON_LABELS ||
      cap === "site.upgrade" ||
      cap === "site.rollback" ||
      cap === "official_url" ||
      cap === "admin_api_key" ||
      cap === "site.config_check" ||
      cap === "site.config_apply" ||
      cap === "patrol.run" ||
      cap === "gate.uninstall"
    ) {
      continue;
    }
    out.push(`缺少能力：${cap}`);
  }
  return out;
}
