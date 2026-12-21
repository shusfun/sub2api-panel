import {
  Activity, ClipboardList, DatabaseBackup, Layers3, Megaphone, Network,
  Puzzle, Server, Settings, ShieldCheck, SlidersHorizontal, Tag, Ticket, Waypoints,
} from "lucide-react";
import type {CenterSessionInfo} from "@/schemas";
import {canAccessPage} from "@/app/page-permissions";
import {buildScopedHref, navigatePath, type LegacyWorkspaceID} from "@/app/route";
import {Button, Feedback} from "@/ui";
import {FleetPageHeader, FleetSectionHead} from "../shared";

type SystemLinkItem = {
  id: LegacyWorkspaceID;
  label: string;
  desc: string;
  icon: typeof Settings;
};

const GROUPS: readonly {title: string; items: readonly SystemLinkItem[]}[] = [
  {
    title: "运维与观测",
    items: [
      {id: "patrol", label: "渠道健康", desc: "智能巡检看板与规则", icon: ShieldCheck},
      {id: "usage", label: "用量分析", desc: "多维 Token 与费用趋势", icon: Activity},
    ],
  },
  {
    title: "安全与审计",
    items: [
      {id: "audit-logs", label: "操作审计", desc: "中控台只追加操作记录", icon: ClipboardList},
      {id: "risk-control", label: "风控与审计", desc: "内容风控与提示词审计", icon: ShieldCheck},
      {id: "backups", label: "备份与恢复", desc: "数据备份、导出与恢复", icon: DatabaseBackup},
    ],
  },
  {
    title: "平台与配置（旧入口过渡）",
    items: [
      {id: "site-settings", label: "站点设置", desc: "全局配置与更新器", icon: SlidersHorizontal},
      {id: "plugins", label: "内置插件", desc: "内置探针与巡检插件配置", icon: Puzzle},
      {id: "codes", label: "卡密与优惠", desc: "发码额度与历史记录", icon: Ticket},
      {id: "manage-announcements", label: "站点公告", desc: "公告管理与弹窗通知", icon: Megaphone},
      {id: "accounts", label: "上游账号", desc: "单站上游账号管理工作区", icon: Server},
      {id: "groups", label: "调度分组", desc: "单站调度分组管理工作区", icon: Layers3},
      {id: "channels", label: "渠道定价", desc: "过渡期旧版渠道定价", icon: Tag},
      {id: "proxies", label: "代理节点", desc: "出口代理测速与管理", icon: Network},
      {id: "upstream-rules", label: "上游规则", desc: "错误透传与 TLS 指纹", icon: Waypoints},
    ],
  },
  {
    title: "个人",
    items: [
      {id: "settings", label: "账户设置", desc: "密码、TOTP 验证器与活跃会话", icon: Settings},
    ],
  },
];

export function SystemPage({
  session,
  params,
}: {
  session: CenterSessionInfo;
  params: URLSearchParams;
}) {
  return (
    <div className="fleet-page">
      <FleetPageHeader
        title="系统"
        summary="中控台设置、安全审计与过渡期系统工具入口。"
      />

      <Feedback>
        旧「实时监控」侧栏入口已移除，组件暂留待系统运维工具重构后按多站视角接入。
      </Feedback>

      {GROUPS.map(group => {
        const visible = group.items.filter(item => canAccessPage(session, item.id));
        if (!visible.length) return null;
        return (
          <section key={group.title} className="fleet-section">
            <FleetSectionHead title={group.title} />
            <div className="fleet-system-grid">
              {visible.map(item => {
                const Icon = item.icon;
                return (
                  <Button
                    key={item.id}
                    variant="outline"
                    className="fleet-system-card"
                    onClick={() => navigatePath(buildScopedHref(item.id, params))}
                  >
                    <Icon className="fleet-system-icon" aria-hidden />
                    <span className="fleet-system-copy">
                      <strong>{item.label}</strong>
                      <span className="muted">{item.desc}</span>
                    </span>
                  </Button>
                );
              })}
            </div>
          </section>
        );
      })}
    </div>
  );
}
