import styles from "./SideBadge.module.css";

/** Square letter badge: A (orange) or B (blue). The letter is the signal, not the colour. */
export function SideBadge({ side, small }: { side: "A" | "B"; small?: boolean }) {
  return (
    <span
      className={`${styles.badge} ${side === "A" ? styles.a : styles.b} ${small ? styles.small : ""}`}
      aria-label={`Side ${side}`}
    >
      {side}
    </span>
  );
}
