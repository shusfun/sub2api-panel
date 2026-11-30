import {useRef, type PointerEvent, type ReactNode} from "react";
import {Activity, CheckCircle2, Eye, Lock, Mail, ShieldAlert, ShieldCheck, Waypoints} from "lucide-react";
import authCoreDark from "@/assets/auth-core-dark.jpg";
import authCoreLight from "@/assets/auth-core-light.jpg";
import {ThemeControl} from "@/ui";

export type AuthVisualState =
  | "idle"
  | "email"
  | "password"
  | "password-visible"
  | "otp"
  | "submitting"
  | "error"
  | "success";

type StateMeta = {
  badge: string;
  detail: string;
  tone: "neutral" | "accent" | "ok" | "bad";
};

const stateMetaMap: Record<AuthVisualState, StateMeta> = {
  idle: {badge: "待机就绪", detail: "浏览器密钥签名 · 端到端会话保护", tone: "neutral"},
  email: {badge: "识别身份", detail: "正在准备账户挑战与会话签名", tone: "accent"},
  password: {badge: "隐私掩码保护", detail: "凭据仅经 TLS 加密验证，明文不落盘", tone: "accent"},
  "password-visible": {badge: "明文核对态", detail: "当前密码可见，确认后请及时隐藏", tone: "accent"},
  otp: {badge: "双重动态验证", detail: "正在校验 6 位动态一次性验证码", tone: "accent"},
  submitting: {badge: "网关鉴权中…", detail: "正在签发加密会话并同步控制面", tone: "accent"},
  error: {badge: "校验未通过", detail: "请检查凭据或提示信息后重试", tone: "bad"},
  success: {badge: "会话已建立", detail: "鉴权通过，正在进入统一控制台", tone: "ok"},
};

function StateIcon({state}: {state: AuthVisualState}) {
  switch (state) {
    case "email":
      return <Mail aria-hidden />;
    case "password-visible":
      return <Eye aria-hidden />;
    case "otp":
    case "submitting":
      return <ShieldCheck aria-hidden />;
    case "error":
      return <ShieldAlert aria-hidden />;
    case "success":
      return <CheckCircle2 aria-hidden />;
    default:
      return <Lock aria-hidden />;
  }
}

export function AuthParallaxShell({
  siteName,
  brand,
  title,
  subtitle,
  state,
  topActions,
  footer,
  children,
}: {
  siteName: string;
  brand?: ReactNode;
  title: string;
  subtitle?: string;
  state: AuthVisualState;
  topActions?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
}) {
  const shellRef = useRef<HTMLDivElement>(null);
  const meta = stateMetaMap[state];

  function handlePointerMove(event: PointerEvent<HTMLDivElement>) {
    const el = shellRef.current;
    if (!el || event.pointerType !== "mouse") return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const nx = ((event.clientX - rect.left) / rect.width) * 2 - 1;
    const ny = ((event.clientY - rect.top) / rect.height) * 2 - 1;
    el.style.setProperty("--px", nx.toFixed(3));
    el.style.setProperty("--py", ny.toFixed(3));
  }

  function handlePointerLeave() {
    const el = shellRef.current;
    if (!el) return;
    el.style.setProperty("--px", "0");
    el.style.setProperty("--py", "0");
  }

  return (
    <div
      ref={shellRef}
      className="auth-parallax-shell"
      data-state={state}
      data-tone={meta.tone}
      onPointerMove={handlePointerMove}
      onPointerLeave={handlePointerLeave}
    >
      <aside className="auth-stage-visual" aria-hidden="true">
        {/* Layer 1: 远景精密点阵与状态环境光晕 (0.3x) */}
        <div className="auth-layer auth-layer-far">
          <div className="auth-grid-dots" />
          <div className="auth-ambient-glow" />
        </div>

        {/* Layer 2: 中远景定制网关硬件核心图 (0.7x) */}
        <div className="auth-layer auth-layer-core">
          <div className="auth-core-frame">
            <img className="auth-core-img auth-core-img-dark" src={authCoreDark} alt="" />
            <img className="auth-core-img auth-core-img-light" src={authCoreLight} alt="" />
            <div className="auth-core-ring" />
          </div>
        </div>

        {/* Layer 3: 中景业务状态浮层元件 (1.2x) */}
        <div className="auth-layer auth-layer-cards">
          <div className="auth-float-card auth-float-auth" data-active={state !== "idle" ? "true" : undefined}>
            <span className="auth-float-icon"><StateIcon state={state} /></span>
            <div className="auth-float-copy">
              <span className="auth-float-title">网关鉴权 · {meta.badge}</span>
              <span className="auth-float-sub">{meta.detail}</span>
            </div>
          </div>

          <div className="auth-float-card auth-float-route">
            <span className="auth-float-icon"><Waypoints aria-hidden /></span>
            <div className="auth-float-copy">
              <span className="auth-float-title">多节点号池路由</span>
              <span className="auth-float-dots">
                <i className="auth-plat-dot" data-plat="anthropic" />
                <i className="auth-plat-dot" data-plat="openai" />
                <i className="auth-plat-dot" data-plat="gemini" />
                <span>统一控制面调度</span>
              </span>
            </div>
          </div>

          <div className="auth-float-card auth-float-health">
            <span className="auth-float-icon"><Activity aria-hidden /></span>
            <div className="auth-float-copy">
              <span className="auth-float-title">巡检与实时账本</span>
              <span className="auth-float-sub">渠道健康守卫 · 自动对账</span>
            </div>
          </div>
        </div>

        {/* Layer 4: 前景精密刻度游标 (1.8x) */}
        <div className="auth-layer auth-layer-fore">
          <span className="auth-reticle auth-reticle-tl" />
          <span className="auth-reticle auth-reticle-tr" />
          <span className="auth-reticle auth-reticle-bl" />
          <span className="auth-reticle auth-reticle-br" />
        </div>

        <div className="auth-visual-foot">
          <span className="auth-visual-brand">{siteName}</span>
          <span className="auth-visual-sep" />
          <span>统一多节点网关控制面</span>
        </div>
      </aside>

      <main className="auth-stage-main">
        <header className="auth-stage-topbar">
          <div className="auth-stage-top-left">{topActions}</div>
          <ThemeControl />
        </header>

        <div className="auth-stage-center">
          <div className="auth-form-panel">
            <div className="auth-form-head">
              {brand}
              <div className="auth-form-titles">
                <h1>{title}</h1>
                {subtitle && <p>{subtitle}</p>}
              </div>
            </div>
            <div className="auth-form-body">{children}</div>
            {footer}
          </div>
        </div>
      </main>
    </div>
  );
}
