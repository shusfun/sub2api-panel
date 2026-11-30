import {useEffect, useRef} from "react";
import type {AuthSimFrame, AuthVisualState} from "./auth-cloud-gl";

type Vec3 = [number, number, number];

type SwordPath = {
  p0: Vec3;
  p1: Vec3;
  p2: Vec3;
  p3: Vec3;
  phaseOffset: number;
  speedMul: number;
  length3D: number;
  swayAmp: number;
  swayFreq: number;
  tintDark: [number, number, number];
  tintLight: [number, number, number];
  inkDark: [number, number, number];
  inkLight: [number, number, number];
};

// 三才御剑阵：三条互异的 3D 空间三次贝塞尔曲线，从近景侧后方划出弧线穿云深入远山灭点
const SWORD_PATHS: SwordPath[] = [
  {
    // 主剑（清霜暖金芒）：左下近景优雅掠起，划宽弧俯冲入远山中谷
    p0: [-1.55, 0.98, 1.35],
    p1: [-0.28, 0.26, 2.75],
    p2: [0.16, -0.26, 6.20],
    p3: [0.02, -0.05, 13.8],
    phaseOffset: 0.04,
    speedMul: 1.0,
    length3D: 0.52,
    swayAmp: 0.055,
    swayFreq: 2.3,
    tintDark: [238, 206, 152],
    tintLight: [108, 128, 146],
    inkDark: [186, 208, 226],
    inkLight: [56, 68, 82],
  },
  {
    // 左翼伴剑（寒玉青芒）：左侧中景起势，贴着山岚拉出轻灵高弧切入左峰
    p0: [-1.85, 0.42, 1.85],
    p1: [-0.72, -0.34, 3.60],
    p2: [-0.28, -0.22, 7.10],
    p3: [-0.14, -0.09, 13.2],
    phaseOffset: 0.38,
    speedMul: 0.86,
    length3D: 0.44,
    swayAmp: 0.045,
    swayFreq: 2.9,
    tintDark: [176, 218, 222],
    tintLight: [92, 126, 134],
    inkDark: [152, 186, 204],
    inkLight: [64, 78, 92],
  },
  {
    // 右翼伴剑（苍岚月白）：下方近景昂扬穿云而起，回旋斜刺远山右峡
    p0: [-0.52, 1.28, 1.55],
    p1: [0.36, 0.14, 3.45],
    p2: [0.28, -0.18, 7.40],
    p3: [0.11, -0.04, 14.4],
    phaseOffset: 0.71,
    speedMul: 1.09,
    length3D: 0.46,
    swayAmp: 0.05,
    swayFreq: 2.6,
    tintDark: [216, 224, 236],
    tintLight: [112, 118, 130],
    inkDark: [168, 184, 206],
    inkLight: [70, 74, 86],
  },
];

function evalCubic(p0: Vec3, p1: Vec3, p2: Vec3, p3: Vec3, t: number): Vec3 {
  const u = 1 - t;
  const tt = t * t;
  const uu = u * u;
  const uuu = uu * u;
  const ttt = tt * t;
  const a = 3 * uu * t;
  const b = 3 * u * tt;
  return [
    uuu * p0[0] + a * p1[0] + b * p2[0] + ttt * p3[0],
    uuu * p0[1] + a * p1[1] + b * p2[1] + ttt * p3[1],
    uuu * p0[2] + a * p1[2] + b * p2[2] + ttt * p3[2],
  ];
}

function sampleSwordPos(path: SwordPath, t: number, elapsed: number): Vec3 {
  const base = evalCubic(path.p0, path.p1, path.p2, path.p3, t);
  const env = Math.sin(t * Math.PI);
  const sway = Math.sin(elapsed * path.swayFreq + t * 7.5 + path.phaseOffset * 9) * path.swayAmp * env;
  const lift = Math.cos(elapsed * (path.swayFreq * 0.7) + t * 5.0) * path.swayAmp * 0.55 * env;
  return [base[0] + sway, base[1] + lift, base[2]];
}

