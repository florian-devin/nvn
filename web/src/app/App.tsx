import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, errorMessage, type SideLetter } from "../api/client";
import type {
  CompareOptions,
  DevicePair,
  Job,
  Preset,
  RunEvent,
  RunSummary,
  Session,
  Settings,
  Side,
  SideEvent,
} from "../api/types.gen";
import { AppHeader } from "../components/AppHeader";
import { Button } from "../components/Button";
import { Callout } from "../components/Callout";
import { Icon } from "../components/Icon";
import { LoadScreen } from "../screens/load/LoadScreen";
import { parseHash, writeHash } from "../lib/nav";
import { withoutPair, withPair } from "../lib/deviceMap";
import { ResultsScreen } from "../screens/results/ResultsScreen";
import { SettingsDialog } from "../screens/settings/SettingsDialog";
import { ShortcutsDialog } from "../screens/settings/ShortcutsDialog";
import { strings } from "../strings";
import { ClientContext } from "../lib/client";
import { defaultSettings, SettingsContext } from "../lib/settings";
import { ExportMenu } from "./ExportMenu";
import { useConnection, type EventName } from "./useConnection";
import styles from "./App.module.css";

type Load = { state: "loading" } | { state: "ready"; session: Session } | { state: "error"; message: string };

/** Shared state of the two screens. */
export interface AppState {
  sides: { a: Side; b: Side };
  jobs: Record<string, Job>;
  options: CompareOptions;
  presets: Preset[];
  run: RunSummary | null;
  runJob: string | null;
  workers: number;
  /** The options nvn started with and the layer that set each one (REQ-CFG-001). */
  initialOptions: CompareOptions;
  optionOrigins: Record<string, string>;
  /** Parameters text for both sides when the page opened (REQ-IN-013). */
  prelude: string;
}

/** Options differ from the run (classification fields compare too). */
export function optionsDiffer(a: CompareOptions, b: CompareOptions): boolean {
  return JSON.stringify(normalise(a)) !== JSON.stringify(normalise(b));
}

function normalise(o: CompareOptions) {
  return {
    ...o,
    ignore_params: [...o.ignore_params].sort(),
    path_separators: o.path_separators ? [...o.path_separators].sort() : null,
    exclude: o.exclude.filter((x) => x.trim() !== ""),
    extra: o.extra.filter((x) => x.trim() !== "" && !x.trim().startsWith("#")),
    device_map: o.device_map ?? [],
    values: Object.entries(o.values ?? {}).sort(([x], [y]) => (x < y ? -1 : 1)),
  };
}

