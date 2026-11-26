import type { ReactNode } from "react";
import { Icon } from "./Icon";
import styles from "./Callout.module.css";

interface CalloutProps {
  variant?: "info" | "warning" | "danger";
  children: ReactNode;
  role?: "alert" | "status";
}

/** Icon + text on a tinted background (specs/ui/components.md). */
export function Callout({ variant = "info", children, role }: CalloutProps) {
  return (
    <div className={`${styles.callout} ${styles[variant]}`} role={role}>
      <Icon name={variant === "info" ? "check" : "warning"} size={16} className={styles.icon} />
      <div>{children}</div>
    </div>
  );
}
