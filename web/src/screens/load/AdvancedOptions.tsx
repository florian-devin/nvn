import { useEffect, useId, useState, type ReactNode } from "react";
import { api } from "../../api/client";
import type { CompareOptions } from "../../api/types.gen";
import {
  AddChip,
  Overline,
  RemovableChip,
  SegmentedControl,
  Switch,
  UnitInput,
} from "../../components/Controls";
import { Icon } from "../../components/Icon";
import {
  absorbExtra,
  columnKeys,
  controls,
  getOption,
  groups,
  parseList,
  parsePairs,
  percentText,
  percentValue,
  setOption,
  type Control,
  type OptionKey,
} from "../../lib/optionValues";
import { strings } from "../../strings";
import styles from "./LoadScreen.module.css";

/**
 * Advanced section of the options card: KEY = VALUE lines, then one
 * control for every option without one in the columns above, by domain
 * (specs/ui/screens/load-and-configure.md#advanced-section).
 */
export function AdvancedOptions({
  options,
  library,
  origin,
  onChange,
}: {
  options: CompareOptions;
  library: boolean;
  /** The layer that set an option, for its tooltip (REQ-CFG-001). */
  origin: (k: OptionKey) => string;
  onChange: (o: CompareOptions) => void;
}) {
  const t = strings.load.options;
  const [open, setOpen] = useState(options.exclude.length > 0 || options.extra.length > 0);
  const shown = columnKeys[library ? "libraries" : "netlists"];
  return (
    <details className={styles.advanced} open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <Icon name={open ? "chevronDown" : "chevronRight"} size={14} />
        {t.advanced}
      </summary>
      <div className={styles.advancedBody}>
        <ExtraLines options={options} onChange={onChange} />
        <div className={styles.optionGroups}>
          {groups.map((g) => (
            <section key={g.id} className={styles.optionGroup} aria-labelledby={`options-${g.id}`}>
              <Overline id={`options-${g.id}`}>{t.groups[g.id]}</Overline>
              {g.keys
                .filter((k) => !shown.includes(k))
                .map((k) => {
                  const o = origin(k);
                  return (
                    <div key={k} title={o} data-origin={o} data-option={k}>
                      <OptionControl
                        name={k}
                        text={getOption(options, k)}
                        tolerance={options.tolerance}
                        onChange={(v) => onChange(setOption(options, k, v))}
                      />
                    </div>
                  );
                })}
            </section>
          ))}
        </div>
      </div>
    </details>
  );
}

/** The control of one option, on its --set text. */
function OptionControl({
  name,
  text,
  tolerance,
  onChange,
}: {
  name: OptionKey;
  text: string;
  tolerance: number;
  onChange: (v: string) => void;
}) {
  const t = strings.load.options;
  const { label, hint } = t.controls[name];
  const c: Control = controls[name];
  const code = <code className={styles.optionKey}>{name}</code>;
  switch (c.kind) {
    case "switch":
      return (
        <>
          <Switch
            label={label}
            hint={hint}
            checked={text === "true"}
            onChange={(v) => onChange(v ? "true" : "false")}
          />
          {code}
        </>
      );
    case "choice":
      return (
        <Field label={label} hint={hint} code={code}>
          <SegmentedControl
            label={label}
            value={text}
            segments={c.choices.map((v) => ({ value: v, label: t.choices[v] ?? v }))}
            onChange={onChange}
          />
        </Field>
      );
    case "percent": {
      const same = text === "same";
      return (
        <div className={styles.optionStack}>
          <UnitInput
            label={label}
            value={same ? tolerance : percentValue(text)}
            scale={0.01}
            unit="%"
            disabled={same}
            onChange={(v) => onChange(percentText(v))}
          />
          {c.same && (
            <label className={styles.optionCheck}>
              <input
                type="checkbox"
                checked={same}
                aria-label={`${label}: ${t.sameTolerance}`}
                onChange={(e) => onChange(e.target.checked ? "same" : percentText(tolerance))}
              />
              {t.sameTolerance}
            </label>
          )}
          {hint && <span className={styles.hint}>{hint}</span>}
          {code}
        </div>
      );
    }
    case "number":
      return (
        <div className={styles.optionStack}>
          <UnitInput
            label={label}
            value={Number(text)}
            scale={c.scale}
            unit={c.unit}
            min={c.min}
            max={c.max}
            integer={c.integer}
            onChange={(v) => onChange(String(v))}
          />
          {hint && <span className={styles.hint}>{hint}</span>}
          {code}
        </div>
      );
    case "list": {
      const items = parseList(text);
      return (
        <Field label={label} hint={hint} code={code}>
          <div className={styles.chipRow}>
            {items.map((x) => (
              <RemovableChip
                key={x}
                label={x}
                onRemove={() => onChange(items.filter((y) => y !== x).join(","))}
              />
            ))}
            <AddChip
              label={t.addParam}
              inputLabel={label}
              suggestions={(c.suggestions ?? []).filter((x) => !items.includes(x))}
              onAdd={(v) =>
                onChange([...new Set([...items, ...parseList(c.lower ? v.toLowerCase() : v)])].join(","))
              }
            />
          </div>
        </Field>
      );
    }
    case "pairs":
      return <PairsInput label={label} hint={hint} control={c} text={text} code={code} onChange={onChange} />;
    case "queries":
      return <ScopeQueries text={text} code={code} onChange={onChange} />;
  }
}

