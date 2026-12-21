import {useId, useState, type ReactNode} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {getNavigationMode, navigatePath, type NavigationMode} from "@/lib/navigation";
import {useResource} from "@/lib/requests";
import {Button} from "../primitives/button";
import {ErrorLine, Feedback} from "./feedback";
import {Field} from "./field";
import {Form, FormActions, type FormErrors} from "./form";
import {HoldButton} from "../primitives/hold-button";
import {InsetGroup, InsetRow} from "./inset-group";
import {OtpInput} from "../primitives/otp-input";
import {Overlay} from "./overlay";
import {PasswordInput} from "../primitives/password-input";

const totpStatusSchema = z.object({
  enabled: z.boolean(),
  feature_enabled: z.boolean(),
  enabled_at: z.string().optional(),
});
const sessionStepUpSchema = z.object({
  mode: z.enum(["center", "standalone"]),
  step_up_enabled: z.boolean(),
});

export type StepUpTotpTarget = {
  statusPath: "/settings/totp" | "/user/totp/status";
  bindPath: "/settings?section=password" | "/profile";
  bindLabel: string;
};

export function resolveStepUpTotpTarget(mode: NavigationMode): StepUpTotpTarget {
  if (mode === "standalone") {
    return {
      statusPath: "/user/totp/status",
      bindPath: "/profile",
      bindLabel: "前往绑定验证器",
    };
  }
  return {
    statusPath: "/settings/totp",
    bindPath: "/settings?section=password",
    bindLabel: "前往绑定验证器",
  };
}

export type StepUpResolvedState = {
  targetMode: NavigationMode;
  target: StepUpTotpTarget;
  sessionLoading: boolean;
  sessionFailed: boolean;
  sessionReady: boolean;
  needTotp: boolean;
  totpLoading: boolean;
  totpFailed: boolean;
  totpBound: boolean;
  totpUnbound: boolean;
  readyToRenderForm: boolean;
};

export function resolveStepUpState({
  fallbackMode,
  sessionLoading,
  sessionError,
  sessionValue,
  totpLoading,
  totpError,
  totpValue,
  forceTotp = false,
}: {
  fallbackMode: NavigationMode;
  sessionLoading: boolean;
  sessionError?: string;
  sessionValue?: {mode: NavigationMode; step_up_enabled: boolean};
  totpLoading: boolean;
  totpError?: string;
  totpValue?: {enabled: boolean; feature_enabled: boolean};
  forceTotp?: boolean;
}): StepUpResolvedState {
  const sessionFailed = Boolean(sessionError) || (!sessionLoading && sessionValue === undefined);
  const resolvedSession = !sessionLoading && !sessionFailed ? sessionValue : undefined;
  const sessionReady = resolvedSession !== undefined;
  const targetMode: NavigationMode = resolvedSession?.mode ?? fallbackMode;
  const target = resolveStepUpTotpTarget(targetMode);
  // Strictly fail-closed: only skip TOTP when /session succeeded with step_up_enabled === false and forceTotp is false.
  const needTotp = forceTotp || (resolvedSession ? resolvedSession.step_up_enabled : true);

  const isTotpLoading = sessionReady && needTotp && totpLoading;
  const totpFailed = sessionReady && needTotp && (Boolean(totpError) || (!isTotpLoading && totpValue === undefined));
  const totpBound = sessionReady && needTotp && !isTotpLoading && !totpFailed && totpValue?.enabled === true;
  const totpUnbound = sessionReady && needTotp && !isTotpLoading && !totpFailed && totpValue?.enabled === false;
  const readyToRenderForm = sessionReady && (!needTotp || totpBound);

  return {
    targetMode,
    target,
    sessionLoading,
    sessionFailed,
    sessionReady,
    needTotp,
    totpLoading: isTotpLoading,
    totpFailed,
    totpBound,
    totpUnbound,
    readyToRenderForm,
  };
}

export function useTotpStatus(revision = 0, enabled = true, mode: NavigationMode = getNavigationMode()) {
  const {statusPath} = resolveStepUpTotpTarget(mode);
  return useResource(() => api(statusPath, totpStatusSchema), statusPath, enabled, revision);
}

export function resolveStepUpCopy({
  needTotp,
  title,
  confirmLabel,
  actionLabel,
}: {
  needTotp: boolean;
  title?: string;
  confirmLabel?: string;
  actionLabel?: string;
}): {title: string; confirmLabel: string} {
  const resolvedTitle = title ?? (needTotp ? "验证敏感变更" : "确认敏感变更");
  const resolvedConfirmLabel = confirmLabel
    ?? (actionLabel ? (needTotp ? `验证并${actionLabel}` : `确认并${actionLabel}`) : (needTotp ? "验证并继续" : "确认并继续"));
  return {title: resolvedTitle, confirmLabel: resolvedConfirmLabel};
}

