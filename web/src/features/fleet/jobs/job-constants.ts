export type FleetJobOperationOption = {
  value: string;
  title: string;
  description: string;
  meta?: string;
};

export const JOB_OPERATIONS: readonly FleetJobOperationOption[] = [
  {
    value: "sync_rates",
    title: "同步账号倍率",
    description: "把本地账号倍率改成上游实际探测倍率",
    meta: "影响利润计算",
  },
  {
    value: "apply_template",
    title: "下发配置模板",
    description: "对齐注册开关、限流、错误透传与 TLS 指纹",
    meta: "标准期望状态",
  },
  {
    value: "manage_upstream",
    title: "上架 / 下线上游",
    description: "把一个供应商加入或移出各站分组",
    meta: "跨站一次完成",
  },
  {
    value: "sync_models_pricing",
    title: "同步模型与定价",
    description: "对齐模型映射、分组倍率与渠道定价",
    meta: "按模板对齐",
  },
  {
    value: "publish_announcement",
    title: "发布公告",
    description: "推送公告到选定站点的用户前端",
  },
  {
    value: "adjust_users",
    title: "调整用户",
    description: "批量调余额、专属倍率或停用账号",
    meta: "需 TOTP 验证",
  },
];

export const JOB_OPERATION_LABELS: Record<string, string> = Object.fromEntries(
  JOB_OPERATIONS.map(item => [item.value, item.title]),
);

export function operationLabel(op: string): string {
  return JOB_OPERATION_LABELS[op] ?? op;
}

export const JOB_ITEM_STATUS_META: Record<string, {label: string; tone: "ok" | "warn" | "bad" | "info" | "neutral"}> = {
  queued: {label: "排队中", tone: "neutral"},
  running: {label: "执行中", tone: "info"},
  waiting_gate: {label: "等待 Gate 上线", tone: "warn"},
  succeeded: {label: "成功", tone: "ok"},
  failed: {label: "失败", tone: "bad"},
};
