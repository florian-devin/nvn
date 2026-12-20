import { useCallback, useEffect, useRef, useState } from "react";
import type { DevicePair, RunSummary } from "../../api/types.gen";
import { optionsDiffer, type AppState } from "../../app/App";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { JobProgress, LinkButton, StatCard, StatusMarker, SummaryPill, Tabs } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { SideBadge } from "../../components/SideBadge";
import { count, duration, percent } from "../../lib/format";
import {
  isTab,
  libraryTabs,
  netlistTabs,
  parseHash,
  writeHash,
  type TabId,
  type ViewState,
} from "../../lib/nav";
import { strings } from "../../strings";
import { CapacitanceView } from "./CapacitanceView";
import { DevicesView } from "./DevicesView";
import { LibraryCards } from "./LibraryCards";
import { ModelsView } from "./ModelsView";
import { SectionsView } from "./SectionsView";
import { NetsView } from "./NetsView";
import { SourceView } from "./SourceView";
import { SettingsView } from "./SettingsView";
import { SubcktsView } from "./SubcktsView";
import { WaiversDrawer } from "./Waivers";
import styles from "./ResultsScreen.module.css";

interface ResultsScreenProps {
  state: AppState;
  stale: boolean;
  onRerun: () => void;
  onCancel: () => void;
  onBack: () => void;
  onRun: (r: RunSummary) => void;
  onError: (m: string) => void;
  /**
   * Adds a manual device pair (or none) after dropping the given entries,
   * and compares again.
   */
  onPair: (pair: DevicePair | null, drop: DevicePair[]) => void;
  /** The manual pair to select once its run is shown. */
  pairFocus: DevicePair | null;
  onPairFocused: () => void;
}

type Views = Record<TabId, ViewState>;

const emptyViews = (): Views => ({
  devices: {},
  capacitance: {},
  nets: {},
  subckts: {},
  settings: {},
  source: {},
  models: {},
  sections: {},
});

/** The tab and view state in the URL fragment when the screen opens. */
function initialNav(): { tab: TabId; views: Views } {
  const nav = parseHash(window.location.hash);
  const views = emptyViews();
  if (nav && nav.screen === "results") {
    views[nav.tab] = nav.view;
    return { tab: nav.tab, views };
  }
  return { tab: "devices", views };
}