function Field({
  label,
  hint,
  code,
  children,
}: {
  label: string;
  hint?: string;
  code: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className={styles.field}>
      <span className={styles.fieldLabel}>{label}</span>
      {children}
      {hint && <span className={styles.hint}>{hint}</span>}
      {code}
    </div>
  );
}

/** The text of a text area that follows value until it is edited. */
function useDraft(value: string): [string, (v: string) => void] {
  const [draft, setDraft] = useState(value);
  const [prev, setPrev] = useState(value);
  if (prev !== value) {
    setPrev(value);
    setDraft(value);
  }
  return [draft, setDraft];
}

/** NAME = VALUE lines; an incomplete line is reported and not applied. */
function PairsInput({
  label,
  hint,
  control,
  text,
  code,
  onChange,
}: {
  label: string;
  hint?: string;
  control: Extract<Control, { kind: "pairs" }>;
  text: string;
  code: ReactNode;
  onChange: (v: string) => void;
}) {
  const id = useId();
  const lines = text
    .split(",")
    .map((x) => x.replace("=", " = "))
    .join("\n");
  const [draft, setDraft] = useDraft(lines);
  const [error, setError] = useState(false);
  return (
    <div className={styles.field}>
      <label htmlFor={id} className={styles.fieldLabel}>
        {label}
      </label>
      {hint && <span className={styles.hint}>{hint}</span>}
      <textarea
        id={id}
        className={styles.textarea}
        rows={Math.min(6, Math.max(2, draft.split("\n").length))}
        spellCheck={false}
        placeholder={control.example}
        value={draft}
        aria-invalid={error}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          const items = parsePairs(draft, control);
          setError(items === null);
          if (items === null) return;
          const next = items.join(",");
          if (next !== text) onChange(next);
          else setDraft(lines);
        }}
      />
      {error && (
        <span className={styles.fieldError} role="alert">
          {strings.load.options.pairsError(control.example)}
        </span>
      )}
      {code}
    </div>
  );
}

/** Scope filters, one query per line, validated as you type. */
function ScopeQueries({
  text,
  code,
  onChange,
}: {
  text: string;
  code: ReactNode;
  onChange: (v: string) => void;
}) {
  const t = strings.load.options;
  const [draft, setDraft] = useDraft(text.split(";").join("\n"));
  const [errors, setErrors] = useState<string[]>([]);
  useEffect(() => {
    const lines = draft.split("\n").filter((l) => l.trim());
    const timer = setTimeout(() => {
      Promise.all(lines.map((q) => api.validate("scope", q, ""))).then(
        (rs) =>
          setErrors(
            rs.flatMap((r, i) => (r.ok ? [] : r.errors.map((e) => `${lines[i] ?? ""}: ${e.message}`))),
          ),
        () => setErrors([]),
      );
    }, 250);
    return () => clearTimeout(timer);
  }, [draft]);
  return (
    <div className={styles.optionStack}>
      <label className={styles.selectField}>
        <span>{t.exclude}</span>
        <span className={styles.hint}>{t.excludeHint}</span>
        <textarea
          className={styles.textarea}
          rows={3}
          spellCheck={false}
          value={draft}
          aria-invalid={errors.length > 0}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={() => {
            const next = draft
              .split("\n")
              .map((l) => l.trim())
              .filter(Boolean)
              .join(";");
            if (next !== text) onChange(next);
          }}
        />
      </label>
      {errors.map((e) => (
        <p key={e} className={styles.fieldError} role="alert">
          {e}
        </p>
      ))}
      {code}
    </div>
  );
}

/** Other options: KEY = VALUE lines, each moved to its control. */
function ExtraLines({
  options,
  onChange,
}: {
  options: CompareOptions;
  onChange: (o: CompareOptions) => void;
}) {
  const t = strings.load.options;
  const [extra, setExtra] = useDraft(options.extra.join("\n"));
  const [moved, setMoved] = useState<string[]>([]);
  return (
    <>
      <label className={styles.selectField}>
        <span>{t.extra}</span>
        <span className={styles.hint}>{t.extraHint}</span>
        <textarea
          className={styles.textarea}
          rows={3}
          spellCheck={false}
          value={extra}
          onChange={(e) => setExtra(e.target.value)}
          onBlur={() => {
            if (extra === options.extra.join("\n")) return;
            const lines = extra.split("\n").filter((l) => l.trim());
            const [next, keys] = absorbExtra(options, lines);
            setMoved(keys);
            setExtra(next.extra.join("\n"));
            onChange(next);
          }}
        />
      </label>
      {moved.length > 0 && (
        <p className={styles.hint} role="status">
          {t.extraMoved(moved.join(", "))}
        </p>
      )}
    </>
  );
}
