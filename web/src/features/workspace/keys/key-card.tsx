import type {MutableRefObject} from "react";
import {Activity, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {smartMoney} from "@/lib/format";
import type {keyGroup} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Button, CopyButton, InlineStack, MenuItem, MeterBar, MoreActions, PlanIdentity, Status, Switch, toast,
} from "@/ui";
import type {KeyItem} from "./index";

const keySecretSchema = z.object({key: z.string().min(1)});

export function KeyCard({
  row,
  group,
  admin,
  toggleBusy,
  clientBusy,
  deletionTrigger,
  onToggle,
  onInspect,
  onTransfer,
  onDelete,
}: {
  row: KeyItem;
  group?: z.infer<typeof keyGroup>;
  admin: boolean;
  toggleBusy: boolean;
  clientBusy: boolean;
  deletionTrigger: MutableRefObject<HTMLElement | null>;
  onToggle: (checked: boolean) => void;
  onInspect: () => void;
  onTransfer: (client: "magpie" | "ccswitch") => void;
  onDelete: () => void;
}) {
  return (
    <div className="key-card">
      <div className="key-card-head">
        <div className="key-card-title">
          <InlineStack density="compact" wrap>
            <strong>{row.name}</strong>
            <Status value={row.status} />
          </InlineStack>
          <div className="key-masked-pill">
            <span className="code-mono text-fine">{row.masked}</span>
            <CopyButton
              label={`复制 ${row.name}`}
              getText={async () => (await api(`/keys/${row.id}/secret`, keySecretSchema)).key}
              onCopied={() => toast(`已复制密钥「${row.name}」`)}
            />
          </div>
        </div>
        <Switch
          label={`${row.status === "active" ? "停用" : "启用"} ${row.name}`}
          checked={row.status === "active"}
          disabled={toggleBusy}
          onChange={onToggle}
        />
      </div>

      {row.group_id ? (
        <PlanIdentity
          item={{
            id: row.group_id,
            name: group?.name ?? `分组 #${row.group_id}`,
            platform: group?.platform,
            status: group?.status,
            rate_multiplier: group?.rate_multiplier,
            health: group?.health,
            health_score: group?.health_score,
          }}
        />
      ) : (
        <span className="muted text-fine">默认路由分组</span>
      )}

      <div className="key-card-well">
        <div className="key-card-metric">
          <span>今日扣费</span>
          <strong>{row.today_actual_cost === null ? "—" : smartMoney(row.today_actual_cost)}</strong>
        </div>
        <div className="key-card-metric">
          <span>累计扣费</span>
          <strong>{row.total_actual_cost === null ? "—" : smartMoney(row.total_actual_cost)}</strong>
        </div>
      </div>

      {row.quota > 0 && (
        <MeterBar size="sm" value={(row.quota_used / row.quota) * 100} label={`已用 ${smartMoney(row.quota_used)} / ${smartMoney(row.quota)}`} />
      )}

      <div className="key-card-foot">
        <InlineStack density="compact" wrap>
          <Button size="xs" variant="outline" onClick={onInspect}>编辑</Button>
          <Button size="xs" variant="ghost" onClick={() => navigateTo("usage", {user: admin ? "self" : undefined, key: row.id})}>
            <Activity aria-hidden />用量
          </Button>
        </InlineStack>
        <MoreActions
          label={row.name + " 的更多操作"}
          busy={clientBusy}
          onOpenChange={(open, trigger) => { if (open) deletionTrigger.current = trigger; }}
        >
          <MenuItem onSelect={() => onTransfer("magpie")}>导入到 Magpie</MenuItem>
          <MenuItem onSelect={() => onTransfer("ccswitch")}>导入到 CC Switch</MenuItem>
          <MenuItem tone="bad" onSelect={onDelete}><Trash2 aria-hidden />删除密钥</MenuItem>
        </MoreActions>
      </div>
    </div>
  );
}
