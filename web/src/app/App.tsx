import { useCallback, useEffect, useState } from "react";
import { api } from "../api/client";
import type { Session } from "../api/types.gen";
import { AppHeader } from "../components/AppHeader";
import { Button } from "../components/Button";
import { Callout } from "../components/Callout";
import { Icon } from "../components/Icon";
import { LoadScreen } from "../screens/load/LoadScreen";
import { SettingsDialog } from "../screens/settings/SettingsDialog";
import { strings } from "../strings";
import { useConnection } from "./useConnection";
import styles from "./App.module.css";

type Load = { state: "loading" } | { state: "ready"; session: Session } | { state: "error"; message: string };

export function App() {
  const [load, setLoad] = useState<Load>({ state: "loading" });
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [stopped, setStopped] = useState(false);
  const connection = useConnection(!stopped);

  useEffect(() => {
    api.session().then(
      (session) => setLoad({ state: "ready", session }),
      (e: unknown) => setLoad({ state: "error", message: e instanceof Error ? e.message : String(e) }),
    );
  }, []);

  const quit = useCallback(async () => {
    await api.quit();
    setSettingsOpen(false);
    setStopped(true);
  }, []);

  if (stopped) {
    return (
      <div className={styles.stopped} role="status">
        <h1 className={styles.stoppedTitle}>{strings.connection.stopped}</h1>
        <p>{strings.connection.stoppedHint}</p>
      </div>
    );
  }

  const steps = [
    { label: strings.steps.load, state: "active" as const },
    { label: strings.steps.results, state: "disabled" as const, reason: strings.steps.resultsDisabled },
  ];

  return (
    <div className={styles.app}>
      <AppHeader
        steps={steps}
        actions={
          <Button
            variant="icon"
            aria-label={strings.header.settings}
            title={strings.header.settings}
            disabled={load.state !== "ready"}
            onClick={() => setSettingsOpen(true)}
          >
            <Icon name="gear" size={18} />
          </Button>
        }
      />
      {connection === "lost" && (
        <div className={styles.banner}>
          <Callout variant="danger" role="alert">
            <strong>{strings.connection.lost}</strong> {strings.connection.lostHint}
          </Callout>
        </div>
      )}
      {load.state === "loading" && <p className={styles.loading}>{strings.loading}</p>}
      {load.state === "error" && (
        <div className={styles.banner}>
          <Callout variant="danger" role="alert">
            {strings.connection.loadError}: {load.message}
          </Callout>
        </div>
      )}
      {load.state === "ready" && <LoadScreen a={load.session.sides.a} b={load.session.sides.b} />}
      {settingsOpen && load.state === "ready" && (
        <SettingsDialog session={load.session} onClose={() => setSettingsOpen(false)} onQuit={quit} />
      )}
    </div>
  );
}
