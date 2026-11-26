import type { Side } from "../../api/types.gen";
import { Icon } from "../../components/Icon";
import { SideBadge } from "../../components/SideBadge";
import { strings } from "../../strings";
import styles from "./LoadScreen.module.css";

/**
 * Load & configure screen (specs/ui/screens/load-and-configure.md). This is
 * the M1 shell: title block, dialect chips and the two side cards; loading,
 * options and comparison arrive in later milestones.
 */
export function LoadScreen({ a, b }: { a: Side; b: Side }) {
  const t = strings.load;
  return (
    <main className={styles.page}>
      <div className={styles.titleBlock}>
        <div className={styles.intro}>
          <h1 className={styles.title}>{t.title}</h1>
          <p className={styles.lead}>{t.lead}</p>
        </div>
        <ul className={styles.chips} aria-label={t.dialectsLabel}>
          {t.dialects.map((d) => (
            <li key={d.label} className={styles.chip} title={d.hint}>
              {d.label}
            </li>
          ))}
        </ul>
      </div>
      <div className={styles.sides}>
        <SideCard letter="A" role={t.sideA} side={a} />
        <SideCard letter="B" role={t.sideB} side={b} />
      </div>
    </main>
  );
}

function SideCard({ letter, role, side }: { letter: "A" | "B"; role: string; side: Side }) {
  const t = strings.load;
  return (
    <section className={styles.card} aria-label={`${letter} · ${role}`}>
      <header className={styles.cardHead}>
        <SideBadge side={letter} />
        <h2 className={styles.role}>{role}</h2>
      </header>
      {side.state === "empty" ? (
        <div className={styles.empty}>
          <p>{t.sideEmpty}</p>
          <p className={styles.hint}>{t.startHint}</p>
          <code className={styles.command}>{t.startCommand}</code>
        </div>
      ) : (
        <>
          <ul className={styles.files}>
            {side.paths.map((p) => (
              <li key={p} className={styles.fileRow} title={p}>
                <Icon name="file" size={16} />
                <span className={styles.fileName}>{p}</span>
              </li>
            ))}
          </ul>
          <p className={styles.hint}>{t.sidePending}</p>
        </>
      )}
    </section>
  );
}
