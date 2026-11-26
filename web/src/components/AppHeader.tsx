import type { ReactNode } from "react";
import { strings } from "../strings";
import { Icon } from "./Icon";
import { StepNav, type Step } from "./StepNav";
import styles from "./AppHeader.module.css";

/** Logo, product name, StepNav and the right-side actions slot. */
export function AppHeader({ steps, actions }: { steps: Step[]; actions?: ReactNode }) {
  return (
    <header className={styles.header}>
      <div className={styles.brand}>
        <Icon name="logo" size={26} className={styles.logo} />
        <span className={styles.name}>{strings.product}</span>
        <span className={styles.pill}>{strings.productPill}</span>
      </div>
      <StepNav steps={steps} />
      <div className={styles.actions}>{actions}</div>
    </header>
  );
}
