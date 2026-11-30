import {useEffect, useRef} from "react";

export type AuthVisualState =
  | "idle"
  | "email"
  | "password"
  | "password-visible"
  | "otp"
  | "submitting"
  | "error"
  | "success";

export interface AuthSimFrame {
  mouseX: number;
  mouseY: number;
  mistOpen: number;
  surge: number;
  errorPulse: number;
  successProgress: number;
}

const VERT = `
attribute vec2 aPos;
varying vec2 vUv;
void main() {
  vUv = aPos * 0.5 + 0.5;
  gl_Position = vec4(aPos, 0.0, 1.0);
}
`;

// 原生 WebGL 清晰可见的多形态翻涌水墨云雾着色器（6 团不同形态与流向，全程速度积分 + 连续插值）
const FRAG = `
precision highp float;
varying vec2 vUv;
uniform vec2 uRes;
uniform float uPhase;
uniform vec2 uMouse;
uniform float uDark;
uniform vec3 uTint;
uniform float uMistOpen;
uniform float uSurge;
uniform float uZoom;

float hash(vec2 p) {
  return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453123);
}

float noise(vec2 p) {
  vec2 i = floor(p);
  vec2 f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  return mix(
    mix(hash(i + vec2(0.0, 0.0)), hash(i + vec2(1.0, 0.0)), u.x),
    mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), u.x),
    u.y
  );
}

float fbm(vec2 p) {
  float v = 0.0;
  float a = 0.52;
  mat2 rot = mat2(0.80, 0.60, -0.60, 0.80);
  for (int i = 0; i < 5; i++) {
    v += a * noise(p);
    p = rot * p * 2.02 + vec2(17.1, 9.2);
    a *= 0.5;
  }
  return v;
}

// 清晰带边缘卷曲纹理的水墨流云（非均匀灰雾）
vec2 cloudWisp(vec2 p, vec2 center, vec2 radii, float t, float seed, float speedX, float warp) {
  vec2 q = (p - center) / radii;
  // 水平流淌 + 轻微垂向翻涌
  vec2 flow = p * vec2(1.65, 2.35) + vec2(-t * speedX + seed, sin(t * 0.35 + seed) * 0.14);
  float n1 = fbm(flow);
  float n2 = fbm(flow * 1.55 + vec2(n1 * warp, -n1 * warp * 0.65));
  float d = length(q + (vec2(n1, n2) - 0.5) * 0.72);
  float mask = smoothstep(1.12, 0.18, d);
  float body = mask * smoothstep(0.32, 0.76, n2);
  // 云团顶部迎光边缘（用于立体明暗）
  float highlight = mask * smoothstep(0.46, 0.84, n2) * smoothstep(-0.3, 0.7, q.y);
  return vec2(body, highlight);
}

void main() {
  float aspect = uRes.x / max(uRes.y, 1.0);
  vec2 zoomCenter = vec2(0.36, 0.56);
  vec2 uv = mix(vUv, zoomCenter + (vUv - zoomCenter) * (1.0 - 0.15 * uZoom), uZoom);
  vec2 p = vec2(uv.x * aspect, uv.y);

  float spread = uMistOpen * 0.085;
  vec2 pFar = p + uMouse * vec2(-0.020, 0.014);
  vec2 pMid = p + uMouse * vec2(-0.048, 0.028);
  vec2 pNear = p + uMouse * vec2(-0.082, 0.045);

  // 6 团形态、长宽比、流速各异的半透明水墨流云与雾气
  // 1) 远山腰细长斜掠云带（左上）
  vec2 w1 = cloudWisp(pFar, vec2((0.20 - spread * 0.5) * aspect, 0.61), vec2(0.42 * aspect, 0.11), uPhase, 1.2, 0.24, 1.35);
  // 2) 中央山谷聚散团雾（偏中左，替代原来的圆点区域）
  vec2 w2 = cloudWisp(pMid, vec2((0.39 + spread * 0.6) * aspect, 0.48), vec2(0.34 * aspect, 0.16), uPhase, 4.9, 0.34, 1.55);
  // 3) 右中远岚飘带（轻抚登录卡左侧）
  vec2 w3 = cloudWisp(pFar, vec2((0.56 + spread * 0.4) * aspect, 0.56), vec2(0.30 * aspect, 0.12), uPhase, 8.3, 0.22, 1.30);
  // 4) 英雄脚下与身侧翻涌云团（密码聚焦时聚拢加浓）
  float guardBoost = max(-uMistOpen, 0.0);
  vec2 w4 = cloudWisp(pNear, vec2((0.17 + guardBoost * 0.05) * aspect, 0.24), vec2(0.38 * aspect, 0.15), uPhase, 12.7, 0.46, 1.50);
  // 5) 中下部宽阔云海翻涌带
  vec2 w5 = cloudWisp(pMid, vec2(0.42 * aspect, 0.20), vec2(0.56 * aspect, 0.17), uPhase, 17.4, 0.38, 1.45);
  // 6) 最底部前景流云（横向疾走，冲刺时翻涌加快）
  vec2 w6 = cloudWisp(pNear, vec2(0.54 * aspect, 0.07), vec2(0.68 * aspect, 0.13), uPhase, 23.1, 0.58 + uSurge * 0.35, 1.40);

  float farBody = clamp(w1.x * 0.85 + w3.x * 0.78, 0.0, 1.0);
  float farHi = clamp(w1.y + w3.y, 0.0, 1.0);

  float midBody = clamp(w2.x * 0.92 + w5.x * 0.88, 0.0, 1.0);
  float midHi = clamp(w2.y + w5.y, 0.0, 1.0);

  float nearBody = clamp(w4.x * (0.95 + guardBoost * 0.45) + w6.x * 0.92, 0.0, 1.0);
  float nearHi = clamp(w4.y + w6.y, 0.0, 1.0);

  float clearFade = 1.0 - smoothstep(0.52, 1.0, uZoom) * 0.48;
  farBody *= clearFade;
  midBody *= clearFade;
  nearBody *= clearFade;

  // 拉开清晰的明暗与水墨体积对比（不再隐身！）
  vec3 darkShadow = vec3(0.24, 0.27, 0.33);
  vec3 darkLit = vec3(0.68, 0.72, 0.79);
  vec3 lightShadow = vec3(0.75, 0.77, 0.80);
  vec3 lightLit = vec3(0.99, 0.99, 0.97);

  vec3 cShadow = mix(lightShadow, darkShadow, uDark);
  vec3 cLit = mix(lightLit, darkLit, uDark);

  // 月晕 / 晨曦方向光染色
  vec2 lightPos = vec2(0.28 * aspect, 0.62) + uMouse * vec2(-0.02, 0.015);
  float warmMask = exp(-length(p - lightPos) * 1.65);

  vec3 colFar = mix(cShadow, cLit, 0.45 + farHi * 0.55);
  colFar = mix(colFar, uTint, warmMask * (0.48 + uSurge * 0.22));

  vec3 colMid = mix(cShadow, cLit, 0.38 + midHi * 0.62);
  colMid = mix(colMid, uTint, warmMask * (0.36 + uSurge * 0.20));

  vec3 colNear = mix(cShadow, cLit, 0.30 + nearHi * 0.70);
  colNear = mix(colNear, uTint, warmMask * 0.24);

  float aFar = farBody * mix(0.66, 0.48, uDark);
  float aMid = midBody * mix(0.76, 0.58, uDark);
  float aNear = nearBody * mix(0.82, 0.68, uDark);

  vec3 col = colFar;
  float alpha = aFar;
  col = mix(col, colMid, aMid);
  alpha = clamp(alpha + aMid * (1.0 - alpha), 0.0, 0.92);
  col = mix(col, colNear, aNear);
  alpha = clamp(alpha + aNear * (1.0 - alpha), 0.0, 0.94);

  // 开屏推进时远山深处绽开清朗天光
  float deepLight = exp(-length(p - vec2(0.38 * aspect, 0.55)) * 2.5) * (0.06 + uSurge * 0.15 + uZoom * 0.38);
  col += uTint * deepLight;
  alpha = clamp(alpha + deepLight * 0.6, 0.0, 0.96);

  gl_FragColor = vec4(col, alpha);
}
`;

