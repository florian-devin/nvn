import { Fragment, useCallback, useEffect, useState } from "react";
import { api, errorMessage, type SideLetter } from "../../api/client";
import type { CapElements, CapPage, CapRow, Job, QueryError } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Dialog } from "../../components/Dialog";
import {
  DeltaBadge,
  EmptyState,
  JobProgress,
  LinkButton,
  OutlineBadge,
  StatCard,
} from "../../components/Display";
import { Icon } from "../../components/Icon";
import { QueryBox } from "../../components/QueryBox";
import { SavedFiltersMenu } from "../../components/SavedFiltersMenu";
import { count, eng, percent, signedPercent } from "../../lib/format";
import { formatSort, parseSort, quote } from "../../lib/nav";
import { useInWindow } from "../../lib/client";
import { useSettings } from "../../lib/settings";
import { SaveFileDialog } from "../load/dialogs";
import { strings } from "../../strings";
import devStyles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";
import styles from "./Views.module.css";

const units = { aF: 1e-18, fF: 1e-15, pF: 1e-12 } as const;
type Unit = keyof typeof units;
const sortKeys = ["delta", "ca", "cb", "pair"] as const;
type SortKey = (typeof sortKeys)[number];

/** A capacitance in the view unit: "18.40 fF". */
export function capText(v: number, unit: Unit): string {
  const x = v / units[unit];
  const a = Math.abs(x);
  const digits = a >= 100 ? 1 : a >= 1 ? 2 : 3;
  return `${x.toFixed(digits)} ${unit}`;
}

/**
 * A value of a row: a capacitance in the view unit, or a multiple of the
 * factor that could not be evaluated: "3 × number" (REQ-CMP-066).
 */
export function capValue(v: number, unit: Unit, factor: string): string {
  return factor === "" ? capText(v, unit) : `${eng(v)} × ${factor}`;
}

function pairOf(r: CapRow): [string, string] {
  return r.nets_a[0] !== "" ? r.nets_a : r.nets_b;
}