function mixRgb(a: [number, number, number], b: [number, number, number], k: number): [number, number, number] {
  return [
    a[0] + (b[0] - a[0]) * k,
    a[1] + (b[1] - a[1]) * k,
    a[2] + (b[2] - a[2]) * k,
  ];
}

function rgbaStr(c: [number, number, number], a: number) {
  return `rgba(${Math.round(c[0])}, ${Math.round(c[1])}, ${Math.round(c[2])}, ${Math.max(0, Math.min(1, a)).toFixed(3)})`;
}

export function AuthSwordCanvas({
  simRef,
  state,
}: {
  simRef: React.MutableRefObject<AuthSimFrame>;
  state: AuthVisualState;
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const stateRef = useRef(state);
  stateRef.current = state;

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let raf = 0;
    let running = !document.hidden;
    let lastNow = performance.now();
    let elapsed = 0;
    let mx = 0;
    let my = 0;
    let smoothSpeed = 0.145;
    let smoothDim = 1;
    let smoothDark = document.documentElement.classList.contains("dark") ? 1 : 0;
    const phases = SWORD_PATHS.map((p) => p.phaseOffset);

    function resize() {
      if (!canvas) return;
      const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
      const w = Math.max(1, Math.floor(window.innerWidth * dpr));
      const h = Math.max(1, Math.floor(window.innerHeight * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
    }

    function draw(now: number) {
      if (!ctx || !canvas) return;
      resize();
      const dt = Math.min(0.05, Math.max(0.001, (now - lastNow) * 0.001));
      lastNow = now;
      elapsed += dt;

      const cur = stateRef.current;
      const sim = simRef.current;
      const k = 1 - Math.exp(-dt * 4.8);

      mx += (sim.mouseX - mx) * k;
      my += (sim.mouseY - my) * k;

      const targetDark = document.documentElement.classList.contains("dark") ? 1 : 0;
      smoothDark += (targetDark - smoothDark) * (1 - Math.exp(-dt * 6));

      const targetSpeed =
        cur === "success" ? 0.42
        : cur === "submitting" ? 0.30
        : cur === "email" || cur === "otp" ? 0.19
        : cur === "password" ? 0.055
        : cur === "error" ? 0.08
        : 0.14;
      smoothSpeed += (targetSpeed - smoothSpeed) * k;

      const targetDim = cur === "password" ? 0.28 : cur === "error" ? 0.52 : cur === "success" ? 1.15 : 0.94;
      smoothDim += (targetDim - smoothDim) * k;

      const w = canvas.width;
      const h = canvas.height;
      ctx.clearRect(0, 0, w, h);

      // 窄屏隐藏左侧景深舞台，与 CSS 断点一致
      if (window.innerWidth <= 960) {
        if (running && !reduceMotion) raf = requestAnimationFrame(draw);
        return;
      }

      const zoom = sim.successProgress;
      const focal = Math.min(w, h) * (0.90 + zoom * 0.22);
      const vx = w * (0.37 - mx * 0.018);
      const vy = h * (0.39 - my * 0.014);

      const project = (pt: Vec3): {x: number; y: number; scale: number; z: number} => {
        const z = Math.max(0.35, pt[2] - zoom * 0.9);
        const scale = focal / z;
        const px = vx + (pt[0] - mx * 0.11) * scale;
        const py = vy + (pt[1] - my * 0.08) * scale;
        return {x: px, y: py, scale, z};
      };

      // 大气雾色（深色：冷夜山岚；浅色：宣纸米白）
      const fogColor: [number, number, number] = mixRgb([238, 236, 230], [34, 38, 46], smoothDark);
      const bladeLightBase: [number, number, number] = mixRgb([246, 248, 250], [232, 240, 248], smoothDark);
      const bladeDarkBase: [number, number, number] = mixRgb([72, 82, 94], [96, 110, 128], smoothDark);
      const bronzeBase: [number, number, number] = mixRgb([138, 108, 66], [198, 158, 98], smoothDark);
      const tasselBase: [number, number, number] = mixRgb([168, 52, 46], [202, 74, 62], smoothDark);

      for (let i = 0; i < SWORD_PATHS.length; i++) {
        const path = SWORD_PATHS[i];
        if (!reduceMotion) {
          phases[i] = (phases[i] + dt * smoothSpeed * path.speedMul) % 1;
        }
        const u = phases[i];

        // 缓动推进：近景掠过迅捷，远山云海里悠长消散
        const t = Math.pow(u, 0.92);
        const fadeIn = Math.min(1, u / 0.10);
        const fadeOut = u > 0.58 ? Math.max(0, 1 - (u - 0.58) / 0.42) : 1;
        const lifeAlpha = fadeIn * fadeOut * fadeOut * Math.min(1, smoothDim);
        if (lifeAlpha <= 0.01) continue;

        const pos = sampleSwordPos(path, t, elapsed);
        const posPrev = sampleSwordPos(path, Math.max(0, t - 0.008), elapsed);
        const dx3 = pos[0] - posPrev[0];
        const dy3 = pos[1] - posPrev[1];
        const dz3 = pos[2] - posPrev[2];
        const dLen = Math.hypot(dx3, dy3, dz3) || 1;
        const dir: Vec3 = [dx3 / dLen, dy3 / dLen, dz3 / dLen];

        // 真实 3D 剑尖与剑柄独立投影（自然透视缩短，告别假平移）
        const tip3D: Vec3 = [
          pos[0] + dir[0] * path.length3D * 0.62,
          pos[1] + dir[1] * path.length3D * 0.62,
          pos[2] + dir[2] * path.length3D * 0.62,
        ];
        const hilt3D: Vec3 = [
          pos[0] - dir[0] * path.length3D * 0.38,
          pos[1] - dir[1] * path.length3D * 0.38,
          pos[2] - dir[2] * path.length3D * 0.38,
        ];

        const center2D = project(pos);
        const tip2D = project(tip3D);
        const hilt2D = project(hilt3D);

        // 深度大气雾化系数（越深入远山越融入云岚）
        const fogK = Math.max(0, Math.min(0.84, (center2D.z - 2.0) / 8.8));
        const tint = mixRgb(path.tintLight, path.tintDark, smoothDark);
        const ink = mixRgb(path.inkLight, path.inkDark, smoothDark);
        const auraCol = mixRgb(tint, fogColor, fogK * 0.55);
        const inkCol = mixRgb(ink, fogColor, fogK * 0.65);

        // 1) 采样 28 个 3D 历史点，构建平滑弯曲的水墨 + 灵光剑气丝带
        const trailSteps = 28;
        const trailSpan = 0.19 + (cur === "submitting" || cur === "success" ? 0.08 : 0);
        const pts: {x: number; y: number; w: number; a: number}[] = [];
        for (let s = 0; s <= trailSteps; s++) {
          const frac = s / trailSteps;
          const st = Math.max(0, t - frac * trailSpan);
          const sp = project(sampleSwordPos(path, st, elapsed));
          const width = Math.max(0.6, sp.scale * 0.022 * Math.pow(1 - frac, 1.55));
          const alpha = Math.pow(1 - frac, 1.9) * lifeAlpha * (1 - fogK * 0.45);
          pts.push({x: sp.x, y: sp.y, w: width, a: alpha});
        }

        // 外层柔和宽水墨尾流（逐段平滑渐变，呈毛笔飞白质感）
        ctx.save();
        ctx.lineCap = "round";
        ctx.lineJoin = "round";
        for (let s = 0; s < pts.length - 1; s++) {
          const pA = pts[s];
          const pB = pts[s + 1];
          if (pA.a <= 0.005) continue;
          // 柔和雾化剑气外晕
          ctx.strokeStyle = rgbaStr(inkCol, pA.a * (smoothDark > 0.5 ? 0.24 : 0.20));
          ctx.lineWidth = pA.w * 2.8;
          ctx.beginPath();
          ctx.moveTo(pA.x, pA.y);
          ctx.lineTo(pB.x, pB.y);
          ctx.stroke();

          // 核心凌厉灵光丝线
          ctx.strokeStyle = rgbaStr(auraCol, pA.a * (smoothDark > 0.5 ? 0.62 : 0.48));
          ctx.lineWidth = Math.max(0.7, pA.w * 0.72);
          ctx.beginPath();
          ctx.moveTo(pA.x, pA.y);
          ctx.lineTo(pB.x, pB.y);
          ctx.stroke();
        }

        // 剑气逸散微粒（几颗随气流向后飘散的细小剑意墨点/星芒）
        for (let m = 1; m <= 5; m++) {
          const idx = Math.min(pts.length - 1, m * 4);
          const p = pts[idx];
          const jitterX = Math.sin(elapsed * 4.5 + i * 3 + m * 2.1) * p.w * 2.2;
          const jitterY = Math.cos(elapsed * 3.8 + i * 5 + m * 1.7) * p.w * 1.8;
          const r = Math.max(0.8, p.w * 0.34);
          ctx.fillStyle = rgbaStr(auraCol, p.a * 0.55);
          ctx.beginPath();
          ctx.arc(p.x + jitterX, p.y + jitterY, r, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.restore();

        // 2) 随轨迹真实弯曲甩尾的双股朱红剑穗（跟在剑柄后方 5 个采样点上）
        const tasselCol = mixRgb(tasselBase, fogColor, fogK * 0.72);
        const tasselWidth = Math.max(0.7, center2D.scale * 0.0055);
        for (let strand = 0; strand < 2; strand++) {
          ctx.save();
          ctx.strokeStyle = rgbaStr(tasselCol, lifeAlpha * (strand === 0 ? 0.78 : 0.48) * (1 - fogK * 0.3));
          ctx.lineWidth = strand === 0 ? tasselWidth : tasselWidth * 0.68;
          ctx.lineCap = "round";
          ctx.beginPath();
          ctx.moveTo(hilt2D.x, hilt2D.y);
          for (let kStep = 1; kStep <= 6; kStep++) {
            const st = Math.max(0, t - kStep * 0.0095);
            const sp = project(sampleSwordPos(path, st, elapsed));
            const flutter =
              Math.sin(elapsed * (8.5 + strand * 2.2) - kStep * 0.9 + i * 2) *
              (kStep * tasselWidth * 0.65);
            const dx = hilt2D.x - tip2D.x;
            const dy = hilt2D.y - tip2D.y;
            const dl = Math.hypot(dx, dy) || 1;
            const nx = -dy / dl;
            const ny = dx / dl;
            ctx.lineTo(sp.x + nx * flutter, sp.y + ny * flutter);
          }
          ctx.stroke();
          ctx.restore();
        }

        // 3) 修长凌厉古剑身（按 3D 投影长度与切线角绘制，带迎光/背光立体分面 + 古铜剑格）
        const swordLen2D = Math.hypot(tip2D.x - hilt2D.x, tip2D.y - hilt2D.y);
        if (swordLen2D > 1.5) {
          const ang = Math.atan2(tip2D.y - hilt2D.y, tip2D.x - hilt2D.x);
          const halfThick = Math.max(0.75, Math.min(center2D.scale * 0.0095, swordLen2D * 0.055));
          const guardPos = swordLen2D * 0.22;
          const guardHalf = halfThick * 2.55;

          const colLight = mixRgb(bladeLightBase, fogColor, fogK * 0.72);
          const colDark = mixRgb(bladeDarkBase, fogColor, fogK * 0.72);
          const colBronze = mixRgb(bronzeBase, fogColor, fogK * 0.75);

          ctx.save();
          ctx.translate(hilt2D.x, hilt2D.y);
          ctx.rotate(ang);

          // 剑身微弱流光外晕
          const glow = ctx.createLinearGradient(0, 0, swordLen2D, 0);
          glow.addColorStop(0, rgbaStr(auraCol, 0));
          glow.addColorStop(0.35, rgbaStr(auraCol, lifeAlpha * (smoothDark > 0.5 ? 0.30 : 0.16)));
          glow.addColorStop(1, rgbaStr(colLight, lifeAlpha * (smoothDark > 0.5 ? 0.55 : 0.28)));
          ctx.fillStyle = glow;
          ctx.beginPath();
          ctx.moveTo(guardPos, -halfThick * 2.6);
          ctx.lineTo(swordLen2D * 1.08, 0);
          ctx.lineTo(guardPos, halfThick * 2.6);
          ctx.closePath();
          ctx.fill();

          // 剑刃上侧迎光面
          ctx.fillStyle = rgbaStr(colLight, lifeAlpha * 0.94);
          ctx.beginPath();
          ctx.moveTo(guardPos, -halfThick);
          ctx.lineTo(swordLen2D, 0);
          ctx.lineTo(guardPos, 0);
          ctx.closePath();
          ctx.fill();

          // 剑刃下侧背光墨面
          ctx.fillStyle = rgbaStr(colDark, lifeAlpha * 0.92);
          ctx.beginPath();
          ctx.moveTo(guardPos, 0);
          ctx.lineTo(swordLen2D, 0);
          ctx.lineTo(guardPos, halfThick);
          ctx.closePath();
          ctx.fill();

          // 中脊锋芒高光线
          ctx.strokeStyle = rgbaStr([255, 255, 255], lifeAlpha * (1 - fogK * 0.7) * 0.82);
          ctx.lineWidth = Math.max(0.5, halfThick * 0.34);
          ctx.beginPath();
          ctx.moveTo(guardPos + 1, 0);
          ctx.lineTo(swordLen2D, 0);
          ctx.stroke();

          // 精致细长剑柄
          ctx.strokeStyle = rgbaStr(colDark, lifeAlpha * 0.9);
          ctx.lineWidth = Math.max(0.8, halfThick * 0.95);
          ctx.beginPath();
          ctx.moveTo(0, 0);
          ctx.lineTo(guardPos, 0);
          ctx.stroke();

          // 古铜小剑格（克制优雅，绝不臃肿）
          ctx.strokeStyle = rgbaStr(colBronze, lifeAlpha * 0.95);
          ctx.lineWidth = Math.max(1.0, halfThick * 0.85);
          ctx.lineCap = "round";
          ctx.beginPath();
          ctx.moveTo(guardPos - halfThick * 0.5, -guardHalf);
          ctx.quadraticCurveTo(guardPos + halfThick * 0.8, 0, guardPos - halfThick * 0.5, guardHalf);
          ctx.stroke();

          // 剑首微芒
          ctx.fillStyle = rgbaStr(colBronze, lifeAlpha * 0.92);
          ctx.beginPath();
          ctx.arc(0, 0, Math.max(0.9, halfThick * 0.85), 0, Math.PI * 2);
          ctx.fill();

          ctx.restore();
        }
      }

      if (running && !reduceMotion) {
        raf = requestAnimationFrame(draw);
      }
    }

    function onVis() {
      running = !document.hidden;
      if (running && !reduceMotion) {
        lastNow = performance.now();
        cancelAnimationFrame(raf);
        raf = requestAnimationFrame(draw);
      } else {
        cancelAnimationFrame(raf);
      }
    }

    document.addEventListener("visibilitychange", onVis);
    raf = requestAnimationFrame(draw);

    return () => {
      running = false;
      cancelAnimationFrame(raf);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [simRef]);

  return <canvas ref={canvasRef} className="auth-sword-canvas" aria-hidden="true" />;
}
