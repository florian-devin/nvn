import { useEffect, useState } from "react";
import type { RunSummary } from "../../api/types.gen";
import { optionsDiffer, type AppState } from "../../app/App";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { JobProgress, StatCard, StatusMarker, SummaryPill, Tabs } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { SideBadge } from "../../components/SideBadge";
import { count, duration, percent } from "../../lib/format";
import { strings } from "../../strings";
import { DevicesView } from "./DevicesView";
import styles from "./ResultsScreen.module.css";

interface ResultsScreenProps {
  state: AppState;
  stale: boolean;
  onRerun: () => void;
  onCancel: () => void;
  onBack: () => void;
  onRun: (r: RunSummary) => void;
  onError: (m: string) => void;
}

const tabIds = ["devices", "capacitance", "nets", "subckts", "source"] as const;

/** Results shell (specs/ui/screens/results-shell.md). */
export function ResultsScreen({
  state,
  stale,
  onRerun,
  onCancel,
  onBack,
  onRun,
  onError,
}: ResultsScreenProps) {
  const t = strings.results;
  const { run, runJob } = state;
  const job = runJob ? state.jobs[runJob] : undefined;
  const [query, setQueryState] = useState<{ q: string; n: number } | null>(null);
  const setQuery = (q: string) => setQueryState((cur) => ({ q, n: (cur?.n ?? 0) + 1 }));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !runJob) {
        e.preventDefault();
        onRerun();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onRerun, runJob]);

  const done = run && run.state === "done" ? run : null;
  const preset = state.presets.find((p) => p.name === done?.options.preset);
  const modified = !!(
    preset &&
    done &&
    optionsDiffer({ ...preset.options, preset: done.options.preset }, done.options)
  );
  const tol = done ? percent(done.options.tolerance) : "";

  return (
    <main className={styles.page}>
      {done && (
        <div className={styles.runLine}>
          <span className={styles.input}>
            <SideBadge side="A" small />
            <span className={styles.file} title={done.a.entry}>
              {done.a.entry_name}
            </span>
            <span className={styles.dialect}>{done.a.dialect}</span>
          </span>
          <Icon name="swapH" size={16} className={styles.faint} />
          <span className={styles.input}>
            <SideBadge side="B" small />
            <span className={styles.file} title={done.b.entry}>
              {done.b.entry_name}
            </span>
            <span className={styles.dialect}>{done.b.dialect}</span>
          </span>
          <SummaryPill topology={done.topology} differences={done.differences} total={done.total} />
          <span className={styles.meta} title={reductionText(done)}>
            {t.meta(duration(done.elapsed_ms), done.workers, tol, done.options.preset, modified)}
          </span>
        </div>
      )}
      {done && done.scope.length > 0 && (
        <ul className={styles.scope}>
          {done.scope.map((s) => (
            <li key={s.query} title={s.examples.join("\n")}>
              {t.scope(s.excluded_a, s.excluded_b, s.query)}
            </li>
          ))}
        </ul>
      )}
      {stale && done && !runJob && (
        <Callout variant="warning" role="status">
          <span className={styles.staleText}>{t.stale}</span>
          <Button size={32} onClick={onRerun}>
            {strings.header.rerun}
          </Button>
        </Callout>
      )}
      {run && run.state === "failed" && !runJob && (
        <Callout variant="danger" role="alert">
          <strong>{t.failed}</strong>
          <div>
            {run.error?.message} {run.error && `[${run.error.code}]`}
          </div>
          <div className={styles.actions}>
            <Button size={32} onClick={onBack}>
              {t.back}
            </Button>
          </div>
        </Callout>
      )}
      {job && (
        <div className={styles.running}>
          <JobProgress job={job} onCancel={onCancel} />
        </div>
      )}
      {!done && runJob && !job && <p className={styles.faint}>{t.running}…</p>}
      {done && (
        <>
          <div className={styles.cards}>
            <StatCard
              label={t.cards.matched}
              marker={<StatusMarker status="identical" />}
              value={count(done.matched)}
              total={count(done.total)}
              progress={done.total ? done.matched / done.total : 0}
              onClick={() => setQuery("status:identical,mismatch")}
            />
            <StatCard
              label={t.cards.mismatches}
              marker={<StatusMarker status="mismatch" />}
              value={count(done.by_status["mismatch"] ?? 0)}
              sub={t.cards.outside(tol)}
              onClick={() => setQuery("status:mismatch")}
            />
            {(done.by_status["conn"] ?? 0) > 0 && (
              <StatCard
                label={t.cards.conn}
                marker={<StatusMarker status="conn" />}
                value={count(done.by_status["conn"] ?? 0)}
                sub={t.cards.connSub}
                onClick={() => setQuery("status:conn")}
              />
            )}
            <StatCard
              label={t.cards.aOnly}
              marker={<StatusMarker status="a-only" />}
              value={count(done.by_status["a-only"] ?? 0)}
              sub={t.cards.aOnlySub}
              onClick={() => setQuery("status:a-only")}
            />
            <StatCard
              label={t.cards.bOnly}
              marker={<StatusMarker status="b-only" />}
              value={count(done.by_status["b-only"] ?? 0)}
              sub={t.cards.bOnlySub}
              onClick={() => setQuery("status:b-only")}
            />
            <StatCard
              label={t.cards.caps}
              marker={<Icon name="capacitor" size={14} />}
              value={count(done.cap_outside)}
              total={count(done.cap_pairs)}
              sub={t.cards.capsSub(count(done.caps_b))}
            />
          </div>
          <Tabs
            active="devices"
            onSelect={() => {}}
            tabs={tabIds.map((id) => ({
              id,
              label: t.tabs[id],
              count:
                id === "devices"
                  ? count(done.differences)
                  : id === "capacitance"
                    ? count(done.cap_outside)
                    : id === "nets"
                      ? count(done.nets_paired + done.nets_unpaired_a)
                      : undefined,
              disabled: id !== "devices",
              reason: t.tabs.later,
            }))}
          />
          <div role="tabpanel" id="panel-devices" aria-labelledby="tab-devices">
            <DevicesView key={done.id} run={done} external={query} onRun={onRun} onError={onError} />
          </div>
        </>
      )}
    </main>
  );
}

function reductionText(r: RunSummary): string {
  const side = (n: string, x: RunSummary["reduction_a"]) =>
    `${n}: ${x.merged_caps} caps merged, ${x.merged_mos} MOS merged, ${x.merged_series_r} series R merged, ` +
    `${x.dropped_shorted} shorted dropped, ${x.folded_resistors} parasitic R folded, ${x.dropped_caps} caps below min_cap`;
  const diags =
    r.errors + r.warnings > 0
      ? `\n${r.errors} errors, ${r.warnings} warnings\n${r.diagnostics.join("\n")}`
      : "";
  return `${side("A", r.reduction_a)}\n${side("B", r.reduction_b)}${diags}`;
}
