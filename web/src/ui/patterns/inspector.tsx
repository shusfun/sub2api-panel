import {useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode} from "react";
import {Dialog} from "@base-ui/react/dialog";
import {ChevronDown, ChevronUp, X} from "lucide-react";
import {Button} from "../primitives/button";
import {FormBoundary} from "./form";

const INSPECTOR_WIDTH_KEY = "panel-inspector-width-v1";
const MIN_INSPECTOR_WIDTH = 340;
const MAX_INSPECTOR_WIDTH = 760;

function readSavedWidth(): number | null {
  try {
    const raw = localStorage.getItem(INSPECTOR_WIDTH_KEY);
    if (!raw) return null;
    const parsed = Number(raw);
    if (Number.isFinite(parsed) && parsed >= MIN_INSPECTOR_WIDTH && parsed <= MAX_INSPECTOR_WIDTH) {
      return Math.round(parsed);
    }
  } catch {
    // ignore storage errors
  }
  return null;
}

function useWideDesktop() {
  const [wide, setWide] = useState(() => typeof window === "undefined" || window.innerWidth >= 1201);
  useEffect(() => {
    const query = window.matchMedia("(min-width: 1201px)");
    const sync = () => setWide(query.matches);
    sync();
    query.addEventListener("change", sync);
    return () => query.removeEventListener("change", sync);
  }, []);
  return wide;
}

export function Inspector({
  open,
  title,
  subtitle,
  badge,
  actions,
  onClose,
  onPrev,
  onNext,
  busy,
  children,
}: {
  open: boolean;
  title: ReactNode;
  subtitle?: ReactNode;
  badge?: ReactNode;
  actions?: ReactNode;
  onClose: () => void;
  onPrev?: () => void;
  onNext?: () => void;
  busy?: boolean;
  children: ReactNode;
}) {
  const wide = useWideDesktop();
  const asideRef = useRef<HTMLElement>(null);
  const [dragging, setDragging] = useState(false);

  const applyStageWidth = useCallback((width: number | null) => {
    const stage = asideRef.current?.closest<HTMLElement>(".swift-stage");
    if (!stage) return;
    if (width === null) {
      stage.style.removeProperty("--weir-inspector-width");
    } else {
      stage.style.setProperty("--weir-inspector-width", `${width}px`);
    }
  }, []);

  useEffect(() => {
    if (!open || !wide) return;
    const saved = readSavedWidth();
    if (saved !== null) applyStageWidth(saved);
    return () => applyStageWidth(null);
  }, [open, wide, applyStageWidth]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented && !busy && wide) {
        if (document.querySelector('.overlay[role="dialog"], .overlay[role="alertdialog"]')) return;
        onClose();
      } else if (event.altKey && event.key === "ArrowUp" && onPrev) {
        event.preventDefault();
        onPrev();
      } else if (event.altKey && event.key === "ArrowDown" && onNext) {
        event.preventDefault();
        onNext();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy, wide, onClose, onPrev, onNext]);

  function startResize(event: ReactPointerEvent<HTMLDivElement>) {
    if (!asideRef.current) return;
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = asideRef.current.getBoundingClientRect().width;
    const stageRect = asideRef.current.closest<HTMLElement>(".swift-stage")?.getBoundingClientRect();
    const dynamicMax = stageRect ? Math.min(MAX_INSPECTOR_WIDTH, Math.max(MIN_INSPECTOR_WIDTH, Math.round(stageRect.width * 0.62))) : MAX_INSPECTOR_WIDTH;
    setDragging(true);
    let latest = Math.round(startWidth);

    const onMove = (moveEvent: PointerEvent) => {
      const next = Math.max(MIN_INSPECTOR_WIDTH, Math.min(dynamicMax, Math.round(startWidth + (startX - moveEvent.clientX))));
      latest = next;
      applyStageWidth(next);
    };
    const onUp = () => {
      setDragging(false);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      try {
        localStorage.setItem(INSPECTOR_WIDTH_KEY, String(latest));
      } catch {
        // ignore storage errors
      }
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }

  function resetWidth() {
    applyStageWidth(null);
    try {
      localStorage.removeItem(INSPECTOR_WIDTH_KEY);
    } catch {
      // ignore storage errors
    }
  }

  if (!open) return null;

  const header = (
    <header className="swift-inspector-head">
      <div className="swift-inspector-title-wrap">
        <div className="swift-inspector-title-row">
          <h2 className="swift-inspector-title">{title}</h2>
          {badge}
        </div>
        {subtitle !== undefined && <div className="swift-inspector-subtitle">{subtitle}</div>}
      </div>
      <div className="swift-inspector-controls">
        {actions}
        {(onPrev || onNext) && (
          <div className="swift-inspector-step" role="group" aria-label="切换上下条">
            <Button variant="ghost" size="icon-xs" title="上一项 (Alt+↑)" aria-label="上一项" disabled={!onPrev || busy} onClick={onPrev}>
              <ChevronUp />
            </Button>
            <Button variant="ghost" size="icon-xs" title="下一项 (Alt+↓)" aria-label="下一项" disabled={!onNext || busy} onClick={onNext}>
              <ChevronDown />
            </Button>
          </div>
        )}
        <Button variant="ghost" size="icon-xs" title="关闭检查器" aria-label="关闭检查器" disabled={busy} onClick={onClose}>
          <X />
        </Button>
      </div>
    </header>
  );

  if (wide) {
    return (
      <aside
        ref={asideRef}
        className="swift-inspector"
        data-resizing={dragging || undefined}
        aria-label={typeof title === "string" ? `${title} 检查器` : "详情检查器"}
      >
        <div
          className="swift-inspector-resizer"
          role="separator"
          aria-orientation="vertical"
          aria-label="拖拽调整检查器宽度（双击重置）"
          title="拖拽调整宽度，双击重置"
          onPointerDown={startResize}
          onDoubleClick={resetWidth}
        >
          <span className="swift-inspector-resizer-pill" aria-hidden />
        </div>
        {header}
        <div className="swift-inspector-body">
          <FormBoundary>{children}</FormBoundary>
        </div>
      </aside>
    );
  }

  return (
    <Dialog.Root open={open} onOpenChange={next => { if (!next && !busy) onClose(); }}>
      <Dialog.Portal>
        <Dialog.Backdrop className="overlay-backdrop" />
        <Dialog.Popup className="swift-sheet" aria-label={typeof title === "string" ? title : "详情检查器"}>
          <div className="weir-sheet-handle" aria-hidden />
          {header}
          <div className="swift-inspector-body">
            <FormBoundary>{children}</FormBoundary>
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