function compile(gl: WebGLRenderingContext, type: number, src: string) {
  const sh = gl.createShader(type);
  if (!sh) return null;
  gl.shaderSource(sh, src);
  gl.compileShader(sh);
  if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
    gl.deleteShader(sh);
    return null;
  }
  return sh;
}

export function AuthCloudCanvas({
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
    const gl = canvas.getContext("webgl", {alpha: true, premultipliedAlpha: false, antialias: false});
    if (!gl) return;

    const vs = compile(gl, gl.VERTEX_SHADER, VERT);
    const fs = compile(gl, gl.FRAGMENT_SHADER, FRAG);
    if (!vs || !fs) return;
    const prog = gl.createProgram();
    if (!prog) return;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;
    gl.useProgram(prog);

    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const aPos = gl.getAttribLocation(prog, "aPos");
    gl.enableVertexAttribArray(aPos);
    gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);

    const uRes = gl.getUniformLocation(prog, "uRes");
    const uPhase = gl.getUniformLocation(prog, "uPhase");
    const uMouse = gl.getUniformLocation(prog, "uMouse");
    const uDark = gl.getUniformLocation(prog, "uDark");
    const uTint = gl.getUniformLocation(prog, "uTint");
    const uMistOpen = gl.getUniformLocation(prog, "uMistOpen");
    const uSurge = gl.getUniformLocation(prog, "uSurge");
    const uZoom = gl.getUniformLocation(prog, "uZoom");

    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let raf = 0;
    let running = !document.hidden;
    let lastNow = performance.now();
    let phase = 0;
    let smoothX = 0;
    let smoothY = 0;
    let smoothDark = document.documentElement.classList.contains("dark") ? 1 : 0;
    let smoothSpeed = 0.78;
    let smoothMist = 0;
    let smoothSurge = 0;
    let tintR = 0.90;
    let tintG = 0.68;
    let tintB = 0.40;

    function resize() {
      if (!canvas || !gl) return;
      const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
      const w = Math.max(1, Math.floor(window.innerWidth * dpr));
      const h = Math.max(1, Math.floor(window.innerHeight * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
        gl.viewport(0, 0, w, h);
      }
    }

    function draw(now: number) {
      if (!gl || !canvas) return;
      resize();
      const dt = Math.min(0.05, Math.max(0.001, (now - lastNow) * 0.001));
      lastNow = now;

      const s = stateRef.current;
      const sim = simRef.current;
      const k = 1 - Math.exp(-dt * 4.5);

      const targetDark = document.documentElement.classList.contains("dark") ? 1 : 0;
      smoothDark += (targetDark - smoothDark) * (1 - Math.exp(-dt * 6));
      smoothX += (sim.mouseX - smoothX) * k;
      smoothY += (sim.mouseY - smoothY) * k;

      const targetSpeed = s === "submitting" || s === "success" ? 2.15 : s === "password" ? 0.36 : s === "email" || s === "otp" ? 1.15 : 0.78;
      smoothSpeed += (targetSpeed - smoothSpeed) * k;
      phase += dt * smoothSpeed;

      const targetMist = s === "password" ? -1 : s === "password-visible" ? -0.25 : s === "submitting" || s === "success" ? 1 : s === "email" || s === "otp" ? 0.45 : 0;
      smoothMist += (targetMist - smoothMist) * k;
      sim.mistOpen = smoothMist;

      const targetSurge = s === "submitting" || s === "success" ? 1 : s === "email" ? 0.35 : 0;
      smoothSurge += (targetSurge - smoothSurge) * k;
      sim.surge = smoothSurge;

      let tr = smoothDark > 0.5 ? 0.90 : 0.96;
      let tg = smoothDark > 0.5 ? 0.66 : 0.78;
      let tb = smoothDark > 0.5 ? 0.38 : 0.56;
      if (s === "error") {
        tr = 0.88; tg = 0.34; tb = 0.32;
      } else if (s === "success") {
        tr = 0.38; tg = 0.80; tb = 0.60;
      }
      tintR += (tr - tintR) * k;
      tintG += (tg - tintG) * k;
      tintB += (tb - tintB) * k;

      gl.clearColor(0, 0, 0, 0);
      gl.clear(gl.COLOR_BUFFER_BIT);
      gl.uniform2f(uRes, canvas.width, canvas.height);
      gl.uniform1f(uPhase, phase);
      gl.uniform2f(uMouse, smoothX, smoothY);
      gl.uniform1f(uDark, smoothDark);
      gl.uniform3f(uTint, tintR, tintG, tintB);
      gl.uniform1f(uMistOpen, smoothMist);
      gl.uniform1f(uSurge, smoothSurge);
      gl.uniform1f(uZoom, sim.successProgress);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);

      if (running && !reduceMotion) {
        raf = requestAnimationFrame(draw);
      }
    }

    function onVisibility() {
      running = !document.hidden;
      if (running && !reduceMotion) {
        lastNow = performance.now();
        cancelAnimationFrame(raf);
        raf = requestAnimationFrame(draw);
      } else {
        cancelAnimationFrame(raf);
      }
    }

    window.addEventListener("resize", resize);
    document.addEventListener("visibilitychange", onVisibility);
    resize();
    raf = requestAnimationFrame(draw);

    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", resize);
      document.removeEventListener("visibilitychange", onVisibility);
      gl.deleteBuffer(buf);
      gl.deleteProgram(prog);
      gl.deleteShader(vs);
      gl.deleteShader(fs);
    };
  }, [simRef]);

  return <canvas ref={canvasRef} className="auth-cloud-canvas" aria-hidden="true" />;
}
