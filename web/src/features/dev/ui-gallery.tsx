import {useMemo, useRef, useState} from "react";
import {navigatePublic} from "@/app/route";
import {
  AreaTrend, Badge, Button, ChevronMorphIcon, ChoiceCards, CollapsibleSection, ConfirmDialog, CopyButton,
  CronField, DataCardGrid, DataTable, DetailHeader, EmptyState, EnableMorphIcon, EntityResult, EyeMorphIcon,
  Field, FilePicker, FilterMorphIcon, Form, FormGrid, GeoExitBadge, HeroStats, HoldButton, IdentityBadge,
  InlineStack, Input, InsetGroup, InsetRow, MappedDataCard, MaskedSecret, MiniBars, MiniPills, OtpInput,
  PasswordInput, PermissionPicker, PlayPauseIcon, PlusCloseMorphIcon, PublicLayout, QrCode, RefreshButton,
  RouteChain, SaveBar, ScopeSelect, SecretRevealDialog, Segmented, SortDirectionIcon, Sparkline, Stack,
  StageHeader, Status, Switch, Tabs, TagInput, ThemeControl, TodoList, ViewToggle, createDirtyTracker, toast,
  useListLayout, type Column, type HeroStatItem, type ScopeGroupOption, type ScopeSiteOption, type SiteScope,
  type TableSort, type TodoItem,
} from "@/ui";

type DemoState = "normal" | "zero" | "empty" | "loading";

type FleetSiteRow = {
  id: string;
  name: string;
  domain: string;
  deploy: string;
  health: "active" | "degraded" | "failed" | "unknown";
  profit7: number;
  margin: number;
  todayRev: number;
  requests: number;
  errorRate: number;
  version: string;
  drift: number;
  revSeries: number[];
  costSeries: number[];
  reqBars: number[];
};

const scopeSites: ScopeSiteOption[] = [
  {id: "hk-1", name: "caowo 主站", domain: "caowo.fun", health: "ok", tags: ["香港", "主站"]},
  {id: "tyo-1", name: "东京 01", domain: "tyo1.api-relay.net", health: "warn", tags: ["东京"]},
  {id: "sg-1", name: "新加坡 01", domain: "sg1.api-relay.net", health: "bad", tags: ["新加坡"]},
  {id: "la-1", name: "洛杉矶 01", domain: "la1.api-relay.net", health: "off", tags: ["洛杉矶"]},
];

const scopeGroups: ScopeGroupOption[] = [
  {id: "grp-asia", name: "亚太节点组", count: 3, health: "warn"},
  {id: "grp-us", name: "北美节点组", count: 1, health: "off"},
];

const fleetRows: FleetSiteRow[] = [
  {id: "hk-1", name: "caowo 主站", domain: "caowo.fun", deploy: "Docker Compose", health: "active", profit7: 1124, margin: 61, todayRev: 268, requests: 21840, errorRate: 0.4, version: "0.2.24", drift: 0, revSeries: [220, 260, 245, 290, 310, 280, 335], costSeries: [95, 102, 98, 110, 120, 108, 118], reqBars: [18, 22, 19, 25, 31, 28, 35, 42, 38, 40, 44, 51]},
  {id: "tyo-1", name: "东京 01", domain: "tyo1.api-relay.net", deploy: "systemd", health: "degraded", profit7: 486, margin: 48, todayRev: 142, requests: 12450, errorRate: 2.3, version: "0.2.23", drift: 2, revSeries: [140, 152, 130, 165, 148, 158, 142], costSeries: [72, 78, 70, 86, 79, 81, 82], reqBars: [11, 14, 10, 18, 20, 19, 17, 24, 21, 18, 16, 19]},
  {id: "sg-1", name: "新加坡 01", domain: "sg1.api-relay.net", deploy: "1Panel", health: "failed", profit7: 219, margin: 31, todayRev: 94, requests: 8120, errorRate: 8.4, version: "0.2.22", drift: 1, revSeries: [130, 124, 108, 95, 88, 92, 94], costSeries: [62, 65, 68, 69, 64, 67, 70], reqBars: [22, 20, 18, 14, 12, 11, 9, 13, 12, 8, 9, 11]},
];

