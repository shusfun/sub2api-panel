import {useEffect, useRef, useState, type ComponentProps, type ReactNode, type Ref} from "react";
import {MICROS, moneyMicros, parseUsdToMicros} from "@/lib/money";
import {Input} from "./input";

export interface MoneyInputRules {
  allowNegative?: boolean;
  allowZero?: boolean;
  minMicros?: number;
  maxMicros?: number;
  required?: boolean;
}

/**
 * Formats an integer micro-USD value into a plain decimal string (never scientific notation)
 * suitable as an editable MoneyInput value.
 */
export function formatMicrosInput(micros: number | null | undefined): string {
  if (micros == null || !Number.isFinite(micros) || !Number.isSafeInteger(micros)) return "";
  if (micros === 0) return "0";
  const neg = micros < 0;
  const abs = Math.abs(micros);
  const whole = Math.floor(abs / MICROS);
  const frac = abs % MICROS;
  const sign = neg ? "-" : "";
  if (frac === 0) return `${sign}${whole}`;
  return `${sign}${whole}.${String(frac).padStart(6, "0").replace(/0+$/, "")}`;
}

/**
 * Keeps only decimal money characters: digits, at most one dot, and an optional leading minus sign.
 * Rejects scientific notation (`e`/`E`), currency symbols, spaces, and extra decimal points.
 */
export function sanitizeMoneyInput(raw: string, allowNegative = false): string {
  let out = "";
  let seenDot = false;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (ch >= "0" && ch <= "9") {
      out += ch;
    } else if (ch === "." && !seenDot) {
      seenDot = true;
      out += ch;
    } else if (ch === "-" && allowNegative && out.length === 0) {
      out += ch;
    }
  }
  return out;
}

export function validateMoneyMicros(
  raw: string,
  {
    allowNegative = false,
    allowZero = true,
    minMicros,
    maxMicros,
    required = false,
  }: MoneyInputRules = {},
): {micros: number | null; error: string} {
  const trimmed = raw.trim();
  if (!trimmed) {
    return {micros: null, error: required ? "请填写金额。" : ""};
  }
  const micros = parseUsdToMicros(trimmed, allowNegative);
  if (micros === null) {
    return {micros: null, error: "请输入有效的十进制金额（最多 6 位小数）。"};
  }
  if (!allowZero && micros === 0) {
    return {micros: null, error: "金额必须大于 0。"};
  }
  if (minMicros !== undefined && micros < minMicros) {
    return {micros: null, error: `金额不能小于 ${moneyMicros(minMicros)}。`};
  }
  if (maxMicros !== undefined && micros > maxMicros) {
    return {micros: null, error: `金额不能大于 ${moneyMicros(maxMicros)}。`};
  }
  return {micros, error: ""};
}

export type MoneyInputProps = Omit<
  ComponentProps<"input">,
  "type" | "inputMode" | "min" | "max" | "step" | "prefix" | "value" | "defaultValue" | "onChange"
> &
  MoneyInputRules & {
    ref?: Ref<HTMLInputElement>;
    value?: string;
    defaultValue?: string;
    defaultMicros?: number | null;
    prefix?: ReactNode;
    suffix?: ReactNode;
    endAddon?: ReactNode;
    onValueChange?: (raw: string, micros: number | null) => void;
    onMicrosChange?: (micros: number | null) => void;
  };

export function MoneyInput({
  ref,
  value,
  defaultValue,
  defaultMicros,
  allowNegative = false,
  allowZero = true,
  minMicros,
  maxMicros,
  required = false,
  prefix = "$",
  suffix,
  endAddon,
  onValueChange,
  onMicrosChange,
  autoComplete = "off",
  ...rest
}: MoneyInputProps) {
  const innerRef = useRef<HTMLInputElement | null>(null);
  const controlled = value !== undefined;
  const [innerValue, setInnerValue] = useState<string>(() => {
    if (defaultValue !== undefined) return sanitizeMoneyInput(defaultValue, allowNegative);
    if (defaultMicros !== undefined) return formatMicrosInput(defaultMicros);
    return "";
  });
  const currentValue = controlled ? value : innerValue;

  const setMergedRef = (node: HTMLInputElement | null) => {
    innerRef.current = node;
    if (typeof ref === "function") ref(node);
    else if (ref && "current" in ref) ref.current = node;
  };

  useEffect(() => {
    const el = innerRef.current;
    if (!el) return;
    const {error} = validateMoneyMicros(currentValue, {
      allowNegative,
      allowZero,
      minMicros,
      maxMicros,
      required,
    });
    el.setCustomValidity(error);
  }, [currentValue, allowNegative, allowZero, minMicros, maxMicros, required]);

  return (
    <Input
      {...rest}
      ref={setMergedRef}
      type="text"
      inputMode="decimal"
      autoComplete={autoComplete}
      prefix={prefix}
      suffix={suffix}
      endAddon={endAddon}
      required={required}
      value={currentValue}
      onChange={event => {
        const sanitized = sanitizeMoneyInput(event.currentTarget.value, allowNegative);
        const {micros, error} = validateMoneyMicros(sanitized, {
          allowNegative,
          allowZero,
          minMicros,
          maxMicros,
          required,
        });
        event.currentTarget.setCustomValidity(error);
        if (!controlled) setInnerValue(sanitized);
        onValueChange?.(sanitized, micros);
        onMicrosChange?.(micros);
      }}
    />
  );
}
