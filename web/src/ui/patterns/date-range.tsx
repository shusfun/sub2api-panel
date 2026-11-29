import {Form} from "./form";
import {Button} from "../primitives/button";
import {Field} from "./field";
import {DatePicker, rangeEndPresets, rangeStartPresets} from "./date-picker";

export function DateRange({
  start,
  end,
  onChange,
  onApply,
  applyLabel = "应用区间",
}: {
  start: string;
  end: string;
  onChange: (range: {start: string; end: string}) => void;
  onApply: () => void;
  applyLabel?: string;
}) {
  return (
    <Form className="obs-date-range" onSubmit={onApply}>
      <Field label="开始日期">
        <DatePicker value={start} required max={end || undefined} presets={rangeStartPresets} onChange={next => onChange({start: next, end})} />
      </Field>
      <Field label="结束日期">
        <DatePicker value={end} required min={start || undefined} presets={rangeEndPresets} onChange={next => onChange({start, end: next})} />
      </Field>
      <Button type="submit" disabled={!start || !end || end < start}>{applyLabel}</Button>
    </Form>
  );
}
