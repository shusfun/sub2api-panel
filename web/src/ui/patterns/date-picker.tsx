import {useState} from "react";
import {Popover} from "@base-ui/react/popover";
import {DayPicker} from "react-day-picker";
import {zhCN} from "react-day-picker/locale";
import "react-day-picker/style.css";
import {Calendar, Clock, X} from "lucide-react";
import {cn} from "cn";
import {Button} from "../primitives/button";
import {useFieldControl} from "./field";

function pad(n: number) {
  return String(n).padStart(2, "0");
}

function formatDatePart(d: Date) {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function formatTimePart(d: Date, withSeconds: boolean) {
  return withSeconds ? `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}` : `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function parseDateValue(raw: string): Date | undefined {
  const datePart = raw.trim().slice(0, 10);
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(datePart);
  if (!m) return undefined;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return Number.isNaN(d.getTime()) ? undefined : d;
}

function extractTimeValue(raw: string, withSeconds: boolean): string {
  const idx = raw.indexOf("T");
  if (idx < 0) return withSeconds ? "00:00:00" : "00:00";
  const part = raw.slice(idx + 1).trim();
  if (withSeconds) {
    if (/^\d{2}:\d{2}:\d{2}$/.test(part)) return part;
    if (/^\d{2}:\d{2}$/.test(part)) return `${part}:00`;
    return "00:00:00";
  }
  return /^\d{2}:\d{2}/.test(part) ? part.slice(0, 5) : "00:00";
}

function formatDisplay(raw: string, mode: "date" | "datetime") {
  if (!raw.trim()) return "";
  if (mode === "datetime") return raw.replace("T", " ");
  return raw.slice(0, 10);
}

export type DatePreset = {
  label: string;
  resolve: () => string;
};

function offsetDate(days: number) {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return formatDatePart(d);
}

function offsetDateTime(hours: number, withSeconds = false) {
  const d = new Date(Date.now() + hours * 3600 * 1000);
  return `${formatDatePart(d)}T${formatTimePart(d, withSeconds)}`;
}

export const expiryDatePresets: DatePreset[] = [
  {label: "7 天后", resolve: () => offsetDate(7)},
  {label: "30 天后", resolve: () => offsetDate(30)},
  {label: "90 天后", resolve: () => offsetDate(90)},
  {label: "1 年后", resolve: () => offsetDate(365)},
];

export const expiryDateTimePresets: DatePreset[] = [
  {label: "24 小时后", resolve: () => offsetDateTime(24)},
  {label: "7 天后", resolve: () => offsetDateTime(24 * 7)},
  {label: "30 天后", resolve: () => offsetDateTime(24 * 30)},
  {label: "90 天后", resolve: () => offsetDateTime(24 * 90)},
];

export const pastDateTimePresets: DatePreset[] = [
  {label: "此刻", resolve: () => offsetDateTime(0)},
  {label: "1 小时前", resolve: () => offsetDateTime(-1)},
  {label: "今天 00:00", resolve: () => `${formatDatePart(new Date())}T00:00`},
  {label: "昨天此时", resolve: () => offsetDateTime(-24)},
];

export const rangeStartPresets: DatePreset[] = [
  {label: "今天", resolve: () => offsetDate(0)},
  {label: "7 天前", resolve: () => offsetDate(-6)},
  {label: "30 天前", resolve: () => offsetDate(-29)},
  {
    label: "本月 1 日",
    resolve: () => {
      const now = new Date();
      return formatDatePart(new Date(now.getFullYear(), now.getMonth(), 1));
    },
  },
];

export const rangeEndPresets: DatePreset[] = [
  {label: "今天", resolve: () => offsetDate(0)},
  {label: "昨天", resolve: () => offsetDate(-1)},
];

export function DatePicker({
  value,
  defaultValue = "",
  onChange,
  mode = "date",
  withSeconds = false,
  min,
  max,
  presets,
  name,
  id,
  required,
  disabled,
  clearable,
  placeholder,
  className,
}: {
  value?: string;
  defaultValue?: string;
  onChange?: (next: string) => void;
  mode?: "date" | "datetime";
  withSeconds?: boolean;
  min?: string;
  max?: string;
  presets?: DatePreset[];
  name?: string;
  id?: string;
  required?: boolean;
  disabled?: boolean;
  clearable?: boolean;
  placeholder?: string;
  className?: string;
}) {
  const controlled = value !== undefined;
  const [inner, setInner] = useState(defaultValue);
  const [open, setOpen] = useState(false);
  const current = controlled ? value : inner;
  const field = useFieldControl({id, name});
  const allowClear = clearable ?? !required;

  const selectedDate = parseDateValue(current);
  const minDate = min ? parseDateValue(min) : undefined;
  const maxDate = max ? parseDateValue(max) : undefined;
  const timeVal = extractTimeValue(current, withSeconds);
  const [month, setMonth] = useState<Date>(() => selectedDate ?? new Date());

  function commit(next: string) {
    if (!controlled) setInner(next);
    field.clearError?.();
    onChange?.(next);
  }

  function handleSelectDay(day: Date | undefined) {
    if (!day) return;
    const dateStr = formatDatePart(day);
    if (mode === "datetime") {
      const nextTime = current ? timeVal : formatTimePart(new Date(), withSeconds);
      commit(`${dateStr}T${nextTime}`);
    } else {
      commit(dateStr);
      setOpen(false);
    }
  }

  function handleTimeChange(nextTime: string) {
    if (!nextTime) return;
    const baseDate = selectedDate ? formatDatePart(selectedDate) : formatDatePart(new Date());
    commit(`${baseDate}T${nextTime}`);
  }

  function handleToday() {
    const now = new Date();
    setMonth(now);
    if (mode === "datetime") {
      commit(`${formatDatePart(now)}T${formatTimePart(now, withSeconds)}`);
    } else {
      commit(formatDatePart(now));
      setOpen(false);
    }
  }

  const disabledMatcher = [
    ...(minDate ? [{before: minDate}] : []),
    ...(maxDate ? [{after: maxDate}] : []),
  ];
  const shownText = formatDisplay(current, mode);
  const fallbackPlaceholder = placeholder ?? (mode === "datetime" ? "选择日期与时间" : "选择日期");

  return (
    <div className={cn("weir-date-field", className)}>
      {name && <input type="hidden" name={name} value={current} />}
      <Popover.Root
        open={open}
        onOpenChange={next => {
          if (disabled) return;
          if (next) setMonth(selectedDate ?? new Date());
          setOpen(next);
        }}
      >
        <div className="weir-date-trigger-wrap">
          <Popover.Trigger
            {...field.attributes}
            type="button"
            disabled={disabled}
            className="weir-date-trigger"
            data-empty={!shownText || undefined}
          >
            <Calendar className="weir-date-icon" aria-hidden />
            <span className="weir-date-value weir-digits">{shownText || fallbackPlaceholder}</span>
          </Popover.Trigger>
          {allowClear && shownText && !disabled && (
            <button
              type="button"
              className="weir-date-clear"
              aria-label="清空日期"
              onClick={event => {
                event.stopPropagation();
                commit("");
              }}
            >
              <X aria-hidden />
            </button>
          )}
        </div>
        <Popover.Portal>
          <Popover.Positioner sideOffset={5} align="start" className="obs-popover-positioner">
            <Popover.Popup className="obs-popover weir-date-popover">
              {presets && presets.length > 0 && (
                <div className="weir-date-presets" role="group" aria-label="快捷日期">
                  {presets.map(preset => (
                    <Button
                      key={preset.label}
                      size="xs"
                      variant="ghost"
                      onClick={() => {
                        const next = preset.resolve();
                        const parsed = parseDateValue(next);
                        if (parsed) setMonth(parsed);
                        commit(next);
                        if (mode === "date") setOpen(false);
                      }}
                    >
                      {preset.label}
                    </Button>
                  ))}
                </div>
              )}
              <DayPicker
                mode="single"
                locale={zhCN}
                weekStartsOn={1}
                month={month}
                onMonthChange={setMonth}
                selected={selectedDate}
                onSelect={handleSelectDay}
                disabled={disabledMatcher.length > 0 ? disabledMatcher : undefined}
                showOutsideDays
              />
              {mode === "datetime" && (
                <div className="weir-date-time-row">
                  <Clock className="weir-date-icon" aria-hidden />
                  <span>时间</span>
                  <input
                    type="time"
                    step={withSeconds ? 1 : 60}
                    className="weir-date-time-input weir-digits"
                    value={timeVal}
                    onChange={event => handleTimeChange(event.target.value)}
                  />
                </div>
              )}
              <div className="weir-date-foot">
                <Button size="xs" variant="ghost" onClick={handleToday}>
                  {mode === "datetime" ? "此刻" : "今天"}
                </Button>
                <div className="weir-date-foot-actions">
                  {allowClear && shownText && (
                    <Button size="xs" variant="ghost" onClick={() => { commit(""); setOpen(false); }}>
                      清空
                    </Button>
                  )}
                  {mode === "datetime" && (
                    <Button size="xs" onClick={() => setOpen(false)}>确定</Button>
                  )}
                </div>
              </div>
            </Popover.Popup>
          </Popover.Positioner>
        </Popover.Portal>
      </Popover.Root>
    </div>
  );
}
