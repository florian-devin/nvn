import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import type { Job } from "../api/types.gen";
import { bytes, count, cssKey, duration, signedPercent } from "../lib/format";
import { strings } from "../strings";
import { Button } from "./Button";
import { Icon, type IconName } from "./Icon";
import { roomInWindow, useResizable } from "./Resize";
import styles from "./Display.module.css";

const statusText: Record<string, string> = strings.status.badge;

/** Status text badge: ≠ Param, ≠ Nets, A only, B only, Waived (REQ-UI-003). */
export function StatusBadge({ status, label }: { status: string; label?: string }) {
  const text = label ?? statusText[status];
  if (!text) return <span className="visually-hidden">{strings.status.names.identical}</span>;
  return <span className={`${styles.statusBadge} ${styles[cssKey("st-" + status)]}`}>{text}</span>;
}

/** Status marker of facets and stat cards: dot, square, letter. */
export function StatusMarker({ status }: { status: string }) {
  switch (status) {
    case "a-only":
      return <span className={`${styles.letter} ${styles.letterA}`}>A</span>;
    case "b-only":
      return <span className={`${styles.letter} ${styles.letterB}`}>B</span>;
    case "mismatch":
      return <span className={`${styles.marker} ${styles.square}`} aria-hidden="true" />;
    case "conn":
      return <span className={`${styles.marker} ${styles.conn}`} aria-hidden="true" />;
    case "waived":
      return <span className={`${styles.marker} ${styles.waived}`} aria-hidden="true" />;
  }
  return <span className={`${styles.marker} ${styles.dot}`} aria-hidden="true" />;
}

/** Signed relative difference: +7.1 %. */
export function DeltaBadge({ delta, text }: { delta?: number; text?: string }) {
  if (text === undefined && (delta === undefined || delta === 0)) return null;
  return <span className={styles.delta}>{text ?? signedPercent(delta ?? 0)}</span>;
}

/** Tiny outline label: auto-mapped, merged ×2. */
export function OutlineBadge({ children, title }: { children: ReactNode; title?: string }) {
  return (
    <span className={styles.outline} title={title}>
      {children}
    </span>
  );
}

/** Result pill: identical, differences or topology differs. */
export function SummaryPill({
  topology,
  differences,
  total,
  library,
}: {
  topology: string;
  differences: number;
  total: number;
  /** A library run: counts items, not devices. */
  library?: boolean;
}) {
  const t = strings.results.pill;
  let cls = styles.pillOk;
  let text = library ? strings.library.pill.identical(count(total)) : t.identical(count(total));
  if (library) {
    if (differences > 0) {
      cls = styles.pillWarn;
      text = strings.library.pill.differs(count(differences));
    }
  } else if (topology === "differs") {
    cls = styles.pillDanger;
    text = t.differs(count(differences));
  } else if (differences > 0) {
    cls = styles.pillWarn;
    text = t.matches(count(differences));
  }
  return (
    <span className={`${styles.pill} ${cls}`} role="status">
      {text}
    </span>
  );
}

/** Dialect pill: "Eldo · detected", assumed variant in warning colours. */
export function DialectBadge({ dialect, confidence }: { dialect: string; confidence: string }) {
  const name = strings.dialectNames[dialect as keyof typeof strings.dialectNames] ?? dialect;
  return (
    <span
      className={`${styles.dialect} ${confidence === "assumed" ? styles.assumed : ""}`}
      title={strings.load.confidenceHint[confidence as keyof typeof strings.load.confidenceHint]}
    >
      <Icon name={confidence === "assumed" ? "warning" : "check"} size={12} />
      {name} · {confidence}
    </span>
  );
}

