import {useId} from "react";
import {useFieldControl} from "../patterns/field";
import {Switch as SwitchPrimitive} from "@base-ui/react/switch";
import {cn} from "cn";

export function Switch({
  checked,
  onChange,
  label,
  hideLabel = false,
  size = "sm",
  disabled,
  className,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  hideLabel?: boolean;
  size?: "sm" | "md";
  disabled?: boolean;
  className?: string;
}) {
  const generatedID = useId();
  const labelID = `${generatedID}-label`;
  const {attributes, clearError} = useFieldControl(hideLabel ? {"aria-label": label} : {"aria-labelledby": labelID});
  const switchID = attributes?.id ?? generatedID;
  const control = (
    <SwitchPrimitive.Root
      {...attributes}
      id={switchID}
      checked={checked}
      disabled={disabled}
      aria-label={hideLabel ? label : undefined}
      aria-labelledby={hideLabel ? undefined : labelID}
      data-size={size === "sm" ? "sm" : undefined}
      onCheckedChange={next => {clearError?.(); onChange(next);}}
      onClick={hideLabel ? event => event.stopPropagation() : undefined}
      className={cn("weir-switch weir-hit", hideLabel ? className : undefined)}
    >
      <SwitchPrimitive.Thumb className="weir-switch-thumb" />
    </SwitchPrimitive.Root>
  );
  if (hideLabel) return control;
  return (
    <span
      className={cn("weir-switch-field", className)}
      data-disabled={disabled || undefined}
      onClick={event => event.stopPropagation()}
    >
      {control}
      <label id={labelID} htmlFor={switchID} className="weir-switch-label">{label}</label>
    </span>
  );
}