/** Results shell (specs/ui/screens/results-shell.md). */
export function ResultsScreen({
  state,
  stale,
  onRerun,
  onCancel,
  onBack,
  onRun,
  onError,
  onPair,
  pairFocus,
  onPairFocused,
}: ResultsScreenProps) {
  const t = strings.results;
  const { run, runJob } = state;
  const job = runJob ? state.jobs[runJob] : undefined;
  const [waiversOpen, setWaiversOpen] = useState(false);
  const [nav, setNav] = useState(initialNav);
  const done = run && run.state === "done" ? run : null;
  const lib = done?.library ?? null;
  // In library mode the tabs that need a circuit are hidden (REQ-UI-012).
  const tabs = lib ? libraryTabs((lib.kinds["subckt"] ?? 0) > 0) : netlistTabs;
  const tabsRef = useRef(tabs);
  useEffect(() => {
    tabsRef.current = tabs;
  });
  const views = nav.views;
  const tab: TabId = tabs.includes(nav.tab) ? nav.tab : (tabs[0] ?? "devices");

  // Navigation state lives in the URL fragment (REQ-FLT-004): tab changes
  // and cross-links add a history entry, view changes replace it.
  const navigate = useCallback((next: TabId, view: ViewState, push: boolean) => {
    setNav((cur) => ({ tab: next, views: { ...cur.views, [next]: view } }));
    writeHash({ screen: "results", tab: next, view }, push);
  }, []);
  const setView = useCallback((v: ViewState) => navigate(tab, v, false), [navigate, tab]);
  const go = useCallback((next: TabId, v: ViewState) => navigate(next, v, true), [navigate]);
  const selectTab = (next: string) => {
    if (isTab(next) && next !== tab) navigate(next, views[next], true);
  };
  const setQuery = (q: string) => go(lib ? "models" : "devices", { q });

  useEffect(() => {
    writeHash(
      { screen: "results", tab, view: views[tab] },
      parseHash(window.location.hash)?.screen !== "results",
    );
    const onPop = () => {
      const n = parseHash(window.location.hash);
      if (n && n.screen === "results")
        setNav((cur) => ({ tab: n.tab, views: { ...cur.views, [n.tab]: n.view } }));
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
    // Only on mount: later states are written by navigate.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !runJob) {
        e.preventDefault();
        onRerun();
        return;
      }
      const el = e.target as HTMLElement | null;
      const typing = el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT");
      if (!typing && !e.ctrlKey && !e.metaKey && !e.altKey && e.key >= "1" && e.key <= "6") {
        const next = tabsRef.current[Number(e.key) - 1];
        if (next) {
          e.preventDefault();
          setNav((cur) => {
            writeHash({ screen: "results", tab: next, view: cur.views[next] }, true);
            return { ...cur, tab: next };
          });
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onRerun, runJob]);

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
          {lib ? (
            <SummaryPill
              topology=""
              library
              differences={lib.differences}
              total={Object.values(lib.kinds).reduce((n, x) => n + x, 0)}
            />
          ) : (
            <SummaryPill topology={done.topology} differences={done.differences} total={done.total} />
          )}
          <span className={styles.meta} title={reductionText(done)}>
            {t.meta(
              duration(done.elapsed_ms),
              done.workers,
              tol,
              done.options.preset,
              modified,
              done.settings_differ,
            )}
          </span>
          <LinkButton onClick={() => setWaiversOpen(true)}>
            {Object.keys(done.waivers).length > 0
              ? strings.waivers.counts(done.waivers["applied"] ?? 0, done.waivers["stale"] ?? 0)
              : strings.waivers.open}
          </LinkButton>
        </div>
      )}
      {waiversOpen && done && <WaiversDrawer run={done.id} onClose={() => setWaiversOpen(false)} />}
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
          {lib && tab === "models" && (
            <LibraryCards
              run={done}
              summary={lib}
              onQuery={setQuery}
              onSections={() => go("sections", views.sections)}
            />
          )}
          {tab === "devices" && (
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
                onClick={() => go("capacitance", views.capacitance)}
              />
            </div>
          )}
          <Tabs
            active={tab}
            onSelect={selectTab}
            tabs={tabs.map((id) => ({
              id,
              label: id === "models" || id === "sections" ? strings.library.tabs[id] : t.tabs[id],
              count: lib
                ? id === "models"
                  ? count(lib.items)
                  : id === "sections"
                    ? count(lib.sections_differing)
                    : id === "subckts"
                      ? count(lib.subckts.mismatch + lib.subckts.a_only + lib.subckts.b_only)
                      : undefined
                : id === "devices"
                  ? count(done.differences)
                  : id === "capacitance"
                    ? count(done.cap_outside)
                    : id === "nets"
                      ? count(done.nets_paired + done.nets_unpaired_a)
                      : id === "settings" && done.settings_compared
                        ? count(done.settings_differ)
                        : undefined,
              tone: !lib && id === "settings" && done.settings_differ > 0 ? ("warning" as const) : undefined,
            }))}
          />
          <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`}>
            {tab === "devices" && (
              <DevicesView
                key={done.id}
                run={done}
                view={views.devices}
                onView={setView}
                go={go}
                onRun={onRun}
                onError={onError}
                onPair={runJob ? undefined : onPair}
                pairFocus={pairFocus}
                onPairFocused={onPairFocused}
              />
            )}
            {tab === "capacitance" && (
              <CapacitanceView
                key={done.id}
                run={done}
                view={views.capacitance}
                onView={setView}
                go={go}
                onError={onError}
              />
            )}
            {tab === "nets" && (
              <NetsView
                key={done.id}
                run={done}
                view={views.nets}
                onView={setView}
                go={go}
                onError={onError}
              />
            )}
            {tab === "models" && (
              <ModelsView
                key={done.id}
                run={done}
                view={views.models}
                onView={setView}
                go={go}
                onRun={onRun}
                onError={onError}
              />
            )}
            {tab === "sections" && (
              <SectionsView
                key={done.id}
                run={done}
                view={views.sections}
                onView={setView}
                go={go}
                onRun={onRun}
                onError={onError}
              />
            )}
            {tab === "subckts" && lib && (
              <ModelsView
                key={`${done.id}-cells`}
                run={done}
                view={views.subckts}
                onView={setView}
                go={go}
                onRun={onRun}
                onError={onError}
                kind="subckt"
              />
            )}
            {tab === "subckts" && !lib && (
              <SubcktsView
                key={done.id}
                run={done}
                view={views.subckts}
                onView={setView}
                go={go}
                onError={onError}
              />
            )}
            {tab === "settings" && !lib && (
              <SettingsView
                key={done.id}
                run={done}
                view={views.settings}
                onView={setView}
                go={go}
                onError={onError}
              />
            )}
            {tab === "source" && (
              <SourceView
                key={done.id}
                run={done}
                view={views.source}
                devices={views.devices}
                onView={setView}
                go={go}
                onError={onError}
              />
            )}
          </div>
        </>
      )}
    </main>
  );
}

function reductionText(r: RunSummary): string {
  const side = (n: string, x: RunSummary["reduction_a"]) =>
    `${n}: ${x.merged_caps} caps merged, ${x.merged_mos} MOS merged, ${x.merged_series_r} series R merged, ` +
    `${x.merged_mos_stacks} MOS stack devices merged, ` +
    `${x.dropped_shorted} shorted dropped, ${x.folded_resistors} parasitic R folded, ${x.dropped_caps} caps below min_cap`;
  const diags =
    r.errors + r.warnings > 0
      ? `\n${r.errors} errors, ${r.warnings} warnings\n${r.diagnostics.join("\n")}`
      : "";
  return `${side("A", r.reduction_a)}\n${side("B", r.reduction_b)}${diags}`;
}