/** Stat card; clickable when onClick is set. */
export function StatCard({
  label,
  marker,
  value,
  total,
  sub,
  progress,
  onClick,
  active,
  compact,
}: {
  label: string;
  marker?: ReactNode;
  value: string;
  total?: string;
  sub?: string;
  progress?: number;
  onClick?: () => void;
  active?: boolean;
  /** Label and value on one line, for views that leave the height to a table. */
  compact?: boolean;
}) {
  const cls = compact ? `${styles.stat} ${styles.statCompact}` : styles.stat;
  const body = (
    <>
      <span className={styles.statLabel}>
        {marker}
        {label}
      </span>
      <span className={styles.statValue}>
        {value}
        {total && <span className={styles.statTotal}> / {total}</span>}
      </span>
      {sub && <span className={styles.statSub}>{sub}</span>}
      {progress !== undefined && (
        <span className={styles.bar} aria-hidden="true">
          <span style={{ width: `${Math.round(progress * 100)}%` }} />
        </span>
      )}
    </>
  );
  if (onClick) {
    return (
      <button type="button" className={`${cls} ${styles.statButton}`} onClick={onClick} aria-pressed={active}>
        {body}
      </button>
    );
  }
  return <div className={cls}>{body}</div>;
}

export interface TabItem {
  id: string;
  label: string;
  count?: string;
  /** "warning" shows the count in the warning tone. */
  tone?: "warning";
  disabled?: boolean;
  reason?: string;
}

/** Tabs with counts; arrow keys move between tabs. */
export function Tabs({
  tabs,
  active,
  onSelect,
}: {
  tabs: TabItem[];
  active: string;
  onSelect: (id: string) => void;
}) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const onKey = (e: KeyboardEvent, i: number) => {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    const enabled = tabs.map((t, k) => (t.disabled ? -1 : k)).filter((k) => k >= 0);
    const pos = enabled.indexOf(i);
    const next = enabled[(pos + (e.key === "ArrowRight" ? 1 : enabled.length - 1)) % enabled.length];
    if (next === undefined) return;
    const tab = tabs[next];
    if (tab) {
      onSelect(tab.id);
      refs.current[next]?.focus();
    }
  };
  return (
    <div role="tablist" className={styles.tabs}>
      {tabs.map((t, i) => (
        <button
          key={t.id}
          ref={(el) => {
            refs.current[i] = el;
          }}
          role="tab"
          id={`tab-${t.id}`}
          aria-selected={t.id === active}
          aria-controls={`panel-${t.id}`}
          tabIndex={t.id === active ? 0 : -1}
          disabled={t.disabled}
          title={t.disabled ? t.reason : undefined}
          className={styles.tab}
          onClick={() => onSelect(t.id)}
          onKeyDown={(e) => onKey(e, i)}
        >
          {t.label}
          {t.count !== undefined && (
            <span className={`${styles.tabCount} ${t.tone === "warning" ? styles.tabCountWarning : ""}`}>
              {t.count}
            </span>
          )}
        </button>
      ))}
    </div>
  );
}

/** Right-side overlay panel; Esc closes. */
const drawerBounds = { min: 360, max: 1800, initial: 560 };
const wideDrawerBounds = { min: 480, max: 1800, initial: 960 };

export function Drawer({
  title,
  onClose,
  children,
  wide,
  sizeKey,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
  /** Key under which the width chosen with the mouse is remembered. */
  sizeKey?: string;
}) {
  const titleId = useId();
  const bounds = wide ? wideDrawerBounds : drawerBounds;
  const sized = useResizable(
    sizeKey ?? (wide ? "drawer-wide" : "drawer"),
    bounds,
    "--drawer-width",
    "left",
    strings.common.resize,
    roomInWindow,
  );
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    ref.current?.focus();
    return () => previous?.focus();
  }, []);
  return (
    <div className={styles.drawerBackdrop} onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <aside
        ref={ref}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className={`${styles.drawer} ${wide ? styles.drawerWide : ""}`}
        style={{ width: sized.width }}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            onClose();
          }
        }}
      >
        {sized.handle}
        <div className={styles.drawerHead}>
          <h2 id={titleId} className={styles.drawerTitle}>
            {title}
          </h2>
          <Button variant="icon" size={32} aria-label={strings.common.close} onClick={onClose}>
            <Icon name="close" size={16} />
          </Button>
        </div>
        <div className={styles.drawerBody}>{children}</div>
      </aside>
    </div>
  );
}

const stageOrder = [
  "loading",
  "elaborating",
  "normalising",
  "scope",
  "reducing",
  "matching",
  "diffing",
  "locating",
  "probing",
  "scanning",
];

/** Stages whose bytes read make a progress bar. */
const readingStages = new Set(["loading", "probing", "scanning"]);

