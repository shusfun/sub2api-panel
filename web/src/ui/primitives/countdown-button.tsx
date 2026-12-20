import {useEffect, useState, type ComponentProps} from "react";
import {Button} from "./button";

export function CountdownButton({
  countdown: externalCountdown,
  defaultSeconds = 60,
  idleLabel = "发送验证码",
  resendLabel = "重新发送",
  onTrigger,
  disabled,
  busy,
  onClick,
  type = "button",
  ...props
}: Omit<ComponentProps<typeof Button>, "children"> & {
  countdown?: number;
  defaultSeconds?: number;
  idleLabel?: string;
  resendLabel?: string;
  type?: "button" | "submit" | "reset";
  onTrigger?: () => Promise<number | void | false> | number | void | false;
}) {
  const [localSeconds, setLocalSeconds] = useState(0);
  const [sentOnce, setSentOnce] = useState(false);
  const seconds = externalCountdown ?? localSeconds;

  useEffect(() => {
    if (externalCountdown !== undefined || localSeconds <= 0) return;
    const timer = window.setInterval(() => setLocalSeconds(prev => Math.max(0, prev - 1)), 1000);
    return () => window.clearInterval(timer);
  }, [externalCountdown, localSeconds > 0]);

  return (
    <Button
      {...props}
      type={type}
      busy={busy}
      disabled={disabled || seconds > 0}
      onClick={async event => {
        onClick?.(event);
        if (!onTrigger || seconds > 0) return;
        const result = await onTrigger();
        if (result === false) return;
        setSentOnce(true);
        if (externalCountdown !== undefined) return;
        if (typeof result === "number" && Number.isFinite(result) && result > 0) {
          setLocalSeconds(Math.ceil(result));
        } else {
          setLocalSeconds(defaultSeconds);
        }
      }}
    >
      {seconds > 0 ? `${seconds}s` : sentOnce ? resendLabel : idleLabel}
    </Button>
  );
}
