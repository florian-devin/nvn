import styles from "./StepNav.module.css";

export interface Step {
  label: string;
  /** "active": current step; "done": reachable; "disabled": not reachable yet. */
  state: "active" | "done" | "disabled";
  /** Tooltip explaining why a step is disabled. */
  reason?: string;
  onSelect?: () => void;
}

/** Steps "1 Load & configure" → "2 Results" (specs/ui/components.md). */
export function StepNav({ steps }: { steps: Step[] }) {
  return (
    <nav aria-label="Steps">
      <ol className={styles.steps}>
        {steps.map((step, i) => {
          const content = (
            <>
              <span className={styles.circle} aria-hidden="true">
                {i + 1}
              </span>
              <span>{step.label}</span>
            </>
          );
          return (
            <li key={step.label} className={`${styles.step} ${styles[step.state]}`}>
              {step.state === "done" ? (
                <button type="button" className={styles.link} onClick={step.onSelect}>
                  {content}
                </button>
              ) : (
                <span
                  className={styles.label}
                  aria-current={step.state === "active" ? "step" : undefined}
                  aria-disabled={step.state === "disabled" ? true : undefined}
                  title={step.reason}
                >
                  {content}
                </span>
              )}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
