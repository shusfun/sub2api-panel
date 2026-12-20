import {type ComponentProps} from "react";
import {cn} from "cn";
import {CountdownButton} from "./countdown-button";
import {Input} from "./input";

export function OtpInput({
  length = 6,
  countdown: externalCountdown,
  sendBusy,
  sendDisabled,
  sendLabel = "发送验证码",
  resendLabel = "重新发送",
  onSendCode,
  className,
  onChange,
  ...props
}: Omit<ComponentProps<typeof Input>, "type" | "maxLength" | "inputMode" | "endAddon"> & {
  length?: number;
  countdown?: number;
  sendBusy?: boolean;
  sendDisabled?: boolean;
  sendLabel?: string;
  resendLabel?: string;
  onSendCode?: () => Promise<number | void | false> | number | void | false;
}) {
  return (
    <Input
      {...props}
      inputMode="numeric"
      autoComplete={props.autoComplete ?? "one-time-code"}
      pattern={props.pattern ?? `[0-9]{${length}}`}
      maxLength={length}
      placeholder={props.placeholder ?? "0".repeat(length)}
      className={cn("weir-otp-input", className)}
      onChange={e => {
        const cleaned = e.currentTarget.value.replace(/\D+/g, "").slice(0, length);
        if (cleaned !== e.currentTarget.value) {
          e.currentTarget.value = cleaned;
        }
        onChange?.(e);
      }}
      endAddon={
        onSendCode ? (
          <CountdownButton
            size="xs"
            variant="outline"
            busy={sendBusy}
            disabled={props.disabled || sendDisabled}
            countdown={externalCountdown}
            idleLabel={sendLabel}
            resendLabel={resendLabel}
            onTrigger={onSendCode}
          />
        ) : undefined
      }
    />
  );
}
