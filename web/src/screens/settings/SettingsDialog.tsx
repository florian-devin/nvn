import { useState } from "react";
import type { Session } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { strings } from "../../strings";
import styles from "./SettingsDialog.module.css";

interface SettingsDialogProps {
  session: Session;
  onClose: () => void;
  onQuit: () => Promise<void>;
}

/**
 * Settings dialog (specs/ui/screens/settings.md). Only the About section
 * exists so far; the other sections arrive with the features they configure.
 */
export function SettingsDialog({ session, onClose, onQuit }: SettingsDialogProps) {
  const t = strings.settings;
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const r = session.resources;

  const quit = async () => {
    try {
      await onQuit();
    } catch (e) {
      setError(`${t.quitError}: ${e instanceof Error ? e.message : String(e)}`);
    }
  };

  return (
    <Dialog title={t.title} closeLabel={t.close} onClose={onClose} wide>
      <div className={styles.body}>
        <nav className={styles.sections} aria-label={t.title}>
          <button type="button" className={styles.section} aria-current="page">
            {t.sections.about}
          </button>
        </nav>
        <section className={styles.content} aria-labelledby="settings-about">
          <h3 id="settings-about" className={styles.overline}>
            {t.sections.about}
          </h3>
          <dl className={styles.facts}>
            <dt>{t.version}</dt>
            <dd className={styles.mono}>nvn {session.version}</dd>
            <dt>{t.cpu}</dt>
            <dd data-testid="about-cpu">{r.cpu_summary}</dd>
            <dt>{t.memory}</dt>
            <dd data-testid="about-memory">{r.memory_summary}</dd>
            <dt>{t.configDir}</dt>
            <dd className={styles.mono}>{session.config_dir}</dd>
          </dl>
          {r.notes.map((n) => (
            <Callout key={n.code} variant={n.severity === "info" ? "info" : "warning"}>
              {n.message} <code>[{n.code}]</code>
            </Callout>
          ))}
          <p>
            <a href="/THIRD_PARTY_NOTICES.md" target="_blank" rel="noreferrer">
              {t.notices}
            </a>
          </p>
          <div className={styles.quit}>
            {confirming ? (
              <>
                <p role="alert">{t.quitConfirm}</p>
                <div className={styles.row}>
                  <Button variant="danger" onClick={quit}>
                    {t.quit}
                  </Button>
                  <Button onClick={() => setConfirming(false)}>{t.quitCancel}</Button>
                </div>
              </>
            ) : (
              <Button onClick={() => setConfirming(true)}>{t.quit}</Button>
            )}
            {error && <Callout variant="danger">{error}</Callout>}
          </div>
        </section>
      </div>
    </Dialog>
  );
}