/** Job progress: stage list, files and bytes, throughput, Cancel. */
export function JobProgress({
  job,
  onCancel,
  compact,
}: {
  job: Job;
  onCancel?: () => void;
  compact?: boolean;
}) {
  const t = strings.job;
  const frac = job.bytes > 0 ? Math.min(1, job.bytes_done / job.bytes) : undefined;
  const secs = job.elapsed_ms / 1000;
  const rate = secs > 0.2 && job.bytes_done > 0 ? `${bytes(job.bytes_done / secs)}/s` : "";
  const stages =
    job.kind === "compare" ? t.compareStages : job.kind === "rescan" ? t.rescanStages : t.loadStages;
  const cur = stageOrder.indexOf(job.stage);
  return (
    <div className={styles.job} role="status" aria-live="polite">
      <div className={styles.jobHead}>
        <span className={styles.spinner} aria-hidden="true" />
        <span className={styles.jobStage}>{t.stage[job.stage as keyof typeof t.stage] ?? job.stage}…</span>
        <span className={styles.jobMeta}>
          {job.files > 0 && t.files(count(job.files_done), count(job.files))}
          {rate && ` · ${rate}`}
          {` · ${duration(job.elapsed_ms)}`}
        </span>
        {onCancel && (
          <Button size={32} onClick={onCancel}>
            {strings.common.cancel}
          </Button>
        )}
      </div>
      {frac !== undefined && readingStages.has(job.stage) && (
        <span
          className={styles.bar}
          role="progressbar"
          aria-label={t.progressLabel}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(frac * 100)}
        >
          <span style={{ width: `${Math.round(frac * 100)}%` }} />
        </span>
      )}
      {!compact && (
        <ol className={styles.stages}>
          {stages.map((s) => {
            const k = stageOrder.indexOf(s.id);
            const state = k < cur ? "done" : k === cur ? "current" : "todo";
            return (
              <li key={s.id} className={styles[state]}>
                <Icon name={state === "done" ? "check" : "chevronRight"} size={12} />
                {s.label}
              </li>
            );
          })}
        </ol>
      )}
    </div>
  );
}

export interface FacetOption {
  value: string;
  label: string;
  count: number;
  checked: boolean;
  marker?: ReactNode;
}

/** Facet: overline title, checkbox rows with counts, "Show all" after 8. */
export function FacetGroup({
  title,
  options,
  onToggle,
  limit = 8,
}: {
  title: string;
  options: FacetOption[];
  onToggle: (value: string) => void;
  limit?: number;
}) {
  const [all, setAll] = useState(false);
  const id = useId();
  const shown = all ? options : options.slice(0, limit);
  return (
    <section className={styles.facet} aria-labelledby={id}>
      <h3 id={id} className={styles.facetTitle}>
        {title}
      </h3>
      <ul className={styles.facetList}>
        {shown.map((o) => (
          <li key={o.value}>
            <label className={styles.facetItem}>
              <input type="checkbox" checked={o.checked} onChange={() => onToggle(o.value)} />
              {o.marker}
              <span className={styles.facetLabel} title={o.label}>
                {o.label}
              </span>
              <span className={styles.facetCount}>{count(o.count)}</span>
            </label>
          </li>
        ))}
        {options.length === 0 && <li className={styles.facetEmpty}>{strings.common.none}</li>}
      </ul>
      {options.length > limit && (
        <button type="button" className={styles.linkButton} onClick={() => setAll(!all)}>
          {all ? strings.common.showFewer : strings.common.showAll(options.length)}
        </button>
      )}
    </section>
  );
}

/** Icon, sentence and an optional action. */
export function EmptyState({
  icon = "search",
  children,
  action,
}: {
  icon?: IconName;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className={styles.empty}>
      <Icon name={icon} size={20} />
      <p>{children}</p>
      {action}
    </div>
  );
}

/** A button styled as a link. */
export function LinkButton({
  children,
  onClick,
  title,
}: {
  children: ReactNode;
  onClick: () => void;
  title?: string;
}) {
  return (
    <button type="button" className={styles.linkButton} onClick={onClick} title={title}>
      {children}
    </button>
  );
}