const galleryPermissions = [
  {id: "accounts.read", label: "读取上游账号", category: "号池管理", scope: "scoped"},
  {id: "accounts.write", label: "修改上游账号", category: "号池管理", scope: "scoped"},
  {id: "settings.write", label: "修改站点设置", category: "系统治理", scope: "global"},
] as const;

const sampleNodes = [
  {id: 1, name: "claude-opus-edge", hops: ["claude-opus-4", "anthropic", "tokyo-01"], latency: 142},
  {id: 2, name: "gpt-4o-primary", hops: ["gpt-4o", "openai", "us-west-02"], latency: 219},
];

function moneyUSD(value: number): string {
  return (value < 0 ? "-$" : "$") + Math.abs(value).toLocaleString("en-US", {maximumFractionDigits: 0});
}

function UncontrolledDirtyDemo() {
  const tracker = useMemo(() => createDirtyTracker(), []);
  const renderCount = useRef(0);
  renderCount.current += 1;
  const defaults = useRef({name: "caowo 主站", rate: "0.10", limit: "60"});
  const nameRef = useRef<HTMLInputElement>(null);
  const rateRef = useRef<HTMLInputElement>(null);
  const limitRef = useRef<HTMLInputElement>(null);

  const handleReset = () => {
    if (nameRef.current) nameRef.current.value = defaults.current.name;
    if (rateRef.current) rateRef.current.value = defaults.current.rate;
    if (limitRef.current) limitRef.current.value = defaults.current.limit;
    tracker.clear();
  };

  return (
    <Form
      onSubmit={() => {
        const count = tracker.getSnapshot().count;
        defaults.current = {
          name: nameRef.current?.value ?? defaults.current.name,
          rate: rateRef.current?.value ?? defaults.current.rate,
          limit: limitRef.current?.value ?? defaults.current.limit,
        };
        tracker.clear();
        toast(`已保存 ${count} 项修改（输入容器未重渲染）`);
      }}
    >
      <InsetGroup
        title="浮动胶囊 SaveBar · 非重渲染编辑演示"
        actions={<Badge variant="soft" tone="info">输入容器渲染次数：{renderCount.current}</Badge>}
      >
        <InsetRow label="输入时仅底部胶囊更新，父容器不重渲染、不断输入法" vertical>
          <FormGrid cols={3}>
            <Field label="站点名称">
              <Input
                ref={nameRef}
                defaultValue={defaults.current.name}
                onChange={e => tracker.set("name", e.target.value, defaults.current.name)}
              />
            </Field>
            <Field label="账号倍率">
              <Input
                ref={rateRef}
                prefix="×"
                defaultValue={defaults.current.rate}
                onChange={e => tracker.set("rate", e.target.value, defaults.current.rate)}
              />
            </Field>
            <Field label="每分钟限流">
              <Input
                ref={limitRef}
                type="number"
                suffix="次/分"
                defaultValue={defaults.current.limit}
                onChange={e => tracker.set("limit", e.target.value, defaults.current.limit)}
              />
            </Field>
          </FormGrid>
        </InsetRow>
      </InsetGroup>
      <SaveBar tracker={tracker} onReset={handleReset} />
    </Form>
  );
}