export function App() {
  const [load, setLoad] = useState<Load>({ state: "loading" });
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [screen, setScreen] = useState<"load" | "results">("load");
  const [sides, setSides] = useState<{ a: Side; b: Side } | null>(null);
  const [jobs, setJobs] = useState<Record<string, Job>>({});
  const [options, setOptions] = useState<CompareOptions | null>(null);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [settings, setSettings] = useState<Settings>(defaultSettings);
  const [run, setRun] = useState<RunSummary | null>(null);
  const [runJob, setRunJob] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);
  const [pairFocus, setPairFocus] = useState<DevicePair | null>(null);
  const pendingRun = useRef<string | null>(null);
  // Comparison jobs that ended (job.done or job.failed received).
  const finishedJobs = useRef(new Set<string>());
  const runRef = useRef<RunSummary | null>(null);
  useEffect(() => {
    runRef.current = run;
  }, [run]);

  const refreshSide = useCallback((s: SideLetter) => {
    api.side(s).then(
      (side) => setSides((cur) => (cur ? { ...cur, [s]: side } : cur)),
      (e: unknown) => setBanner(errorMessage(e)),
    );
  }, []);

  const loadRun = useCallback((id: string, open: boolean) => {
    api.runSummary(id).then(
      (r) => {
        if (r.state === "running") return;
        if (pendingRun.current === id) pendingRun.current = null;
        setRunJob(null);
        if (r.state === "cancelled") return;
        setRun(r);
        if (r.state === "done") setOptions((o) => (o ? { ...o, ...classification(r.options) } : o));
        if (open) setScreen("results");
      },
      (e: unknown) => setBanner(errorMessage(e)),
    );
  }, []);

  const onEvent = useCallback(
    (name: EventName, data: unknown) => {
      switch (name) {
        case "job.progress":
        case "job.done":
        case "job.failed": {
          const j = data as Job;
          setJobs((cur) => ({ ...cur, [j.id]: j }));
          if (j.kind === "compare" && name !== "job.progress") {
            finishedJobs.current.add(j.id);
            setRunJob((cur) => (cur === j.id ? null : cur));
          }
          break;
        }
        case "side.changed":
          refreshSide((data as SideEvent).side as SideLetter);
          break;
        case "run.updated": {
          const ev = data as RunEvent;
          const mine = pendingRun.current === ev.run;
          const cur = runRef.current;
          if (mine || cur?.id === ev.run || !cur) loadRun(ev.run, mine);
          break;
        }
      }
    },
    [refreshSide, loadRun],
  );

  const connection = useConnection(!stopped, onEvent);

  useEffect(() => {
    // The settings are optional: without them the defaults apply.
    api.config().then(setSettings, () => {});
    Promise.all([api.session(), api.presets()]).then(
      ([session, ps]) => {
        setLoad({ state: "ready", session });
        setSides({ a: session.sides.a, b: session.sides.b });
        setOptions(session.options);
        setPresets(ps);
        for (const s of [session.sides.a, session.sides.b]) {
          if (s.job)
            api.job(s.job).then(
              (j) => setJobs((cur) => ({ ...cur, [j.id]: j })),
              () => {},
            );
        }
        // A results fragment reopens the latest result (REQ-FLT-004).
        const wanted = parseHash(window.location.hash)?.screen === "results";
        if (session.latest_run) {
          pendingRun.current = session.auto_run ? session.latest_run : null;
          loadRun(session.latest_run, session.auto_run || wanted);
        } else if (session.auto_run) {
          setScreen("results");
        }
      },
      (e: unknown) => setLoad({ state: "error", message: e instanceof Error ? e.message : String(e) }),
    );
  }, [loadRun]);

  // The Load screen has its own fragment; back and forward switch screens.
  // The first render keeps the URL the page was opened with: no fragment
  // is the Load screen, and a results fragment is restored once the latest
  // run is loaded. "#/load" is written when coming back from the results.
  const opened = useRef(false);
  useEffect(() => {
    if (screen !== "load" || load.state !== "ready") return;
    if (!opened.current) {
      opened.current = true;
      return;
    }
    writeHash({ screen: "load", tab: "devices", view: {} }, true);
  }, [screen, load.state]);
  useEffect(() => {
    const onPop = () => {
      const nav = parseHash(window.location.hash);
      if (nav?.screen === "load") setScreen("load");
      else if (nav?.screen === "results" && runRef.current?.state === "done") setScreen("results");
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const quit = useCallback(async () => {
    await api.quit();
    setSettingsOpen(false);
    setStopped(true);
  }, []);

  const compare = useCallback(
    async (with_?: CompareOptions) => {
      const o = with_ ?? options;
      if (!o) return;
      try {
        const started = await api.run(o);
        pendingRun.current = started.run;
        setScreen("results");
        // A quick comparison can end before the answer to POST /runs: its
        // job.done and run.updated events were already handled.
        if (finishedJobs.current.has(started.job)) loadRun(started.run, true);
        else setRunJob(started.job);
      } catch (e) {
        setBanner(errorMessage(e));
      }
    },
    [options, loadRun],
  );

  // Pair with… and Unpair change device_map and compare again
  // (specs/ui/screens/devices.md#pairing-devices-by-hand).
  const pair = useCallback(
    (p: DevicePair | null, drop: DevicePair[]) => {
      if (!options) return;
      const kept = drop.reduce((m, d) => withoutPair(m, d), options.device_map ?? []);
      const next = { ...options, device_map: p ? withPair(kept, p) : kept };
      setOptions(next);
      setPairFocus(p);
      void compare(next);
    },
    [options, compare],
  );

  const cancelRun = useCallback(() => {
    if (runJob) void api.cancel(runJob);
  }, [runJob]);

  // While a load or comparison job runs, closing the window or the tab
  // asks for confirmation (REQ-UI-022). The state comes from the sides
  // (refreshed on side.changed) and the comparison job, not from the job
  // events, so that a missed job.done cannot keep the question.
  const busy = !!runJob || (!!sides && [sides.a, sides.b].some((sd) => sd.state === "loading"));
  useEffect(() => {
    if (!busy || stopped) return;
    const ask = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      // Older engines show the dialog only when returnValue is set.
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, [busy, stopped]);

  const stale = useMemo(() => {
    if (!run || run.state !== "done" || !sides || !options) return false;
    return (
      optionsDiffer(options, run.options) ||
      sides.a.generation !== run.a.generation ||
      sides.b.generation !== run.b.generation
    );
  }, [run, sides, options]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT");
      if (e.key === "?" && !typing && !e.ctrlKey && !e.metaKey) {
        e.preventDefault();
        setShortcutsOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (stopped) {
    return (
      <div className={styles.stopped} role="status">
        <h1 className={styles.stoppedTitle}>{strings.connection.stopped}</h1>
        <p>{strings.connection.stoppedHint}</p>
      </div>
    );
  }

  const hasResult = !!run && run.state === "done";
  const steps = [
    {
      label: strings.steps.load,
      state: screen === "load" ? ("active" as const) : ("done" as const),
      onSelect: () => setScreen("load"),
    },
    {
      label: strings.steps.results,
      state:
        screen === "results"
          ? ("active" as const)
          : hasResult || runJob
            ? ("done" as const)
            : ("disabled" as const),
      reason: strings.steps.resultsDisabled,
      onSelect: () => setScreen("results"),
    },
  ];

  const ready = load.state === "ready" && sides && options;
  const state: AppState | null = ready
    ? {
        sides,
        jobs,
        options,
        presets,
        run,
        runJob,
        workers: load.session.resources.workers,
        initialOptions: load.session.options,
        optionOrigins: load.session.option_origins ?? {},
        prelude: load.session.prelude ?? "",
      }
    : null;

  return (
    <ClientContext.Provider value={load.state === "ready" ? (load.session.client ?? "browser") : "browser"}>
      <SettingsContext.Provider value={{ settings, setSettings }}>
        <div className={styles.app}>
          <AppHeader
            steps={steps}
            actions={
              <>
                {screen === "results" && hasResult && (
                  <>
                    <Button
                      variant={stale ? "primary" : "secondary"}
                      className={stale ? styles.pulse : undefined}
                      disabled={!!runJob}
                      onClick={() => void compare()}
                    >
                      {strings.header.rerun}
                    </Button>
                    <ExportMenu run={run.id} library={run.mode === "libraries"} />
                  </>
                )}
                <a className={styles.docs} href="/docs" target="_blank" rel="noopener">
                  {strings.header.docs}
                </a>
                <Button
                  variant="icon"
                  aria-label={strings.header.settings}
                  title={strings.header.settings}
                  disabled={load.state !== "ready"}
                  onClick={() => setSettingsOpen(true)}
                >
                  <Icon name="gear" size={18} />
                </Button>
              </>
            }
          />
          {connection === "lost" && (
            <div className={styles.banner}>
              <Callout variant="danger" role="alert">
                <strong>{strings.connection.lost}</strong> {strings.connection.lostHint}
              </Callout>
            </div>
          )}
          {banner && (
            <div className={styles.banner}>
              <Callout variant="danger" role="alert">
                <span className={styles.bannerText}>{banner}</span>
                <Button variant="ghost" size={32} onClick={() => setBanner(null)}>
                  {strings.common.close}
                </Button>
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
          {state && screen === "load" && (
            <LoadScreen
              state={state}
              disabled={connection === "lost"}
              onOptions={setOptions}
              onPresets={setPresets}
              onCompare={() => void compare()}
              onViewResults={() => setScreen("results")}
              upToDate={hasResult && !stale}
              onError={setBanner}
            />
          )}
          {state && screen === "results" && (
            <ResultsScreen
              state={state}
              stale={stale}
              onRerun={() => void compare()}
              onCancel={cancelRun}
              onBack={() => setScreen("load")}
              onRun={(r) => {
                setRun(r);
                setOptions((o) => (o ? { ...o, ...classification(r.options) } : o));
              }}
              onError={setBanner}
              onPair={pair}
              pairFocus={pairFocus}
              onPairFocused={() => setPairFocus(null)}
            />
          )}
          {settingsOpen && load.state === "ready" && (
            <SettingsDialog
              session={load.session}
              presets={presets}
              run={run?.state === "done" ? run.id : ""}
              onPresets={setPresets}
              onClose={() => setSettingsOpen(false)}
              onQuit={quit}
            />
          )}
          {shortcutsOpen && <ShortcutsDialog onClose={() => setShortcutsOpen(false)} />}
        </div>
      </SettingsContext.Provider>
    </ClientContext.Provider>
  );
}

/** The classification options of a run (changed on the results screen). */
function classification(o: CompareOptions): Partial<CompareOptions> {
  return { tolerance: o.tolerance, ignore_params: o.ignore_params, ignore_params_for: o.ignore_params_for };
}
