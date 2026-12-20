import {useCallback, useEffect, useRef, useState, useSyncExternalStore, type ReactNode} from "react";
import {Badge, Feedback, Field, InlineStack, toast, type DirtyTracker} from "@/ui";
import {api, describeError} from "@/lib/http";
import {fleetCommandStatusSchema, type FleetCommandStatus} from "@/schemas/fleet-supply";

const TERMINAL_STATES = new Set(["succeeded", "failed", "expired", "cancelled"]);
const POLL_INTERVAL_MS = 1200;
const MAX_POLL_ATTEMPTS = 30;

export function useCommandPoller(siteName: string, onSucceeded: () => void) {
  const [command, setCommand] = useState<FleetCommandStatus | null>(null);
  const [polling, setPolling] = useState(false);
  const [pollError, setPollError] = useState("");
  const timerRef = useRef<number | null>(null);
  const activeIdRef = useRef("");
  const unmountedRef = useRef(false);
  const onSucceededRef = useRef(onSucceeded);
  onSucceededRef.current = onSucceeded;

  const stop = useCallback(() => {
    activeIdRef.current = "";
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setPolling(false);
  }, []);

  useEffect(() => {
    unmountedRef.current = false;
    return () => {
      unmountedRef.current = true;
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      activeIdRef.current = "";
    };
  }, []);

  const track = useCallback((commandId: string) => {
    stop();
    activeIdRef.current = commandId;
    setPollError("");
    setPolling(true);
    setCommand(null);

    let attempt = 0;
    const pollOnce = async () => {
      if (unmountedRef.current || activeIdRef.current !== commandId) return;
      attempt += 1;
      try {
        const res = await api(`/fleet/commands/${encodeURIComponent(commandId)}`, fleetCommandStatusSchema);
        if (unmountedRef.current || activeIdRef.current !== commandId) return;
        setCommand(res);
        if (TERMINAL_STATES.has(res.status)) {
          activeIdRef.current = "";
          setPolling(false);
          if (res.status === "succeeded") {
            toast(`已由 ${siteName} Gate 写入`);
            onSucceededRef.current();
          } else {
            const msg = res.error || (res.status === "expired" ? "指令已过期" : res.status === "cancelled" ? "指令已取消" : "Gate 执行失败");
            setPollError(msg);
            toast(msg, "error");
          }
          return;
        }
        if (attempt >= MAX_POLL_ATTEMPTS) {
          activeIdRef.current = "";
          setPolling(false);
          setPollError(`已提交指令，等待 ${siteName} Gate 回传超时，请稍后刷新查看。`);
          return;
        }
        timerRef.current = window.setTimeout(() => {
          void pollOnce();
        }, POLL_INTERVAL_MS);
      } catch (err) {
        if (unmountedRef.current || activeIdRef.current !== commandId) return;
        activeIdRef.current = "";
        setPolling(false);
        const msg = describeError(err);
        setPollError(`查询指令结果失败：${msg}`);
      }
    };

    void pollOnce();
  }, [siteName, stop]);

  const dismiss = useCallback(() => {
    stop();
    setCommand(null);
    setPollError("");
  }, [stop]);

  return {command, polling, pollError, track, dismiss};
}

export function CommandStatusBanner({
  siteName,
  command,
  polling,
  pollError,
}: {
  siteName: string;
  command: FleetCommandStatus | null;
  polling: boolean;
  pollError: string;
}) {
  if (pollError) {
    return <Feedback tone="error">{pollError}</Feedback>;
  }
  if (polling) {
    const label = command?.status === "running"
      ? `${siteName} Gate 正在写入…`
      : command?.status === "leased"
        ? `${siteName} Gate 已领取指令，正在执行…`
        : `已下发指令，等待 ${siteName} Gate 写入…`;
    return <Feedback>{label}</Feedback>;
  }
  if (command?.status === "succeeded") {
    return <Feedback tone="success">已由 {siteName} Gate 写入</Feedback>;
  }
  return null;
}

/** 仅在该字段自身的脏标记布尔值翻转时重渲染，避免输入过程中触发父表单重渲染或打断输入法。 */
export function DirtyField({
  tracker,
  fieldKey,
  label,
  hint,
  className,
  children,
}: {
  tracker: DirtyTracker;
  fieldKey: string;
  label: string;
  hint?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  const isDirty = useSyncExternalStore(
    tracker.subscribe,
    () => tracker.getDirtyKeys().includes(fieldKey),
    () => false,
  );
  return (
    <Field
      name={fieldKey}
      className={className}
      hint={hint}
      label={
        <InlineStack density="compact">
          <span>{label}</span>
          {isDirty && <Badge variant="soft" tone="warn">已修改</Badge>}
        </InlineStack>
      }
    >
      {children}
    </Field>
  );
}
