import { useId, useState, type KeyboardEvent, type ReactNode } from "react";
import { parseValue } from "../lib/format";
import { Icon } from "./Icon";
import styles from "./Controls.module.css";

/** On/off switch with label and hint on the left (aria-pressed, as in the design). */
export function Switch({
  label,
  hint,
  checked,
  onChange,
  disabled,
}: {
  label: string;
  hint?: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  const hintId = useId();
  return (
    <div className={styles.switchRow}>
      <div className={styles.switchText}>
        <span className={styles.label}>{label}</span>
        {hint && (
          <span id={hintId} className={styles.hint}>
            {hint}
          </span>
        )}
      </div>
      <button
        type="button"
        className={styles.switch}
        aria-pressed={checked}
        aria-label={label}
        aria-describedby={hint ? hintId : undefined}
        disabled={disabled}
        onClick={() => onChange(!checked)}
      >
        <span className={styles.knob} />
      </button>
    </div>
  );
}

export interface Segment<T extends string> {
  value: T;
  label: string;
  disabled?: boolean;
  reason?: string;
}

/** Segmented control: role="group", buttons with aria-pressed. */
export function SegmentedControl<T extends string>({
  label,
  segments,
  value,
  onChange,
}: {
  label: string;
  segments: Segment<T>[];
  value: T;
  onChange: (v: T) => void;
}) {
  return (
    <div role="group" aria-label={label} className={styles.segmented}>
      {segments.map((s) => (
        <button
          key={s.value}
          type="button"
          aria-pressed={s.value === value}
          className={styles.segment}
          disabled={s.disabled}
          title={s.disabled ? s.reason : undefined}
          onClick={() => onChange(s.value)}
        >
          {s.label}
        </button>
      ))}
    </div>
  );
}

/**
 * Number input with a unit suffix. The value is in SI units; it is shown
 * divided by scale (fF: 1e-15, %: 0.01). A typed SPICE suffix is absolute.
 */
export function UnitInput({
  label,
  value,
  scale,
  unit,
  onChange,
  min = 0,
  max,
  integer,
  disabled,
}: {
  label: string;
  value: number;
  scale: number;
  unit: string;
  onChange: (v: number) => void;
  min?: number;
  max?: number;
  integer?: boolean;
  disabled?: boolean;
}) {
  const shown = () => String(Number((value / scale).toPrecision(6)));
  const [text, setText] = useState(shown);
  const [error, setError] = useState(false);
  const [prev, setPrev] = useState(value);
  if (!Object.is(prev, value)) {
    setPrev(value);
    setText(shown());
  }
  const commit = () => {
    const p = parseValue(text);
    const v = p === null ? NaN : p.suffixed && unit !== "%" ? p.value : p.value * scale;
    if (!(v >= min && v <= (max ?? Number.MAX_VALUE)) || (integer && !Number.isInteger(v))) {
      setError(true);
      return;
    }
    setError(false);
    if (v !== value) onChange(v);
    else setText(shown());
  };
  return (
    <label className={styles.unitField}>
      <span className={styles.label}>{label}</span>
      <span className={`${styles.unitInput} ${error ? styles.invalid : ""}`}>
        <input
          value={text}
          inputMode="decimal"
          disabled={disabled}
          aria-invalid={error}
          onChange={(e) => setText(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => e.key === "Enter" && commit()}
        />
        <span className={styles.unit} aria-hidden="true">
          {unit}
        </span>
      </span>
    </label>
  );
}

/** Mono chip with a remove button. */
export function RemovableChip({ label, onRemove }: { label: string; onRemove: () => void }) {
  return (
    <span className={styles.chip}>
      <span>{label}</span>
      <button type="button" className={styles.chipRemove} aria-label={`Remove ${label}`} onClick={onRemove}>
        <Icon name="close" size={12} />
      </button>
    </span>
  );
}

/** Dashed "+ Add" chip that opens an inline input with completion. */
export function AddChip({
  label,
  inputLabel,
  suggestions,
  onAdd,
}: {
  label: string;
  inputLabel: string;
  suggestions: string[];
  onAdd: (v: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const listId = useId();
  const add = () => {
    const v = text.trim();
    if (v) onAdd(v);
    setText("");
    setOpen(false);
  };
  if (!open) {
    return (
      <button type="button" className={styles.addChip} onClick={() => setOpen(true)}>
        <Icon name="plus" size={12} /> {label}
      </button>
    );
  }
  return (
    <span className={styles.addInput}>
      <input
        autoFocus
        aria-label={inputLabel}
        list={listId}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={add}
        onKeyDown={(e: KeyboardEvent) => {
          if (e.key === "Enter") add();
          if (e.key === "Escape") {
            e.stopPropagation();
            setText("");
            setOpen(false);
          }
        }}
      />
      <datalist id={listId}>
        {suggestions.map((s) => (
          <option key={s} value={s} />
        ))}
      </datalist>
    </span>
  );
}

/** Toggle chip: active (compared) or ignored (struck). */
export function ParamChip({
  name,
  ignored,
  onToggle,
}: {
  name: string;
  ignored: boolean;
  onToggle: () => void;
}) {
  return (
    <button
      type="button"
      className={`${styles.paramChip} ${ignored ? styles.ignored : ""}`}
      aria-pressed={!ignored}
      title={ignored ? `${name} is ignored: click to compare it` : `${name} is compared: click to ignore it`}
      onClick={onToggle}
    >
      {name}
    </button>
  );
}

/** Range input with its value label; onCommit fires on release. */
export function RangeSlider({
  label,
  min,
  max,
  step,
  value,
  format,
  onCommit,
}: {
  label: string;
  min: number;
  max: number;
  step: number;
  value: number;
  format: (v: number) => string;
  onCommit: (v: number) => void;
}) {
  const [v, setV] = useState(value);
  const [prev, setPrev] = useState(value);
  if (prev !== value) {
    setPrev(value);
    setV(value);
  }
  const commit = () => v !== value && onCommit(v);
  return (
    <div className={styles.range}>
      <input
        type="range"
        aria-label={label}
        aria-valuetext={format(v)}
        min={min}
        max={max}
        step={step}
        value={v}
        onChange={(e) => setV(Number(e.target.value))}
        onPointerUp={commit}
        onKeyUp={commit}
        onBlur={commit}
      />
      <span className={styles.rangeValue}>{format(v)}</span>
    </div>
  );
}

/** Overline section title. */
export function Overline({ children, id }: { children: ReactNode; id?: string }) {
  return (
    <h3 className={styles.overline} id={id}>
      {children}
    </h3>
  );
}
