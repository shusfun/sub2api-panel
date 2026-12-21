import {useId, useState, type ReactNode} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {empty, tlsProfileSchema} from "@/schemas";
import {useAction} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, ConfirmDialog, EmptyState, ErrorLine, Field, FilterBar, Form, FormGrid, Input, Overlay,
  RefreshButton, RemoteTable, RowActions, Switch, TagInput, Textarea, WorkspaceStage, toast, useSiteKey, withSiteKey, type Column,
} from "@/ui";
import {joinNumbers, parseNumbers, validNumbers} from "./rule-helpers";

type Profile = z.infer<typeof tlsProfileSchema>;

export function TlsProfilesView({switcher}: {switcher: ReactNode}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("upstream-rules", siteKey).can("write");
  const [revision, revise] = useState(0);
  const [editing, setEditing] = useState<Profile | "new">();
  const [deleting, setDeleting] = useState<Profile>();
  const del = useAction();
  const refresh = () => revise(v => v + 1);

  const columns: Column<Profile>[] = [
    {
      id: "name",
      title: "档案",
      width: "primary",
      render: row => (
        <div>
          <strong className="compact-text" title={row.name}>{row.name}</strong>
          {row.description && <div className="muted text-fine">{row.description}</div>}
        </div>
      ),
    },
    {id: "ciphers", title: "加密套件", width: "number", align: "number", render: row => row.cipher_suites.length},
    {id: "curves", title: "曲线", width: "number", align: "number", hideWhenNarrow: true, render: row => row.curves.length},
    {id: "ext", title: "扩展", width: "number", align: "number", hideWhenNarrow: true, render: row => row.extensions.length},
    {id: "alpn", title: "ALPN", width: "text", hideWhenCompact: true, render: row => row.alpn_protocols.join(", ") || "—"},
    {id: "grease", title: "GREASE", width: "status", align: "center", hideWhenCompact: true, render: row => <Badge variant="soft" tone={row.enable_grease ? "ok" : "neutral"}>{row.enable_grease ? "开启" : "关闭"}</Badge>},
    ...(canWrite ? [{
      id: "actions",
      title: "操作",
      width: "action" as const,
      align: "end" as const,
      render: (row: Profile) => (
        <RowActions>
          <Button size="xs" variant="outline" onClick={() => setEditing(row)}>编辑</Button>
          <Button size="xs" variant="destructive" onClick={() => { del.clearError(); setDeleting(row); }}>删除</Button>
        </RowActions>
      ),
    }] : []),
  ];

  return (
    <>
      <WorkspaceStage flush>
        <FilterBar sticky>
          <div className="obs-filter-row">
            {switcher}
            <div className="obs-filter-spacer">
              <RefreshButton iconOnly size="default" variant="ghost" label="刷新档案" onClick={refresh} />
              {canWrite && <Button onClick={() => setEditing("new")}><Plus aria-hidden />新建档案</Button>}
            </div>
          </div>
        </FilterBar>
        <div className="swift-pane-table">
          <RemoteTable
            path="/admin/tls-fingerprint-profiles"
            schema={tlsProfileSchema}
            columns={columns}
            rowID={row => row.id}
            label="TLS 指纹档案"
            revision={revision}
            onRowClick={canWrite ? row => setEditing(row) : undefined}
            empty={<EmptyState title="没有 TLS 指纹档案" description="账号的防封控设置里可以选择这里创建的档案。" action={canWrite ? <Button size="sm" variant="outline" onClick={() => setEditing("new")}><Plus aria-hidden />新建档案</Button> : undefined} />}
          />
        </div>
      </WorkspaceStage>

      {editing && (
        <ProfileDialog
          key={editing === "new" ? "new" : editing.id}
          profile={editing === "new" ? undefined : editing}
          onClose={() => setEditing(undefined)}
          onSaved={() => { setEditing(undefined); toast("档案已保存"); refresh(); }}
        />
      )}
      <ConfirmDialog
        open={!!deleting}
        title="删除 TLS 指纹档案"
        description={`确定删除档案「${deleting?.name ?? ""}」吗？已引用该档案的账号需要重新选择。`}
        confirm="删除"
        critical
        busy={del.busy}
        error={del.error}
        onClose={() => { del.clearError(); setDeleting(undefined); }}
        onConfirm={() => void del.run(async () => {
          if (!deleting) return;
          await api(withSiteKey(`/admin/tls-fingerprint-profiles/${deleting.id}`, siteKey), empty, "DELETE");
          setDeleting(undefined);
          toast("档案已删除");
          refresh();
        })}
      />
    </>
  );
}