/** Capacitance tab (specs/ui/screens/capacitance.md). */
export function CapacitanceView({ run, view, onView, go, onError }: ViewProps) {
  const inWindow = useInWindow();
  const [savingCsv, setSavingCsv] = useState(false);
  const pageSize = useSettings().settings.page_size;
  const t = strings.capacitance;
  const q = view.q ?? "";
  const unit: Unit = view.unit === "aF" || view.unit === "pF" ? view.unit : "fF";
  const outsideOnly = view.outside !== "0";
  const ground = view.ground !== "0";
  const sort = parseSort<SortKey>(view.sort, sortKeys, { key: "delta", desc: true });
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<CapPage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set(view.sel ? [Number(view.sel)] : []));
  const [all, setAll] = useState<{ row: CapRow; side: SideLetter } | null>(null);

  // A new filter starts at the first page; new rows close the expansions
  // (pair IDs depend on the ground merge).
  const key = `${q}|${outsideOnly}|${ground}|${formatSort(sort)}`;
  const [seenKey, setSeenKey] = useState(key);
  const rowsKey = `${q}|${ground}`;
  const [seenRows, setSeenRows] = useState(rowsKey);
  if (seenKey !== key) {
    setSeenKey(key);
    setOffset(0);
  }
  if (seenRows !== rowsKey) {
    setSeenRows(rowsKey);
    setExpanded(new Set());
  }

  useEffect(() => {
    const ctl = new AbortController();
    api
      .caps(
        run.id,
        {
          q,
          sort: formatSort(sort),
          offset,
          limit: pageSize,
          facets: [],
          flags: { ground_merge: ground, outside_only: outsideOnly },
        },
        ctl.signal,
      )
      .then(
        (p) => {
          setError(p.error);
          setPage(p);
        },
        (e: unknown) => {
          if ((e as Error).name !== "AbortError") onError(errorMessage(e));
        },
      );
    return () => ctl.abort();
    // sort is derived from view.sort
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.id, run.version, q, view.sort, offset, pageSize, ground, outsideOnly, onError]);

  const set = useCallback((patch: Record<string, string>) => onView({ ...view, ...patch }), [view, onView]);

  const rows = page?.rows ?? [];
  const max = Math.max(1e-30, ...rows.filter((r) => r.factor === "").map((r) => Math.max(r.c_a, r.c_b)));
  // Multiples of a factor do not compare with farads: they have their own scale.
  const scale = (r: CapRow) => (r.factor === "" ? max : Math.max(1e-30, Math.abs(r.c_a), Math.abs(r.c_b)));
  const sum = page?.summary;
  const tol = sum ? percent(sum.tolerance) : "";

  const toggle = (id: number) => {
    const next = new Set(expanded);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setExpanded(next);
    set({ sel: next.has(id) ? String(id) : "" });
  };

  const sortHeader = (k: SortKey, label: string) => {
    const active = sort.key === k;
    return (
      <th aria-sort={active ? (sort.desc ? "descending" : "ascending") : "none"} scope="col">
        <button
          type="button"
          className={devStyles.sortButton}
          onClick={() =>
            set({ sort: formatSort(active ? { key: k, desc: !sort.desc } : { key: k, desc: k !== "pair" }) })
          }
        >
          {label}
          {active && <span aria-hidden="true">{sort.desc ? " ↓" : " ↑"}</span>}
        </button>
      </th>
    );
  };

  const openElement = (e: CapElements["elements"][number], side: SideLetter) => {
    if (e.device_id >= 0) {
      go("devices", { q: `${side}.path=${quote(e.name)}`, sel: String(e.device_id) });
    } else if (e.file) {
      go("source", { [`f${side}`]: e.file, [`l${side}`]: String(e.line) });
    }
  };

  return (
    <div className={`${styles.view} ${styles.dense}`}>
      <div className={styles.head}>
        <h2 className={styles.title} title={t.lead}>
          {t.title}
        </h2>
        <div className={styles.toolbar}>
          <div className={styles.toolbarQuery}>
            <QueryBox
              value={q}
              label={t.queryLabel}
              placeholder={t.query}
              error={error}
              onChange={(next) => set({ q: next, sel: "" })}
              complete={(text, cursor) => api.complete("capacitance", text, cursor, run.id)}
            />
            <SavedFiltersMenu tab="capacitance" query={q} onApply={(next) => set({ q: next, sel: "" })} />
          </div>
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={outsideOnly}
              onChange={() => set({ outside: outsideOnly ? "0" : "" })}
            />
            {t.outsideOnly}
          </label>
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={ground}
              onChange={() => set({ ground: ground ? "0" : "", sel: "" })}
            />
            {t.groundMerge}
          </label>
          <label className={styles.check}>
            {t.unit}
            <select
              className={styles.select}
              value={unit}
              onChange={(e) => set({ unit: e.target.value === "fF" ? "" : e.target.value })}
            >
              {Object.keys(units).map((u) => (
                <option key={u} value={u}>
                  {u}
                </option>
              ))}
            </select>
          </label>
        </div>
      </div>

      {sum && (
        <div className={styles.cards}>
          <StatCard compact label={t.cards.pairs} value={count(sum.pairs)} />
          <StatCard compact label={t.cards.merged} value={`${count(sum.caps_a)} / ${count(sum.caps_b)}`} />
          <StatCard
            compact
            label={t.cards.outside(tol)}
            value={count(sum.outside)}
            onClick={() => set({ outside: "" })}
            active={outsideOnly}
          />
          <StatCard
            compact
            label={t.cards.total}
            value={`${capText(sum.total_a, unit)} → ${capText(sum.total_b, unit)}`}
          />
        </div>
      )}

      <section className={devStyles.tableCard} aria-label={t.title}>
        <div className={devStyles.tableScroll}>
          <table className={`${devStyles.table} ${styles.denseTable}`}>
            <thead>
              <tr>
                <th scope="col">
                  <span className="visually-hidden">{t.expand}</span>
                </th>
                {sortHeader("pair", t.cols.pair)}
                {sortHeader("ca", t.cols.a)}
                {sortHeader("cb", t.cols.b)}
                {sortHeader("delta", t.cols.delta)}
                <th scope="col">{t.cols.bars}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => {
                const open = expanded.has(r.id);
                const [n0, n1] = pairOf(r);
                return (
                  <Fragment key={r.id}>
                    <tr onClick={() => toggle(r.id)} className={open ? devStyles.selected : undefined}>
                      <td>
                        <button
                          type="button"
                          className={styles.chevron}
                          aria-expanded={open}
                          aria-label={t.expand}
                          onClick={(e) => {
                            e.stopPropagation();
                            toggle(r.id);
                          }}
                        >
                          <Icon name="chevronRight" size={14} />
                        </button>
                      </td>
                      <td className={styles.mono}>
                        {n0}
                        <span className={styles.arrow}>↔</span>
                        {n1}
                        {r.unmatched && (
                          <span className={styles.badges}>
                            <OutlineBadge title={t.unmatchedHint}>
                              <span className={styles.unmatched}>{t.unmatched}</span>
                            </OutlineBadge>
                          </span>
                        )}
                      </td>
                      <td>
                        <span className={styles.mono}>{capValue(r.c_a, unit, r.factor)}</span>{" "}
                        <span className={styles.sub}>· {t.caps(count(r.count_a))}</span>
                      </td>
                      <td>
                        <span className={styles.mono}>{capValue(r.c_b, unit, r.factor)}</span>{" "}
                        <span className={styles.sub}>· {t.caps(count(r.count_b))}</span>
                      </td>
                      <td>
                        {r.new ? (
                          <DeltaBadge text={`+${capValue(r.c_b, unit, r.factor)} (${t.newPair})`} />
                        ) : r.removed ? (
                          <DeltaBadge text={`${signedPercent(-1)} (${t.removed})`} />
                        ) : (
                          <DeltaBadge delta={r.delta} />
                        )}
                      </td>
                      <td>
                        <div className={styles.dualBar} aria-hidden="true">
                          <span
                            className={styles.barA}
                            style={{ width: `${(Math.abs(r.c_a) / scale(r)) * 100}%` }}
                          />
                          <span
                            className={styles.barB}
                            style={{ width: `${(Math.abs(r.c_b) / scale(r)) * 100}%` }}
                          />
                        </div>
                      </td>
                    </tr>
                    {open && (
                      <tr className={styles.expanded}>
                        <td colSpan={6}>
                          <Expansion
                            runId={run.id}
                            version={run.version}
                            row={r}
                            ground={ground}
                            unit={unit}
                            onOpen={openElement}
                            onShowAll={(side) => setAll({ row: r, side })}
                            onError={onError}
                          />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
          {page && rows.length === 0 && (
            <EmptyState
              action={
                q !== "" ? (
                  <Button size={32} onClick={() => set({ q: "" })}>
                    {strings.devices.clearQuery}
                  </Button>
                ) : outsideOnly ? (
                  <Button size={32} onClick={() => set({ outside: "0" })}>
                    {t.showAll}
                  </Button>
                ) : undefined
              }
            >
              {q !== "" ? t.noMatch : t.noneOutside}
            </EmptyState>
          )}
        </div>
        <footer className={devStyles.tableFooter}>
          <span role="status">
            {page && page.total > 0
              ? t.showing(
                  `${count(offset + 1)}–${count(Math.min(offset + pageSize, page.total))}`,
                  count(page.total),
                  outsideOnly,
                  t.sortNames[sort.key],
                )
              : ""}
          </span>
          <span className={devStyles.spacer} />
          <Button size={32} disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>
            {strings.devices.previous}
          </Button>
          <Button
            size={32}
            disabled={!page || offset + pageSize >= page.total}
            onClick={() => setOffset(offset + pageSize)}
          >
            {strings.devices.next}
          </Button>
          {inWindow ? (
            <Button size={32} title={t.exportCsvHint} onClick={() => setSavingCsv(true)}>
              {t.exportCsv}
            </Button>
          ) : (
            <a
              className={styles.exportLink}
              href={api.exportUrl(run.id, "csv", "capacitance")}
              download
              title={t.exportCsvHint}
            >
              {t.exportCsv}
            </a>
          )}
          {savingCsv && (
            <SaveFileDialog
              what={t.saveCsv}
              save={(path, overwrite) =>
                api.exportTo(run.id, { format: "csv", view: "capacitance" }, path, overwrite)
              }
              onClose={() => setSavingCsv(false)}
            />
          )}
        </footer>
      </section>

      {all && (
        <AllElements
          runId={run.id}
          row={all.row}
          side={all.side}
          ground={ground}
          unit={unit}
          onOpen={openElement}
          onClose={() => setAll(null)}
          onError={onError}
        />
      )}
    </div>
  );
}

const shownPerSide = 4;

function Expansion({
  runId,
  version,
  row,
  ground,
  unit,
  onOpen,
  onShowAll,
  onError,
}: {
  runId: string;
  version: number;
  row: CapRow;
  ground: boolean;
  unit: Unit;
  onOpen: (e: CapElements["elements"][number], side: SideLetter) => void;
  onShowAll: (side: SideLetter) => void;
  onError: (m: string) => void;
}) {
  const t = strings.capacitance;
  const [els, setEls] = useState<Partial<Record<SideLetter, CapElements>>>({});
  useEffect(() => {
    let live = true;
    for (const side of ["a", "b"] as const) {
      api.capElements(runId, row.id, side, ground).then(
        (x) => live && setEls((cur) => ({ ...cur, [side]: x })),
        (e: unknown) => live && onError(errorMessage(e)),
      );
    }
    return () => {
      live = false;
    };
  }, [runId, version, row.id, ground, onError]);

  return (
    <div className={styles.expansion}>
      {(["a", "b"] as const).map((side) => {
        const x = els[side];
        const label = side.toUpperCase();
        const shown = x ? x.elements.slice(0, shownPerSide) : [];
        const more = x ? x.count - shown.length : 0;
        return (
          <div key={side} className={styles.expansionSide}>
            <span className={`${devStyles.overline} ${side === "a" ? devStyles.pathA : devStyles.pathB}`}>
              {x
                ? t.sideHead(
                    label,
                    count(x.count),
                    capValue(x.sum, unit, row.factor),
                    shown.length,
                    more <= 0,
                  )
                : strings.common.loading}
            </span>
            {x && x.count === 0 && <span className={styles.sub}>{t.noneOnSide}</span>}
            <ul className={styles.elements}>
              {shown.map((e, i) => (
                <ElementItem key={i} e={e} side={side} unit={unit} factor={row.factor} onOpen={onOpen} />
              ))}
            </ul>
            {more > 0 && <LinkButton onClick={() => onShowAll(side)}>{t.more(count(more))}</LinkButton>}
          </div>
        );
      })}
      <p className={styles.note}>
        {t.orientation} {row.ground && ground ? t.groundNote : ""}
      </p>
    </div>
  );
}

function ElementItem({
  e,
  side,
  unit,
  factor,
  onOpen,
}: {
  e: CapElements["elements"][number];
  side: SideLetter;
  unit: Unit;
  factor: string;
  onOpen: (e: CapElements["elements"][number], side: SideLetter) => void;
}) {
  const t = strings.capacitance;
  const linked = e.device_id >= 0 || e.file !== "";
  return (
    <li>
      <span className={styles.elementName}>
        {linked ? (
          <LinkButton onClick={() => onOpen(e, side)} title={e.device_id >= 0 ? t.openDevice : t.openSource}>
            {e.name}
          </LinkButton>
        ) : (
          e.name
        )}
      </span>
      <span className={styles.value}>{capValue(e.value, unit, factor)}</span>
      <span className={devStyles.faint} title={e.file}>
        {e.location}
      </span>
    </li>
  );
}

/**
 * Every capacitor of one side of a pair, paged and sortable. When the pair
 * has more capacitors than are kept in memory, a re-scan job reads the side
 * again first, with progress and Cancel (REQ-CMP-061).
 */
function AllElements({
  runId,
  row,
  side,
  ground,
  unit,
  onOpen,
  onClose,
  onError,
}: {
  runId: string;
  row: CapRow;
  side: SideLetter;
  ground: boolean;
  unit: Unit;
  onOpen: (e: CapElements["elements"][number], side: SideLetter) => void;
  onClose: () => void;
  onError: (m: string) => void;
}) {
  const t = strings.capacitance;
  const pageSize = 200;
  const [x, setX] = useState<CapElements | null>(null);
  const [byName, setByName] = useState(false);
  const [offset, setOffset] = useState(0);
  const [job, setJob] = useState<Job | null>(null);
  const [scan, setScan] = useState<"idle" | "running" | "cancelled">("idle");
  const [n0, n1] = pairOf(row);
  const pairText = `${n0} ↔ ${n1}`;
  const letter = side.toUpperCase();

  const fetchPage = useCallback(
    () =>
      api
        .capElements(runId, row.id, side, ground, {
          offset,
          limit: pageSize,
          sort: byName ? "name" : "value",
        })
        .then(setX, (e: unknown) => onError(errorMessage(e))),
    [runId, row.id, side, ground, offset, byName, onError],
  );
  useEffect(() => {
    void fetchPage();
  }, [fetchPage]);

  const startScan = useCallback(async () => {
    try {
      const started = await api.rescan(runId, row.id, side, ground);
      setScan("running");
      for (;;) {
        const j = await api.job(started.job);
        setJob(j);
        if (j.state !== "running") {
          setScan(j.state === "cancelled" ? "cancelled" : "idle");
          break;
        }
        await new Promise((r) => setTimeout(r, 250));
      }
      setOffset(0);
      void fetchPage();
    } catch (e) {
      setScan("idle");
      onError(errorMessage(e));
    }
  }, [runId, row.id, side, ground, fetchPage, onError]);

  // An incomplete list starts the scan once, when the dialog opens.
  const [autoStarted, setAutoStarted] = useState(false);
  if (x && !autoStarted && !x.complete && !x.rescanned && !x.rescan_error) {
    setAutoStarted(true);
    void startScan();
  }

  const total = x?.total ?? 0;
  return (
    <Dialog
      title={t.showAllTitle(`${pairText} (${letter})`)}
      closeLabel={strings.common.close}
      onClose={onClose}
      wide
    >
      {scan === "running" && job && (
        <>
          <p className={styles.sub}>{t.scanning(letter, count(x?.count ?? 0), pairText)}</p>
          <JobProgress job={job} compact onCancel={() => void api.cancel(job.id)} />
        </>
      )}
      {scan === "cancelled" && <p className={styles.sub}>{t.scanCancelled}</p>}
      {x?.rescan_error && <p className={styles.sub}>{t.scanFailed(x.rescan_error)}</p>}
      {x && !x.complete && scan !== "running" && (
        <p className={styles.sub}>
          {x.rescanned ? t.scanIncomplete(count(total), count(x.count)) : t.keptOnly(total, count(x.count))}{" "}
          {!x.rescanned && <LinkButton onClick={() => void startScan()}>{t.scanAll}</LinkButton>}
        </p>
      )}
      <table className={devStyles.grid}>
        <thead>
          <tr>
            <th scope="col" aria-sort={byName ? "ascending" : "none"}>
              <button
                type="button"
                className={devStyles.sortButton}
                onClick={() => {
                  setByName(true);
                  setOffset(0);
                }}
              >
                {t.cols.pair}
              </button>
            </th>
            <th scope="col" aria-sort={byName ? "none" : "descending"}>
              <button
                type="button"
                className={devStyles.sortButton}
                onClick={() => {
                  setByName(false);
                  setOffset(0);
                }}
              >
                C
              </button>
            </th>
            <th scope="col">{strings.detail.source}</th>
          </tr>
        </thead>
        <tbody>
          {(x?.elements ?? []).map((e, i) => (
            <tr key={offset + i}>
              <td>
                {e.device_id >= 0 || e.file ? (
                  <LinkButton
                    onClick={() => {
                      onClose();
                      onOpen(e, side);
                    }}
                  >
                    {e.name}
                  </LinkButton>
                ) : (
                  e.name
                )}
              </td>
              <td>{capValue(e.value, unit, row.factor)}</td>
              <td title={e.file}>{e.location}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {total > pageSize && (
        <div className={styles.toolbar}>
          <span className={styles.sub}>
            {t.pageOf(count(offset + 1), count(Math.min(offset + pageSize, total)), count(total))}
          </span>
          <Button size={32} disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>
            {strings.devices.previous}
          </Button>
          <Button
            size={32}
            disabled={offset + pageSize >= total}
            onClick={() => setOffset(offset + pageSize)}
          >
            {strings.devices.next}
          </Button>
        </div>
      )}
    </Dialog>
  );
}
