import { useId, useState } from "react";
import { Button } from "../../components/Button";
import { strings } from "../../strings";
import styles from "./LoadScreen.module.css";

/**
 * A Parameters box (specs/input/sources.md#parameters): text read before
 * the netlist, applied with the button or Ctrl+Enter.
 */
export function ParametersBox({
  label,
  hint,
  value,
  disabled,
  onApply,
}: {
  label: string;
  hint: string;
  value: string;
  disabled?: boolean;
  onApply: (text: string) => void;
}) {
  const t = strings.load.parameters;
  const id = useId();
  const [draft, setDraft] = useState(value);
  // A change made elsewhere (another tab, a swap) replaces the draft.
  const [prev, setPrev] = useState(value);
  if (prev !== value) {
    setPrev(value);
    setDraft(value);
  }
  const changed = draft !== value;
  return (
    <div className={styles.parameters}>
      <label htmlFor={id} className={styles.parametersLabel}>
        {label}
      </label>
      <textarea
        id={id}
        className={styles.parametersText}
        value={draft}
        rows={Math.min(8, Math.max(2, draft.split("\n").length))}
        spellCheck={false}
        placeholder={t.placeholder}
        aria-describedby={`${id}-hint`}
        disabled={disabled}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && changed) {
            e.preventDefault();
            onApply(draft);
          }
        }}
      />
      <div className={styles.parametersFoot}>
        <span id={`${id}-hint`} className={styles.hint}>
          {hint}
        </span>
        {changed && (
          <>
            <Button size={32} onClick={() => setDraft(value)} disabled={disabled}>
              {strings.common.cancel}
            </Button>
            <Button variant="primary" size={32} onClick={() => onApply(draft)} disabled={disabled}>
              {t.apply}
            </Button>
          </>
        )}
      </div>
    </div>
  );
}