const numberFields = [
  ["cipher_suites", "加密套件"],
  ["curves", "曲线"],
  ["point_formats", "点格式"],
  ["signature_algorithms", "签名算法"],
  ["supported_versions", "支持版本"],
  ["key_share_groups", "密钥共享组"],
  ["psk_modes", "PSK 模式"],
  ["extensions", "扩展"],
] as const;

type NumberKey = (typeof numberFields)[number][0];

function ProfileDialog({profile, onClose, onSaved}: {profile?: Profile; onClose: () => void; onSaved: () => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const op = useAction();
  const [name, setName] = useState(profile?.name ?? "");
  const [description, setDescription] = useState(profile?.description ?? "");
  const [grease, setGrease] = useState(profile?.enable_grease ?? false);
  const [alpn, setAlpn] = useState<string[]>(profile?.alpn_protocols ?? []);
  const [lists, setLists] = useState<Record<NumberKey, string>>(() => Object.fromEntries(
    numberFields.map(([key]) => [key, joinNumbers(profile?.[key] ?? [])]),
  ) as Record<NumberKey, string>);

  return (
    <Overlay open title={profile ? "编辑 TLS 指纹档案" : "新建 TLS 指纹档案"} onClose={onClose} busy={op.busy} footer={
      <>
        <Button variant="outline" onClick={onClose}>取消</Button>
        <Button type="submit" form={formID} busy={op.busy}>保存档案</Button>
      </>
    }>
      <Form id={formID} busy={op.busy} onSubmit={() => void op.run(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) throw new Error("请填写档案名称");
        if (trimmedName.length > 100) throw new Error("档案名称不能超过 100 个字符");
        if (description.trim().length > 500) throw new Error("说明不能超过 500 个字符");
        if (alpn.length > 10) throw new Error("ALPN 协议最多添加 10 项");
        const parsed = {} as Record<NumberKey, number[]>;
        for (const [key, label] of numberFields) {
          parsed[key] = parseNumbers(lists[key]);
          if (!validNumbers(parsed[key], 0, 65535)) throw new Error(`${label} 需为 0-65535 的整数，用逗号分隔`);
        }
        const body = {
          name: trimmedName,
          description: description.trim() || null,
          enable_grease: grease,
          alpn_protocols: alpn,
          ...parsed,
        };
        if (profile) await api(withSiteKey(`/admin/tls-fingerprint-profiles/${profile.id}`, siteKey), tlsProfileSchema, "PUT", body);
        else await api(withSiteKey("/admin/tls-fingerprint-profiles", siteKey), tlsProfileSchema, "POST", body);
        onSaved();
      })}>
        <Field label="档案名称"><Input value={name} required maxLength={100} onChange={e => setName(e.target.value)} /></Field>
        <Field label="说明（可选）"><Input value={description} maxLength={500} onChange={e => setDescription(e.target.value)} /></Field>
        <Field label="启用 GREASE"><Switch hideLabel label="启用 GREASE" checked={grease} onChange={setGrease} /></Field>
        <Field label="ALPN 协议"><TagInput value={alpn} placeholder="如 h2、http/1.1，回车添加" onChange={setAlpn} /></Field>
        <FormGrid>
          {numberFields.map(([key, label]) => (
            <Field key={key} label={label}>
              <Textarea rows={2} value={lists[key]} placeholder="十进制数值，逗号分隔" onChange={e => setLists({...lists, [key]: e.target.value})} />
            </Field>
          ))}
        </FormGrid>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}
