import {useEffect, useRef, type PointerEvent, type ReactNode} from "react";
import {CheckCircle2, Eye, Lock, Mail, ShieldAlert, ShieldCheck} from "lucide-react";
import authBgDark from "@/assets/auth-bg-dark.jpg";
import authBgLight from "@/assets/auth-bg-light.jpg";
import heroIdle from "@/assets/hero-idle.png";
import heroGuard from "@/assets/hero-guard.png";
import heroDash from "@/assets/hero-dash.png";
import heroBlock from "@/assets/hero-block.png";
import {ThemeControl} from "@/ui";
import {AuthCloudCanvas, type AuthSimFrame, type AuthVisualState} from "./auth-cloud-gl";
import {AuthSwordCanvas} from "./auth-sword-canvas";

export type {AuthVisualState};

type HeroPose = "idle" | "guard" | "dash" | "block";

type StateMeta = {
  badge: string;
  detail: string;
  tone: "neutral" | "accent" | "ok" | "bad";
  pose: HeroPose;
};

const stateMetaMap: Record<AuthVisualState, StateMeta> = {
  idle: {badge: "待命守候", detail: "浏览器密钥签名 · 端到端会话保护", tone: "neutral", pose: "idle"},
  email: {badge: "蓄势待发", detail: "云雾轻拂 · 准备签发账户挑战", tone: "accent", pose: "idle"},
  password: {badge: "垂笠护持", detail: "雾障合拢 · 凭据明文绝不落盘", tone: "accent", pose: "guard"},
  "password-visible": {badge: "微开核对", detail: "薄雾暂散 · 核对后请及时隐藏", tone: "accent", pose: "guard"},
  otp: {badge: "双重印鉴", detail: "正在核验 6 位动态一次性验证码", tone: "accent", pose: "guard"},
  submitting: {badge: "破雾鉴权中…", detail: "御剑蓄势 · 正在签发加密会话", tone: "accent", pose: "dash"},
  error: {badge: "遇阻卸力", detail: "校验未通过 · 请核对信息后重试", tone: "bad", pose: "block"},
  success: {badge: "破云入关", detail: "会话已建立 · 正在推入控制台", tone: "ok", pose: "dash"},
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
  onSuccessAnimationEnd,
  children,
}: {
  siteName: string;
  brand?: ReactNode;
  title: string;
  subtitle?: string;
  state: AuthVisualState;
  topActions?: ReactNode;
  footer?: ReactNode;
  onSuccessAnimationEnd?: () => void;
  children: ReactNode;
}) {
  const shellRef = useRef<HTMLDivElement>(null);
  const heroRigRef = useRef<HTMLDivElement>(null);
  const bgLayerRef = useRef<HTMLDivElement>(null);
  const foreLayerRef = useRef<HTMLDivElement>(null);
  const veilRef = useRef<HTMLDivElement>(null);
  const curtainRef = useRef<HTMLDivElement>(null);

  const stateRef = useRef<AuthVisualState>(state);
  stateRef.current = state;
  const endCbRef = useRef(onSuccessAnimationEnd);
  endCbRef.current = onSuccessAnimationEnd;

  const simRef = useRef<AuthSimFrame>({
    mouseX: 0,
    mouseY: 0,
    mistOpen: 0,
    surge: 0,
    errorPulse: 0,
    successProgress: 0,
  });

  const meta = stateMetaMap[state];

  // 单一连续物理时间轴：阻尼插值 + 弹簧卸力 + 伴飞古剑 Z 轴纵深远去 + 登录成功 1.15s 开屏转场
  useEffect(() => {
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let raf = 0;
    let lastNow = performance.now();
    let elapsed = 0;
    let prevState: AuthVisualState = stateRef.current;

    // 连续物理变量（全部阻尼插值，彻底消灭任何跳帧与硬切）
    let mx = 0;
    let my = 0;
    let heroX = 0;
    let heroY = 0;
    let heroScale = 1;
    let heroRot = 0;
    let recoilX = 0;
    let recoilVel = 0;
    let veilOpacity = 0;

    // 登录成功开屏转场计时
    let successTimer = 0;
    let successDone = false;

    function tick(now: number) {
      const dt = Math.min(0.05, Math.max(0.001, (now - lastNow) * 0.001));
      lastNow = now;
      elapsed += dt;

      const cur = stateRef.current;
      const sim = simRef.current;
      const k = 1 - Math.exp(-dt * 5.2);

      // 状态跳入 error 时注入一次弹簧向后卸力初速度
      if (cur === "error" && prevState !== "error") {
        recoilVel = -260;
      }
      if (cur !== "success") {
        successTimer = 0;
        successDone = false;
        sim.successProgress = 0;
      }
      prevState = cur;

      // 鼠标阻尼平滑
      mx += (sim.mouseX - mx) * k;
      my += (sim.mouseY - my) * k;

      // 弹簧物理更新卸力位移（stiffness=42, damping=9）
      const acc = -42 * recoilX - 9 * recoilVel;
      recoilVel += acc * dt;
      recoilX += recoilVel * dt;

      // 英雄目标位姿（常驻左下角，随表单状态丝滑过渡）
      let tx = 0;
      let ty = Math.sin(elapsed * 1.55) * 6.5;
      let ts = 1;
      let tr = Math.sin(elapsed * 1.1) * 0.8;
      let tVeil = 0;
      let heroOpacity = 1;

      if (cur === "email" || cur === "otp") {
        tx = 15;
        ty -= 9;
        ts = 1.03;
        tr = -2.2;
      } else if (cur === "password") {
        tx = -7;
        ty += 5;
        ts = 0.96;
        tr = 1.2;
        tVeil = 0.82;
      } else if (cur === "password-visible") {
        tx = 3;
        ts = 0.99;
        tr = 0;
        tVeil = 0.24;
      } else if (cur === "submitting") {
        tx = 24;
        ty -= 15;
        ts = 1.05;
        tr = -3.8;
      } else if (cur === "error") {
        tx = -11;
        ty += 4;
        ts = 0.97;
        tr = 3.5;
      }

      // 登录成功：1.15 秒开屏转场（英雄从左下角破雾沿 Z 轴深入远山 + 中景推进 + 淡入首页）
      if (cur === "success") {
        if (reduceMotion) {
          if (!successDone) {
            successDone = true;
            endCbRef.current?.();
          }
        } else {
          successTimer += dt;
          const p = Math.min(1, successTimer / 1.15);
          sim.successProgress = p;
          // 缓出三次曲线：前 0.72s 凌厉加速破雾飞入远山深处
          const flyP = Math.min(1, p / 0.78);
          const easeFly = 1 - Math.pow(1 - flyP, 3);
          const vw = window.innerWidth;
          const vh = window.innerHeight;
          tx = easeFly * vw * 0.29;
          ty = -easeFly * vh * 0.37 - Math.sin(flyP * Math.PI) * 32;
          ts = 1 - easeFly * 0.78; // 透视由 1.0 缩至 0.22 没入深山
          tr = -5.5 * easeFly;
          heroOpacity = flyP > 0.68 ? Math.max(0, 1 - (flyP - 0.68) / 0.32) : 1;

          // 后段（0.72 ~ 1.0）平滑溶入控制台底色，播完切进首页
          const curtainP = Math.max(0, (p - 0.68) / 0.32);
          if (curtainRef.current) {
            curtainRef.current.style.opacity = String(curtainP * curtainP);
          }
          if (p >= 1 && !successDone) {
            successDone = true;
            endCbRef.current?.();
          }
        }
      } else if (curtainRef.current) {
        curtainRef.current.style.opacity = "0";
      }

      const heroK = cur === "success" ? 1 - Math.exp(-dt * 12) : k;
      heroX += (tx - heroX) * heroK;
      heroY += (ty - heroY) * heroK;
      heroScale += (ts - heroScale) * heroK;
      heroRot += (tr - heroRot) * heroK;
      veilOpacity += (tVeil - veilOpacity) * k;

      // 应用到英雄 DOM（含前景视差 + 弹簧卸力）
      if (heroRigRef.current) {
        const px = heroX + recoilX + mx * -27;
        const py = heroY + my * -21;
        heroRigRef.current.style.transform = `translate3d(${px.toFixed(2)}px, ${py.toFixed(2)}px, 0) scale(${heroScale.toFixed(4)}) rotate(${heroRot.toFixed(2)}deg)`;
        heroRigRef.current.style.opacity = heroOpacity.toFixed(3);
      }

      // 前景密码护持薄雾
      if (veilRef.current) {
        veilRef.current.style.opacity = veilOpacity.toFixed(3);
        veilRef.current.style.transform = `translate3d(${(mx * -37).toFixed(1)}px, ${(my * -25).toFixed(1)}px, 0)`;
      }

      // 远景山岚与前景近山视差 + 登录成功中景镜头平滑推进
      const zoom = sim.successProgress;
      const bgScale = 1.015 + (cur === "password" ? 0.02 : 0) + zoom * 0.13;
      if (bgLayerRef.current) {
        bgLayerRef.current.style.transform = `translate3d(${(mx * -13).toFixed(1)}px, ${(my * -13).toFixed(1)}px, 0) scale(${bgScale.toFixed(4)})`;
      }
      if (foreLayerRef.current) {
        const foreScale = 1 + zoom * 0.18;
        foreLayerRef.current.style.transform = `translate3d(${(mx * -39).toFixed(1)}px, ${(my * -31 + zoom * 45).toFixed(1)}px, 0) scale(${foreScale.toFixed(4)})`;
      }

      if (!document.hidden && !reduceMotion) {
        raf = requestAnimationFrame(tick);
      }
    }

    function onVis() {
      if (!document.hidden && !reduceMotion) {
        lastNow = performance.now();
        cancelAnimationFrame(raf);
        raf = requestAnimationFrame(tick);
      } else {
        cancelAnimationFrame(raf);
      }
    }

    document.addEventListener("visibilitychange", onVis);
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, []);

  function handlePointerMove(event: PointerEvent<HTMLDivElement>) {
    const el = shellRef.current;
    if (!el || event.pointerType !== "mouse") return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    simRef.current.mouseX = ((event.clientX - rect.left) / rect.width) * 2 - 1;
    simRef.current.mouseY = ((event.clientY - rect.top) / rect.height) * 2 - 1;
  }

  function handlePointerLeave() {
    simRef.current.mouseX = 0;
    simRef.current.mouseY = 0;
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
      {/* Layer 1: 远景全幅山岚大背景 */}
      <div ref={bgLayerRef} className="auth-layer auth-layer-bg" aria-hidden="true">
        <img className="auth-bg-img auth-bg-img-dark" src={authBgDark} alt="" />
        <img className="auth-bg-img auth-bg-img-light" src={authBgLight} alt="" />
      </div>

      {/* Layer 2: 3D 空间弧线御剑与水墨剑气尾流（置于云雾层之下，形成真实穿云遮挡） */}
      <AuthSwordCanvas simRef={simRef} state={state} />

      {/* Layer 3: WebGL 多形态半透明动态水墨雾气（流过飞剑与山谷之上） */}
      <AuthCloudCanvas simRef={simRef} state={state} />

      {/* Layer 4: 左下角常驻国风英雄（4 套同画风原画平滑交叉淡入 + 连续物理状态机） */}
      <div className="auth-hero-stage" aria-hidden="true">
        <div ref={heroRigRef} className="auth-hero-rig" data-pose={meta.pose}>
          <img className="auth-hero-sprite" data-active={meta.pose === "idle" ? "true" : undefined} src={heroIdle} alt="" />
          <img className="auth-hero-sprite" data-active={meta.pose === "guard" ? "true" : undefined} src={heroGuard} alt="" />
          <img className="auth-hero-sprite" data-active={meta.pose === "dash" ? "true" : undefined} src={heroDash} alt="" />
          <img className="auth-hero-sprite" data-active={meta.pose === "block" ? "true" : undefined} src={heroBlock} alt="" />
        </div>
        {/* 密码聚焦时英雄身前缓缓聚拢的半透明护持薄雾 */}
        <div ref={veilRef} className="auth-hero-veil" />
      </div>

      {/* Layer 5: 前景近山剪影与精简状态印记 */}
      <div ref={foreLayerRef} className="auth-layer auth-layer-fore" aria-hidden="true">
        <svg className="auth-fore-svg" viewBox="0 0 1440 900" preserveAspectRatio="xMidYMax slice">
          <defs>
            <linearGradient id="auth-fore-ridge" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--auth-ridge-fore)" stopOpacity="0.58" />
              <stop offset="100%" stopColor="var(--auth-ridge-fore)" stopOpacity="0.92" />
            </linearGradient>
          </defs>
          <path
            d="M-80 835 C130 765, 290 815, 510 780 C710 748, 880 818, 1120 790 C1280 772, 1390 806, 1520 780 L1520 940 L-80 940 Z"
            fill="url(#auth-fore-ridge)"
          />
        </svg>

        <div className="auth-fore-stage">
          <div className="auth-float-card auth-float-auth" data-active={state !== "idle" ? "true" : undefined}>
            <span className="auth-float-icon"><StateIcon state={state} /></span>
            <div className="auth-float-copy">
              <span className="auth-float-title">网关鉴权 · {meta.badge}</span>
              <span className="auth-float-sub">{meta.detail}</span>
            </div>
          </div>
        </div>
      </div>

      {/* 前景 UI 交互层：登录成功时右侧卡片柔和退场让出全幅开屏转场 */}
      <div className="auth-ui-shell">
        <header className="auth-stage-topbar">
          <div className="auth-stage-top-left">{topActions}</div>
          <ThemeControl />
        </header>

        <main className="auth-stage-grid">
          <div className="auth-scene-caption" aria-hidden="true">
            <span className="auth-visual-brand">{siteName}</span>
            <span className="auth-visual-sep" />
            <span>云海御剑 · 统一多节点网关控制面</span>
          </div>

          <div className="auth-floating-card">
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
        </main>
      </div>

      {/* 开屏转场终幕柔和溶入层 */}
      <div ref={curtainRef} className="auth-transition-curtain" aria-hidden="true" />
    </div>
  );
}
