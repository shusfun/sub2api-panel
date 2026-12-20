import {
  Activity, ClipboardList, DatabaseBackup, Layers3, Megaphone, Network,
  Puzzle, Server, Settings, ShieldCheck, SlidersHorizontal, Tag, Ticket, Waypoints,
} from "lucide-react";
import {canOperatorAny, canOperatorAt, type CenterSessionInfo} from "@/schemas";
import {buildHref, navigatePath, type WorkspaceID} from "@/app/route";
import {Button, Feedback} from "@/ui";
import {FleetPageHeader, FleetSectionHead} from "../shared";

type SystemLinkItem = {
  id: WorkspaceID;
  label: string;
  desc: string;
  icon: typeof Settings;
  adminOnly?: boolean;
  canAccess?: (session: CenterSessionInfo) => boolean;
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
      {id: "audit-logs", label: "操作审计", desc: "中控台只追加操作记录", icon: ClipboardList, canAccess: s => canOperatorAny(s, "audit.read")},
      {id: "risk-control", label: "风控与审计", desc: "内容风控与提示词审计", icon: ShieldCheck, adminOnly: true},
      {id: "backups", label: "备份与恢复", desc: "数据备份、导出与恢复", icon: DatabaseBackup},
    ],
  },
  {
    title: "平台与配置（旧入口过渡）",
    items: [
      {id: "site-settings", label: "站点设置", desc: "全局配置与更新器", icon: SlidersHorizontal, adminOnly: true},
      {id: "plugins", label: "内置插件", desc: "内置探针与巡检插件配置", icon: Puzzle, canAccess: s => canOperatorAt(s, "system.settings", "")},
      {id: "codes", label: "卡密与优惠", desc: "发码额度与历史记录", icon: Ticket, adminOnly: true},
      {id: "manage-announcements", label: "站点公告", desc: "公告管理与弹窗通知", icon: Megaphone, adminOnly: true},
      {id: "accounts", label: "旧上游账号", desc: "过渡期旧版账号工作区", icon: Server, adminOnly: true},
      {id: "groups", label: "旧调度分组", desc: "过渡期旧版分组工作区", icon: Layers3, adminOnly: true},
      {id: "channels", label: "渠道定价", desc: "过渡期旧版渠道定价", icon: Tag, adminOnly: true},
      {id: "proxies", label: "代理节点", desc: "出口代理测速与管理", icon: Network, adminOnly: true},
      {id: "upstream-rules", label: "上游规则", desc: "错误透传与 TLS 指纹", icon: Waypoints, adminOnly: true},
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
        const visible = group.items.filter(item =>
          item.canAccess ? item.canAccess(session) : (!item.adminOnly || session.admin),
        );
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
                    onClick={() => navigatePath(buildHref(item.id))}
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
