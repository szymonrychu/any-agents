import { M3eCheckbox as RawM3eCheckbox } from "@m3e/react/checkbox";
import { M3eFormField as RawM3eFormField } from "@m3e/react/form-field";
import { M3eOption as RawM3eOption } from "@m3e/react/option";
import { M3eRadio as RawM3eRadio, M3eRadioGroup as RawM3eRadioGroup } from "@m3e/react/radio-group";
import { M3eSearchBar as RawM3eSearchBar } from "@m3e/react/search";
import { M3eSelect as RawM3eSelect } from "@m3e/react/select";
import { M3eSwitch as RawM3eSwitch } from "@m3e/react/switch";
import { useId } from "react";
import type { InputHTMLAttributes, ReactNode, TextareaHTMLAttributes } from "react";
import { loose } from "./common";
import type { CommonProps, ElementRef } from "./common";
import { Icon } from "./Icon";

const M3eCheckbox = loose(RawM3eCheckbox);
const M3eFormField = loose(RawM3eFormField);
const M3eOption = loose(RawM3eOption);
const M3eRadio = loose(RawM3eRadio);
const M3eRadioGroup = loose(RawM3eRadioGroup);
const M3eSearchBar = loose(RawM3eSearchBar);
const M3eSelect = loose(RawM3eSelect);
const M3eSwitch = loose(RawM3eSwitch);

interface FieldChrome {
  label: string;
  helper?: string;
  /** A message turns the field invalid. */
  error?: string;
  variant?: "outlined" | "filled";
}

export interface TextFieldProps
  extends FieldChrome,
    Omit<InputHTMLAttributes<HTMLInputElement>, "size" | "children" | "style"> {
  ref?: ElementRef<HTMLInputElement>;
}

export function TextField({ label, helper, error, variant = "outlined", id, ref, ...rest }: TextFieldProps) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <M3eFormField variant={variant} error={!!error} hideSubscript={helper || error ? "never" : "always"}>
      <label slot="label" htmlFor={fid}>
        {label}
      </label>
      <input ref={ref as never} id={fid} aria-invalid={error ? true : undefined} {...rest} />
      {helper && <span slot="hint">{helper}</span>}
      {error && <span slot="error">{error}</span>}
    </M3eFormField>
  );
}

export interface TextAreaProps
  extends FieldChrome,
    Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, "children" | "style"> {
  ref?: ElementRef<HTMLTextAreaElement>;
}

export function TextArea({ label, helper, error, variant = "outlined", id, rows = 3, ref, ...rest }: TextAreaProps) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <M3eFormField variant={variant} error={!!error} hideSubscript={helper || error ? "never" : "always"}>
      {/* Without a label the field is named by aria-label and the outline has no notch. */}
      {label && (
        <label slot="label" htmlFor={fid}>
          {label}
        </label>
      )}
      <textarea ref={ref as never} id={fid} rows={rows} aria-invalid={error ? true : undefined} {...rest} />
      {helper && <span slot="hint">{helper}</span>}
      {error && <span slot="error">{error}</span>}
    </M3eFormField>
  );
}

export interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

export interface SelectProps extends CommonProps, FieldChrome {
  value: string;
  onChange: (value: string) => void;
  options: readonly SelectOption[];
  disabled?: boolean;
  name?: string;
  ref?: ElementRef;
}

export function Select({ label, helper, error, variant = "outlined", value, onChange, options, disabled, name, id, ref, ...rest }: SelectProps) {
  const auto = useId();
  const fid = id ?? auto;
  return (
    <M3eFormField variant={variant} error={!!error} hideSubscript={helper || error ? "never" : "always"}>
      <label slot="label" htmlFor={fid}>
        {label}
      </label>
      <M3eSelect
        ref={ref as never}
        id={fid}
        name={name}
        value={value}
        disabled={disabled}
        aria-label={label}
        onChange={(e: Event) => onChange(((e.target as unknown) as { value: string }).value)}
        {...rest}
      >
        {options.map((o) => (
          <M3eOption key={o.value} value={o.value} disabled={o.disabled} selected={o.value === value}>
            {o.label}
          </M3eOption>
        ))}
      </M3eSelect>
      {helper && <span slot="hint">{helper}</span>}
      {error && <span slot="error">{error}</span>}
    </M3eFormField>
  );
}

export interface SwitchProps extends CommonProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  /** Visible label. The switch is named by it. */
  label: string;
  disabled?: boolean;
  name?: string;
  ref?: ElementRef;
}

export function Switch({ checked, onChange, label, disabled, name, ref, ...rest }: SwitchProps) {
  const id = useId();
  return (
    <label className="ui-choice" htmlFor={id}>
      <M3eSwitch
        ref={ref as never}
        id={id}
        name={name}
        checked={checked}
        disabled={disabled}
        icons="both"
        aria-label={label}
        onChange={(e: Event) => onChange(((e.target as unknown) as { checked: boolean }).checked)}
        {...rest}
      />
      <span>{label}</span>
    </label>
  );
}

export interface CheckboxProps extends CommonProps {
  checked: boolean;
  indeterminate?: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  disabled?: boolean;
  name?: string;
  ref?: ElementRef;
}

export function Checkbox({ checked, indeterminate, onChange, label, disabled, name, ref, ...rest }: CheckboxProps) {
  const id = useId();
  return (
    <label className="ui-choice" htmlFor={id}>
      <M3eCheckbox
        ref={ref as never}
        id={id}
        name={name}
        checked={checked}
        indeterminate={indeterminate}
        disabled={disabled}
        aria-label={label}
        onChange={(e: Event) => onChange(((e.target as unknown) as { checked: boolean }).checked)}
        {...rest}
      />
      <span>{label}</span>
    </label>
  );
}

export interface RadioOption {
  value: string;
  label: string;
  disabled?: boolean;
}

export interface RadioGroupProps extends CommonProps {
  /** Names the group (a fieldset legend would do the same). */
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: readonly RadioOption[];
  name?: string;
  ref?: ElementRef;
}

export function RadioGroup({ label, value, onChange, options, name, ref, ...rest }: RadioGroupProps) {
  const base = useId();
  return (
    <M3eRadioGroup ref={ref as never} name={name ?? base} aria-label={label} role="radiogroup" {...rest}>
      {options.map((o) => {
        const id = `${base}-${o.value}`;
        return (
          <label className="ui-choice" htmlFor={id} key={o.value}>
            <M3eRadio
              id={id}
              value={o.value}
              checked={o.value === value}
              disabled={o.disabled}
              aria-label={o.label}
              onChange={() => onChange(o.value)}
            />
            <span>{o.label}</span>
          </label>
        );
      })}
    </M3eRadioGroup>
  );
}

export interface SearchFieldProps extends CommonProps {
  value: string;
  onChange: (value: string) => void;
  /** Accessible name and placeholder. */
  label: string;
  onClear?: () => void;
  ref?: ElementRef<HTMLInputElement>;
}

export function SearchField({ value, onChange, label, onClear, ref, ...rest }: SearchFieldProps): ReactNode {
  return (
    <M3eSearchBar clearable onClear={() => (onClear ?? (() => onChange("")))()} clearLabel="Clear search" {...rest}>
      <Icon slot="leading" name="search" />
      <input
        slot="input"
        ref={ref as never}
        type="search"
        value={value}
        placeholder={label}
        aria-label={label}
        onChange={(e) => onChange(e.target.value)}
      />
    </M3eSearchBar>
  );
}