export function StepUpDialog({
  open = true,
  title,
  description,
  labels,
  actionLabel,
  confirmLabel,
  requirePassword = false,
  forceTotp = false,
  critical = false,
  busy,
  error,
  fieldErrors,
  children,
  onClose,
  onConfirm,
}: {
  open?: boolean;
  title?: string;
  description?: ReactNode;
  labels?: readonly string[];
  actionLabel?: string;
  confirmLabel?: string;
  requirePassword?: boolean;
  forceTotp?: boolean;
  critical?: boolean;
  busy: boolean;
  error: string;
  fieldErrors?: FormErrors;
  children?: ReactNode;
  onClose: () => void;
  onConfirm: (payload: {totp: string; password: string}) => void;
}) {
  const [sessionRev, setSessionRev] = useState(0);
  const [totpRev, setTotpRev] = useState(0);
  const sessionStepUp = useResource(
    () => api("/session", sessionStepUpSchema),
    "step-up-session-flag",
    open,
    sessionRev,
  );
  const fallbackMode = getNavigationMode();
  const initialSessionLoading = !sessionStepUp || sessionStepUp.loading;
  const initialSessionFailed = Boolean(sessionStepUp?.error) || (!initialSessionLoading && sessionStepUp.value === undefined);
  const initialSessionValue = !initialSessionLoading && !initialSessionFailed ? sessionStepUp?.value : undefined;
  const initialSessionReady = initialSessionValue !== undefined;
  const initialTargetMode: NavigationMode = initialSessionValue?.mode ?? fallbackMode;
  const initialNeedTotp = forceTotp || (initialSessionValue ? initialSessionValue.step_up_enabled : true);

  const status = useTotpStatus(totpRev, open && initialSessionReady && initialNeedTotp, initialTargetMode);
  const {
    target: totpTarget,
    sessionLoading,
    sessionFailed,
    needTotp,
    totpLoading,
    totpFailed,
    totpBound,
    totpUnbound,
    readyToRenderForm,
  } = resolveStepUpState({
    fallbackMode,
    sessionLoading: initialSessionLoading,
    sessionError: sessionStepUp?.error,
    sessionValue: initialSessionValue,
    totpLoading: !status || status.loading,
    totpError: status?.error,
    totpValue: status?.value,
    forceTotp,
  });

  const formID = useId();
  const [totp, setTotp] = useState("");
  const [password, setPassword] = useState("");

  const canSubmit = readyToRenderForm && (!needTotp || /^\d{6}$/.test(totp)) && (!requirePassword || password.length > 0);
  const resolvedCopy = resolveStepUpCopy({
    needTotp,
    title,
    confirmLabel,
    actionLabel,
  });

  return (
    <Overlay
      open={open}
      title={resolvedCopy.title}
      onClose={onClose}
      busy={busy}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={busy} onClick={onClose}>取消</Button>
          {readyToRenderForm ? (
            critical ? (
              <HoldButton
                busy={busy}
                disabled={!canSubmit}
                onConfirm={() => onConfirm({totp: needTotp ? totp.trim() : "", password})}
              >
                {resolvedCopy.confirmLabel}
              </HoldButton>
            ) : (
              <Button form={formID} type="submit" busy={busy} disabled={!canSubmit}>
                {resolvedCopy.confirmLabel}
              </Button>
            )
          ) : totpUnbound ? (
            <Button
              onClick={() => {
                onClose();
                navigatePath(totpTarget.bindPath);
              }}
            >
              {totpTarget.bindLabel}
            </Button>
          ) : null}
        </FormActions>
      }
    >
      {description && <Feedback>{description}</Feedback>}
      {labels && labels.length > 0 && (
        <InsetGroup title="本次操作">
          {labels.map(label => <InsetRow key={label} label={label} />)}
        </InsetGroup>
      )}
      {sessionLoading ? (
        <Feedback>正在确认安全验证状态…</Feedback>
      ) : sessionFailed ? (
        <>
          <ErrorLine value={sessionStepUp?.error || "无法确认当前账号的两步验证状态，已阻止提交。"} />
          <Button size="sm" variant="outline" onClick={() => setSessionRev(v => v + 1)}>重试</Button>
        </>
      ) : needTotp ? (
        totpLoading ? (
          <Feedback>正在读取两步验证状态…</Feedback>
        ) : totpFailed ? (
          <>
            <ErrorLine value={status?.error || "无法读取两步验证状态，已阻止提交。"} />
            <Button size="sm" variant="outline" onClick={() => setTotpRev(v => v + 1)}>重试</Button>
          </>
        ) : totpBound ? (
          <Form
            id={formID}
            busy={busy}
            errors={fieldErrors}
            onSubmit={() => onConfirm({totp: totp.trim(), password})}
          >
            <Feedback>此操作需要两步验证动态码，验证通过后立即提交。</Feedback>
            {children}
            {requirePassword && (
              <Field label="当前登录密码" name="password">
                <PasswordInput
                  name="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={e => setPassword(e.currentTarget.value)}
                  required
                />
              </Field>
            )}
            <Field label="验证器 6 位验证码" name="totp">
              <OtpInput
                name="totp"
                autoFocus={!requirePassword}
                value={totp}
                onChange={e => setTotp(e.currentTarget.value)}
                required
              />
            </Field>
            <ErrorLine value={error} />
          </Form>
        ) : (
          <Feedback>此敏感操作需要两步验证动态码，当前账号尚未绑定验证器。</Feedback>
        )
      ) : (
        <Form
          id={formID}
          busy={busy}
          errors={fieldErrors}
          onSubmit={() => onConfirm({totp: "", password})}
        >
          {children}
          {requirePassword && (
            <Field label="当前登录密码" name="password">
              <PasswordInput
                name="password"
                autoFocus
                autoComplete="current-password"
                value={password}
                onChange={e => setPassword(e.currentTarget.value)}
                required
              />
            </Field>
          )}
          <ErrorLine value={error} />
        </Form>
      )}
    </Overlay>
  );
}