export function UIGallery({siteName = "Sub2API", siteLogo}: {siteName?: string; siteLogo?: string}) {
  const [tab, setTab] = useState<"fleet" | "controls" | "forms" | "feedback">("fleet");
  const [demoState, setDemoState] = useState<DemoState>("normal");
  const [scope, setScope] = useState<SiteScope>({kind: "all"});
  const [layout, setLayout] = useListLayout("gallery-fleet-sites", "cards");
  const [selectedSite, setSelectedSite] = useState<string>("hk-1");

  const [choice, setChoice] = useState("pro");
  const [segment, setSegment] = useState<"day" | "hour">("day");
  const [eyeOpen, setEyeOpen] = useState(false);
  const [chevronOpen, setChevronOpen] = useState(false);
  const [playing, setPlaying] = useState(true);
  const [enabledMorph, setEnabledMorph] = useState(true);
  const [plusOpen, setPlusOpen] = useState(false);
  const [filterActive, setFilterActive] = useState(false);
  const [sortDir, setSortDir] = useState<"none" | "asc" | "desc">("asc");
  const [tableSort, setTableSort] = useState<TableSort | undefined>({id: "latency", dir: "asc"});
  const [cron, setCron] = useState("0 3 * * *");
  const [files, setFiles] = useState<File[]>([]);
  const [tags, setTags] = useState<string[]>(["10.0.0.0/8", "192.168.1.1"]);
  const [perms, setPerms] = useState<string[]>(["accounts.read"]);
  const [dirty, setDirty] = useState(true);
  const [confirmMode, setConfirmMode] = useState<"normal" | "critical">();
  const [miniView, setMiniView] = useState<"quota" | "usage">("quota");
  const [revealOpen, setRevealOpen] = useState(false);
  const [qrExpired, setQrExpired] = useState(false);

  const visibleFleetRows = useMemo<FleetSiteRow[]>(() => {
    if (demoState === "empty") return [];
    if (demoState === "zero") {
      return fleetRows.map(row => ({
        ...row,
        profit7: 0,
        margin: 0,
        todayRev: 0,
        requests: 0,
        errorRate: 0,
        drift: 0,
        revSeries: [0, 0, 0, 0, 0, 0, 0],
        costSeries: [0, 0, 0, 0, 0, 0, 0],
        reqBars: [0, 0, 0, 0, 0, 0],
      }));
    }
    return fleetRows;
  }, [demoState]);

  const fleetColumns = useMemo<Column<FleetSiteRow>[]>(() => [
    {id: "name", title: "站点", width: "primary", render: r => <div><div className="font-semibold">{r.name}</div><div className="muted text-fine">{r.domain} · {r.deploy}</div></div>, card: {slot: "title", render: r => r.name}},
    {id: "domain", title: "部署", width: "text", hideWhenNarrow: true, render: r => `${r.domain} · ${r.deploy}`, card: {slot: "subtitle", render: r => `${r.domain} · ${r.deploy}`}},
    {id: "health", title: "状态", width: "status", render: r => <Status value={r.health} />, card: {slot: "status"}},
    {id: "profit7", title: "7 天毛利", width: "number", align: "number", render: r => moneyUSD(r.profit7), card: {slot: "metric", tone: r => (r.profit7 > 0 ? "ok" : "muted")}},
    {id: "margin", title: "毛利率", width: "number", align: "number", render: r => `${r.margin}%`, card: {slot: "secondary"}},
    {id: "todayRev", title: "今日收入", width: "number", align: "number", render: r => moneyUSD(r.todayRev), card: {slot: "stat"}},
    {id: "requests", title: "请求", width: "number", align: "number", render: r => r.requests.toLocaleString("en-US"), card: {slot: "stat"}},
    {id: "errorRate", title: "错误率", width: "number", align: "number", render: r => `${r.errorRate}%`, card: {slot: "stat", tone: r => (r.errorRate > 3 ? "bad" : undefined)}},
    {id: "version", title: "版本", width: "short", render: r => <Badge variant="soft" tone={r.version === "0.2.24" ? "neutral" : "info"}>{r.version}</Badge>, card: {slot: "tag"}},
    {id: "drift", title: "配置", width: "status", render: r => (r.drift ? <Badge variant="soft" tone="warn">{r.drift} 项偏差</Badge> : <span className="muted">与模板一致</span>), card: {slot: "tag"}},
  ], []);

  const heroItems = useMemo<HeroStatItem[]>(() => {
    if (demoState === "empty") {
      return [
        {id: "profit", label: "毛利 · 近 7 天", value: null, hint: "等待站点 Gate 首次上报"},
        {id: "rev", label: "收入", value: null},
        {id: "cost", label: "账号成本", value: null},
        {id: "req", label: "请求", value: null},
      ];
    }
    if (demoState === "zero") {
      return [
        {id: "profit", label: "毛利 · 近 7 天", value: "$0", tone: "neutral", delta: {label: "0%", tone: "neutral"}, hint: "毛利率 0.0%", trend: [0, 0, 0, 0, 0, 0, 0]},
        {id: "rev", label: "收入", value: "$0", hint: "用户 $0 · 下游 $0"},
        {id: "cost", label: "账号成本", value: "$0", hint: "全部倍率已同步"},
        {id: "req", label: "请求", value: "0", hint: "错误率 0.0%"},
      ];
    }
    return [
      {id: "profit", label: "毛利 · 近 7 天", value: "$8,412", tone: "ok", delta: {label: "↑ 12.4%", tone: "ok"}, hint: "毛利率 58.2% · 已扣自用成本", trend: [82, 95, 78, 108, 97, 104, 112], trendTone: "ok"},
      {id: "rev", label: "收入", value: "$14,450", hint: "用户 $10,820 · 下游 $3,630"},
      {id: "cost", label: "账号成本", value: "$6,038", delta: {label: "多算约 $362", tone: "warn"}, hint: "11 个倍率未同步"},
      {id: "req", label: "请求", value: "16.4万", hint: "错误率 0.9% · 在线 31/32 站"},
    ];
  }, [demoState]);

  const todoItems = useMemo<TodoItem[]>(() => {
    if (demoState === "empty" || demoState === "zero") return [];
    return [
      {id: "err", tone: "bad", title: "新加坡 01 网关错误率 8.4%", description: "上游 429 激增，已自动切走 62% 流量", tags: ["新加坡 01"], actionLabel: "查看站点", onAction: () => toast("打开新加坡 01 详情")},
      {id: "rate", tone: "warn", title: "11 个账号倍率与上游实际不一致", description: "分布在 6 个站点；账号成本多算，利润被算低", tags: ["香港 01", "东京 01", "新加坡 01", "洛杉矶 01", "首尔 01"], actionLabel: "一键同步", onAction: () => toast("已进入倍率同步向导")},
      {id: "up", tone: "accent", title: "Sub2API 0.2.24 可升级", description: "26 个站点；已通过 Gate 读库兼容检查", tags: [], actionLabel: "安排升级", onAction: () => toast("已打开升级计划")},
    ];
  }, [demoState]);

  const sortedNodes = useMemo(() => {
    if (!tableSort) return sampleNodes;
    return [...sampleNodes].sort((a, b) => {
      const mul = tableSort.dir === "asc" ? 1 : -1;
      return tableSort.id === "latency" ? (a.latency - b.latency) * mul : a.name.localeCompare(b.name) * mul;
    });
  }, [tableSort]);

  return (
    <PublicLayout
      siteName={siteName}
      siteLogo={siteLogo}
      subtitle="方向 A · 明亮金融风设计系统与公共组件验收台"
      actions={
        <InlineStack>
          <ThemeControl />
          <Button size="sm" variant="outline" onClick={() => navigatePublic("login")}>返回登录</Button>
        </InlineStack>
      }
    >
      <DetailHeader
        backLabel="登录"
        title="UI 公共组件验收台"
        badges={<Badge variant="soft" tone="info">方向 A · 三层变量 · 奇数刻度</Badge>}
        actions={
          <InlineStack wrap>
            <ScopeSelect
              value={scope}
              sites={demoState === "empty" ? [] : scopeSites}
              groups={demoState === "empty" ? [] : scopeGroups}
              loading={demoState === "loading"}
              onChange={setScope}
            />
            <Segmented
              label="演示数据状态"
              value={demoState}
              options={[["normal", "正常"], ["zero", "全 0"], ["empty", "空"], ["loading", "加载中"]] as const}
              onChange={setDemoState}
            />
          </InlineStack>
        }
        onBack={() => navigatePublic("login")}
      />

      <Tabs
        label="画廊分区"
        value={tab}
        onChange={setTab}
        items={[
          {value: "fleet", label: "方向 A · 多站中控台组件"},
          {value: "controls", label: "形变图标与微图形"},
          {value: "forms", label: "表单与受控保存栏"},
          {value: "feedback", label: "状态枚举与凭证"},
        ]}
      />

      {tab === "fleet" && (
        <Stack>
          <HeroStats items={heroItems} loading={demoState === "loading"} />

          <InsetGroup title="需要你处理（TodoList）">
            <InsetRow label="按影响排序的待办清单" vertical>
              <TodoList items={todoItems} loading={demoState === "loading"} />
            </InsetRow>
          </InsetGroup>

          <InsetGroup title="轻量金融图表（AreaTrend / MiniBars / Sparkline）">
            <InsetRow label="收入成本、时段分布与行内趋势" vertical>
              <FormGrid cols={3}>
                <Field label="收入面积 + 成本虚线（AreaTrend）">
                  <AreaTrend
                    primary={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0, 0] : [220, 260, 245, 290, 310, 280, 335]}
                    secondary={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0, 0] : [95, 102, 98, 110, 120, 108, 118]}
                  />
                </Field>
                <Field label="近 12 小时分布（MiniBars）">
                  <MiniBars
                    values={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0, 0, 0] : [18, 22, 19, 25, 31, 28, 35, 42, 38, 40, 44, 51]}
                  />
                </Field>
                <Field label="行内趋势线（Sparkline）">
                  <InlineStack wrap>
                    <Sparkline values={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0] : [8, 12, 9, 15, 14, 18]} tone="ok" showArea />
                    <Sparkline values={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0] : [18, 14, 15, 11, 9, 7]} tone="bad" />
                    <Sparkline values={demoState === "empty" ? [] : demoState === "zero" ? [0, 0, 0, 0] : [10, 11, 9, 12, 11, 13]} tone="accent" />
                  </InlineStack>
                </Field>
              </FormGrid>
            </InsetRow>
          </InsetGroup>

          <InsetGroup
            title="表格与卡片双视图共用同一份 Column 定义（ViewToggle + useListLayout）"
            actions={<ViewToggle value={layout} onChange={setLayout} />}
          >
            <InsetRow label="视图切换自动记住本地偏好" vertical>
              {layout === "cards" ? (
                <DataCardGrid loading={demoState === "loading"} skeletonCount={3} empty={<EmptyState title="暂无站点" description="点击右上角配对新站点后即可管理。" />}>
                  {visibleFleetRows.map(row => (
                    <MappedDataCard
                      key={row.id}
                      row={row}
                      columns={fleetColumns}
                      extras={{
                        selected: selectedSite === row.id,
                        onClick: () => setSelectedSite(row.id),
                        chart: <AreaTrend primary={row.revSeries} secondary={row.costSeries} />,
                      }}
                    />
                  ))}
                </DataCardGrid>
              ) : (
                <DataTable
                  label="示例站点列表"
                  columns={fleetColumns}
                  rows={visibleFleetRows}
                  rowID={row => row.id}
                  activeRowID={selectedSite}
                  onRowClick={row => setSelectedSite(row.id)}
                  empty={<EmptyState title="暂无站点" description="点击右上角配对新站点后即可管理。" />}
                />
              )}
            </InsetRow>
          </InsetGroup>

          <UncontrolledDirtyDemo />
        </Stack>
      )}

      {tab === "controls" && (
        <Stack>
          <InsetGroup title="情境舱头与调度微图形">
            <StageHeader title="调度池总览" meta={<Status value="healthy" />} actions={<RefreshButton size="xs" onClick={() => toast("刷新微动效已触发")} />} />
            <InsetRow label="流向拓扑链（RouteChain）"><RouteChain nodes={["claude-opus-4", "anthropic-pool", "tokyo-edge-01"]} /></InsetRow>
            <InsetRow label="出口地理胶囊（GeoExitBadge）"><GeoExitBadge countryCode="JP" country="日本" city="东京" ip="203.0.113.42" /></InsetRow>
            <InsetRow label="石板铭牌（IdentityBadge）"><InlineStack wrap><IdentityBadge name="admin@example.test" meta="主管理员" tone="accent" /><IdentityBadge name="tokyo-relay-01" meta="正常运行" tone="ok" /></InlineStack></InsetRow>
            <InsetRow label="微胶囊与行内反馈">
              <InlineStack wrap>
                <MiniPills label="视角切换" value={miniView} options={[["quota", "配额水位"], ["usage", "今日用量"]] as const} onChange={setMiniView} />
                <EntityResult result={{tone: "ok", text: miniView === "quota" ? "配额探测正常 · 142 ms" : "今日调用 1,284 次"}} />
              </InlineStack>
            </InsetRow>
          </InsetGroup>

          <InsetGroup title="单 SVG 连续路径形变图标">
            <InsetRow label="全部状态切换图标">
              <InlineStack wrap>
                <Button size="icon" variant="outline" title="眼睛形变" aria-label="切换眼睛形变" aria-pressed={eyeOpen} onClick={() => setEyeOpen(v => !v)}><EyeMorphIcon open={eyeOpen} /></Button>
                <Button size="icon" variant="outline" title="折叠形变" aria-label="切换折叠形变" aria-expanded={chevronOpen} onClick={() => setChevronOpen(v => !v)}><ChevronMorphIcon open={chevronOpen} /></Button>
                <Button size="icon" variant="outline" title="播放暂停" aria-label="切换播放暂停" aria-pressed={playing} onClick={() => setPlaying(v => !v)}><PlayPauseIcon active={playing} /></Button>
                <Button size="icon" variant="outline" title="启停形变" aria-label="切换启停形变" aria-pressed={enabledMorph} onClick={() => setEnabledMorph(v => !v)}><EnableMorphIcon enabled={enabledMorph} /></Button>
                <Button size="icon" variant="outline" title="排序翻转" aria-label="切换排序方向" onClick={() => setSortDir(d => d === "none" ? "asc" : d === "asc" ? "desc" : "none")}><SortDirectionIcon direction={sortDir} /></Button>
                <Button size="icon" variant="outline" title="加号叉号" aria-label="切换加号与叉号" aria-pressed={plusOpen} onClick={() => setPlusOpen(v => !v)}><PlusCloseMorphIcon open={plusOpen} /></Button>
                <Button size="icon" variant="outline" title="筛选态" aria-label="切换筛选态" aria-pressed={filterActive} onClick={() => setFilterActive(v => !v)}><FilterMorphIcon active={filterActive} /></Button>
                <CopyButton value="sub2api-panel-morph-check" label="测试复制形变" />
              </InlineStack>
            </InsetRow>
          </InsetGroup>

          <InsetGroup title="可排序数据表与按钮语义">
            <DataTable
              label="示例调度节点"
              rows={sortedNodes}
              rowID={row => row.id}
              sort={tableSort}
              onSort={setTableSort}
              columns={[
                {id: "name", title: "节点名称", width: "primary", sortable: true, render: row => <IdentityBadge name={row.name} />},
                {id: "route", title: "路由链路", width: "text", render: row => <RouteChain nodes={row.hops} />},
                {id: "latency", title: "首字延迟 (ms)", width: "number", align: "number", sortable: true, render: row => <span className="weir-digits">{row.latency} ms</span>},
              ]}
            />
            <InsetRow label="按钮层级与高危按住确认">
              <InlineStack wrap>
                <Button size="sm">主操作</Button>
                <Button size="sm" variant="outline">描边次级</Button>
                <Button size="sm" variant="ghost">幽灵按钮</Button>
                <Button size="sm" variant="destructive" onClick={() => setConfirmMode("normal")}>删除确认</Button>
                <Button size="sm" variant="danger-outline" onClick={() => setConfirmMode("critical")}>高危确认</Button>
                <HoldButton size="sm" onConfirm={() => toast("高危长按 1 秒确认通过", "warn")}>长按重置</HoldButton>
              </InlineStack>
            </InsetRow>
          </InsetGroup>

          <CollapsibleSection title="分段控件折叠面板" summary="点击展开">
            <Segmented label="时间粒度" value={segment} options={[["day", "按日聚合"], ["hour", "按小时明细"]] as const} onChange={setSegment} />
          </CollapsibleSection>
        </Stack>
      )}

      {tab === "forms" && (
        <Form onSubmit={() => { setDirty(false); toast("示例配置已保存"); }}>
          <InsetGroup title="定时周期与选择卡">
            <InsetRow label="执行计划" hint={`当前表达式：${cron}`} vertical><CronField value={cron} onChange={next => { setCron(next); setDirty(true); }} /></InsetRow>
            <InsetRow label="选择套餐方案" vertical>
              <ChoiceCards
                label="选择套餐方案"
                value={choice}
                columns={3}
                onChange={v => { setChoice(v); setDirty(true); }}
                options={[
                  {value: "payg", title: "按量钱包", meta: "免月费", description: "按实际 Token 实时结算"},
                  {value: "pro", title: "专业订阅组", meta: "$29 / 月", description: "含每日窗口配额与高优先级路由"},
                  {value: "team", title: "团队专属池", meta: "$99 / 月", description: "独立账号池隔离与并发保障"},
                ]}
              />
            </InsetRow>
          </InsetGroup>
          <InsetGroup title="组合输入、多值胶囊与权限树">
            <InsetRow label="常用表单输入组合" vertical>
              <FormGrid>
                <Field label="单次预算上限"><Input type="number" suffix="USD" defaultValue="50" onChange={() => setDirty(true)} /></Field>
                <Field label="连接凭据"><PasswordInput defaultValue="sk-demo-credential-token" toggleLabel="示例凭据" onChange={() => setDirty(true)} /></Field>
                <Field label="动态验证码"><OtpInput onSendCode={() => { toast("测试验证码已发送"); return 60; }} /></Field>
                <Field label="白名单网段"><TagInput value={tags} onChange={next => { setTags(next); setDirty(true); }} /></Field>
              </FormGrid>
            </InsetRow>
            <InsetRow label="文件上传" vertical><FilePicker accept="image/png,.json" multiple maxBytes={5 * 1024 * 1024} value={files} onChange={next => { setFiles(next); setDirty(true); }} /></InsetRow>
            <InsetRow label="分类权限选择器" vertical><PermissionPicker permissions={galleryPermissions} value={perms} onChange={next => { setPerms(next); setDirty(true); }} /></InsetRow>
            <InsetRow label="模拟未保存改动"><Switch label="模拟未保存改动" checked={dirty} onChange={setDirty} /></InsetRow>
          </InsetGroup>
          <SaveBar dirty={dirty} dirtyCount={dirty ? 3 : 0} onReset={() => setDirty(false)} />
        </Form>
      )}

      {tab === "feedback" && (
        <Stack>
          <InsetGroup title="全域统一状态语义（Status）">
            <InsetRow label="正常 / 预警 / 异常">
              <InlineStack wrap>
                <Status value="active" /><Status value="healthy" /><Status value="running" />
                <Status value="degraded" /><Status value="failed" /><Status value="revoked" /><Status value="skipped_idle" />
              </InlineStack>
            </InsetRow>
          </InsetGroup>
          <InsetGroup title="掩码凭证与二维码">
            <InsetRow label="掩码密钥与一次性弹窗">
              <InlineStack wrap>
                <MaskedSecret masked="sk-panel****9f2a" getSecret={() => "sk-panel-demo-secret-9f2a"} />
                <Button size="sm" variant="outline" onClick={() => setRevealOpen(true)}>预览明文弹窗</Button>
              </InlineStack>
            </InsetRow>
            <InsetRow label="二维码衬底与过期遮罩">
              <InlineStack wrap>
                <QrCode value="https://panel.example.com/verify" alt="示例二维码" expired={qrExpired} onRefresh={() => setQrExpired(false)} />
                <Switch label="模拟过期" checked={qrExpired} onChange={setQrExpired} />
              </InlineStack>
            </InsetRow>
          </InsetGroup>
          <InsetGroup title="空状态引导"><EmptyState title="暂无匹配的观测样本" description="调整筛选范围后即可在此查看明细。" action={<Button size="sm" variant="outline" onClick={() => toast("已触发探测")}>立即探测</Button>} /></InsetGroup>
        </Stack>
      )}

      <ConfirmDialog
        open={confirmMode !== undefined}
        title={confirmMode === "critical" ? "清空并重置核心数据" : "删除单条记录"}
        description={confirmMode === "critical" ? "高危中断操作需按住确认键满 1 秒后才会执行。" : "常规删除采用幽灵取消配红色描边确认按钮。"}
        confirm={confirmMode === "critical" ? "确认重置" : "删除记录"}
        critical={confirmMode === "critical"}
        busy={false}
        error=""
        onClose={() => setConfirmMode(undefined)}
        onConfirm={() => { toast(confirmMode === "critical" ? "高危确认已完成" : "常规删除已完成"); setConfirmMode(undefined); }}
      />

      <SecretRevealDialog
        open={revealOpen}
        title="管理访问密钥已生成"
        label="管理访问密钥"
        value="s2p_admin_live_98a7bc65d4e3f210"
        onClose={() => setRevealOpen(false)}
      />
    </PublicLayout>
  );
}
