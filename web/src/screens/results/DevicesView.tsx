import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { api, errorMessage } from "../../api/client";
import type { DevicePage, DevicePair, DeviceRow, QueryError, RunSummary } from "../../api/types.gen";
import { hasPair } from "../../lib/deviceMap";
import { Button } from "../../components/Button";
import { ParamChip, RangeSlider } from "../../components/Controls";
import {
  DeltaBadge,
  EmptyState,
  FacetGroup,
  OutlineBadge,
  StatusBadge,
  StatusMarker,
  type FacetOption,
} from "../../components/Display";
import { QueryBox } from "../../components/QueryBox";
import { SavedFiltersMenu } from "../../components/SavedFiltersMenu";
import { count, percent } from "../../lib/format";
import { formatSort, parseSort, quote } from "../../lib/nav";
import { clauseValues, setClause } from "../../lib/queryText";
import { useSettings } from "../../lib/settings";
import { useResizable } from "../../components/Resize";
import { strings } from "../../strings";
import { DetailPanel } from "./DetailPanel";
import styles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";

/** Width bounds of the filter rail (px). */
const railBounds = { min: 180, max: 520, initial: 240 };

const facetNames = ["status", "type", "model", "hierarchy", "method"];
const statusOrder = ["mismatch", "conn", "a-only", "b-only", "identical", "waived"];
const defaultStatuses = ["mismatch", "conn", "a-only", "b-only"];

const sortKeys = ["status", "type", "instance", "delta"] as const;
type SortKey = (typeof sortKeys)[number];

interface DevicesViewProps extends ViewProps {
  onRun: (r: RunSummary) => void;
  /** Adds or removes a manual pair and compares again; absent while a comparison runs. */
  onPair?: (pair: DevicePair | null, drop: DevicePair[]) => void;
  /** The pair to select once the run that made it is shown. */
  pairFocus?: DevicePair | null;
  onPairFocused?: () => void;
}

/** Devices tab (specs/ui/screens/devices.md). */
export function DevicesView({
  run,
  view,
  onView,
  go,
  onRun,
  onError,
  onPair,
  pairFocus,
  onPairFocused,
}: DevicesViewProps) {
  const pageSize = useSettings().settings.page_size;
  const t = strings.devices;
  const q = view.q ?? "";
  const sort = parseSort<SortKey>(view.sort, sortKeys, { key: "status", desc: false });
  const selected = view.sel ? Number(view.sel) : null;
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<DevicePage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);
  const [busy, setBusy] = useState(false);
  const tableRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLElement>(null);
  const setSort = (s: { key: SortKey; desc: boolean }) => onView({ ...view, sort: formatSort(s) });
  const setSelected = (id: number | null) => onView({ ...view, sel: id === null ? "" : String(id) });

  // Once the run that made a manual pair is shown, select its row.
  useEffect(() => {
    if (!pairFocus || !hasPair(run.options.device_map, pairFocus)) return;
    const { a, b } = pairFocus;
    onPairFocused?.();
    api
      .devices(run.id, {
        q: `a.path=${quote(a)}`,
        sort: "instance",
        desc: false,
        offset: 0,
        limit: 1000,
        facets: [],
      })
      .then(
        (p) => {
          const r = p.rows.find((x) => x.a?.path === a && x.b?.path === b);
          if (!r) return;
          const hidden = r.status === "identical" || r.status === "waived";
          onView({
            ...view,
            q: hidden ? "status:identical,mismatch,conn,a-only,b-only" : (view.q ?? ""),
            sel: String(r.id),
          });
        },
        () => {},
      );
    // Only when the run or the pair changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.id, pairFocus]);

  // A new query or sort starts at the first page.
  const key = `${q}|${view.sort ?? ""}`;
  const [seen, setSeen] = useState(key);
  if (seen !== key) {
    setSeen(key);
    setOffset(0);
  }

  useEffect(() => {
    const ctl = new AbortController();
    api
      .devices(
        run.id,
        { q, sort: sort.key, desc: sort.desc, offset, limit: pageSize, facets: facetNames },
        ctl.signal,
      )
      .then(
        (p) => {
          if (p.error) {
            setError(p.error);
            return; // the last valid query stays applied
          }
          setError(null);
          setPage(p);
        },
        (e: unknown) => {
          if ((e as Error).name !== "AbortError") onError(errorMessage(e));
        },
      );
    return () => ctl.abort();
    // sort is derived from view.sort
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.id, run.version, q, view.sort, offset, pageSize, onError]);

  const applyQuery = useCallback((next: string) => onView({ ...view, q: next }), [view, onView]);

  const reclassify = async (p: Parameters<typeof api.reclassify>[1]) => {
    setBusy(true);
    try {
      onRun(await api.reclassify(run.id, p));
    } catch (e) {
      onError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  // Facets: the query text is the single source of truth (REQ-FLT-002).
  const facet = (
    name: string,
    fields: string[],
    field: string,
    label: (v: string) => string,
    marker?: (v: string) => FacetOption["marker"],
    order?: string[],
    defaults?: string[],
  ) => {
    const values = page?.facets[name] ?? [];
    const chosen = clauseValues(q, fields);
    const checked = chosen ?? defaults ?? null;
    let opts: FacetOption[] = values.map((v) => ({
      value: v.value,
      label: label(v.value),
      count: v.count,
      checked: checked ? checked.includes(v.value) : false,
      marker: marker?.(v.value),
    }));
    if (order) {
      for (const s of order)
        if (!opts.some((o) => o.value === s))
          opts.push({
            value: s,
            label: label(s),
            count: 0,
            checked: !!checked?.includes(s),
            marker: marker?.(s),
          });
      opts = opts
        .sort((a, b) => order.indexOf(a.value) - order.indexOf(b.value))
        .filter((o) => o.count > 0 || o.checked || name === "status");
    }
    const toggle = (v: string) => {
      const cur = checked ?? [];
      let next = cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v];
      if (defaults && next.length === defaults.length && next.every((x) => defaults.includes(x))) next = [];
      applyQuery(setClause(q, fields, field, next.length ? next : null));
    };
    return { opts, toggle };
  };

  const status = facet(
    "status",
    ["status"],
    "status",
    (v) => strings.status.names[v as keyof typeof strings.status.names] ?? v,
    (v) => <StatusMarker status={v} />,
    statusOrder.filter(
      (s) => s !== "waived" || (page?.facets["status"] ?? []).some((f) => f.value === "waived"),
    ),
    defaultStatuses,
  );
  const type = facet(
    "type",
    ["type", "kind"],
    "type",
    (v) => strings.types[v as keyof typeof strings.types] ?? v,
  );
  const model = facet("model", ["model"], "model", (v) => v);
  const hier = facet("hierarchy", ["path"], "path", (v) => v);
  const method = facet(
    "method",
    ["method"],
    "method",
    (v) => strings.methods[v as keyof typeof strings.methods] ?? v,
  );

  const rows = page?.rows ?? [];
  const selIndex = rows.findIndex((r) => r.id === selected);

  const move = (delta: number, onlyDiff = false) => {
    if (rows.length === 0) return;
    let i = selIndex < 0 ? (delta > 0 ? -1 : rows.length) : selIndex;
    for (;;) {
      i += delta;
      if (i < 0 || i >= rows.length) return;
      const r = rows[i];
      if (r && (!onlyDiff || r.status !== "identical")) {
        setSelected(r.id);
        tableRef.current
          ?.querySelector<HTMLElement>(`[data-row="${r.id}"]`)
          ?.scrollIntoView({ block: "nearest" });
        return;
      }
    }
  };

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT")) return;
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "n") move(1, true);
      else if (e.key === "p") move(-1, true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const onTableKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      move(1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      move(-1);
    } else if (e.key === "Enter" && selected !== null) {
      e.preventDefault();
      panelRef.current?.focus();
    } else if (e.key === "Escape" && selected !== null) {
      setSelected(null);
    }
  };

  const sortHeader = (key: SortKey, label: string) => {
    const active = sort.key === key;
    return (
      <th aria-sort={active ? (sort.desc ? "descending" : "ascending") : "none"} scope="col">
        <button
          type="button"
          className={styles.sortButton}
          title={t.sortBy(label)}
          onClick={() => {
            setSort(active ? { key, desc: !sort.desc } : { key, desc: key === "delta" });
          }}
        >
          {label}
          {active && <span aria-hidden="true">{sort.desc ? " ↓" : " ↑"}</span>}
        </button>
      </th>
    );
  };

  const ignored = new Set(run.options.ignore_params);
  const what = page?.default_status ? t.what.differences : t.what.devices;
  const total = page?.total ?? 0;
  const tol = run.options.tolerance;
  const params = useMemo(() => run.params.filter((p) => p !== "model"), [run.params]);
  const rail = useResizable("filter-rail", railBounds, "--rail-width", "right", strings.common.resize);

  return (
    <div className={styles.body}>
      <aside className={`${styles.rail} ${styles.sized}`} {...rail.props}>
        {rail.handle}
        <QueryBox
          value={q}
          label={t.queryLabel}
          placeholder={t.query}
          error={error}
          onChange={applyQuery}
          complete={(text, cursor) => api.complete("devices", text, cursor, run.id)}
        />
        <SavedFiltersMenu tab="devices" query={q} onApply={applyQuery} />
        <FacetGroup title={t.statusFacet} options={status.opts} onToggle={status.toggle} limit={10} />
        {type.opts.length > 0 && (
          <FacetGroup title={t.typeFacet} options={type.opts} onToggle={type.toggle} />
        )}
        {model.opts.length > 0 && (
          <FacetGroup title={t.modelFacet} options={model.opts} onToggle={model.toggle} />
        )}
        {hier.opts.length > 0 && (
          <FacetGroup
            title={
              run.options.hierarchy === "per_subckt" || run.options.all_cells ? t.cellFacet : t.hierarchyFacet
            }
            options={hier.opts}
            onToggle={hier.toggle}
          />
        )}
        {method.opts.length > 0 && (
          <FacetGroup title={t.methodFacet} options={method.opts} onToggle={method.toggle} limit={4} />
        )}
        {params.length > 0 && (
          <section className={styles.railSection} aria-label={t.parameters}>
            <h3 className={styles.overline}>
              {t.parameters} <span className={styles.overlineHint}>· {t.parametersHint}</span>
            </h3>
            <div className={styles.chips}>
              {params.map((p) => (
                <ParamChip
                  key={p}
                  name={p}
                  ignored={ignored.has(p)}
                  onToggle={() =>
                    void reclassify({
                      ignore_params: ignored.has(p)
                        ? run.options.ignore_params.filter((x) => x !== p)
                        : [...run.options.ignore_params, p],
                    })
                  }
                />
              ))}
            </div>
          </section>
        )}
        <section className={styles.railSection}>
          <h3 className={styles.overline}>{t.tolerance}</h3>
          <RangeSlider
            label={t.tolerance}
            min={0}
            max={10}
            step={0.1}
            value={Math.round(tol * 1000) / 10}
            format={(v) => `±${percent(v / 100)}`}
            onCommit={(v) => void reclassify({ tolerance: v / 100 })}
          />
          {busy && <span className={styles.hint}>{t.reclassifying}</span>}
        </section>
      </aside>

      <section className={styles.tableCard} aria-label={strings.results.tabs.devices}>
        <div className={styles.tableScroll} ref={tableRef} tabIndex={0} onKeyDown={onTableKey}>
          <table className={styles.table} aria-rowcount={total + 1}>
            <thead>
              <tr aria-rowindex={1}>
                {sortHeader("status", t.cols.status)}
                {sortHeader("type", t.cols.type)}
                {sortHeader("instance", t.cols.instance)}
                <th scope="col">{t.cols.connections}</th>
                {sortHeader("delta", t.cols.difference)}
              </tr>
            </thead>
            <tbody>
              {rows.map((r, i) => (
                <Row
                  key={r.id}
                  row={r}
                  index={offset + i + 2}
                  selected={r.id === selected}
                  onSelect={() => setSelected(r.id === selected ? null : r.id)}
                />
              ))}
            </tbody>
          </table>
          {page && rows.length === 0 && (
            <EmptyState
              action={
                page.default_status && q === "" ? (
                  <Button size={32} onClick={() => applyQuery("status:identical")}>
                    {t.showIdentical}
                  </Button>
                ) : (
                  <Button size={32} onClick={() => applyQuery("")}>
                    {t.clearQuery}
                  </Button>
                )
              }
            >
              {page.default_status && q === "" ? t.noDifferences(count(run.total), percent(tol)) : t.noMatch}
            </EmptyState>
          )}
        </div>
        <footer className={styles.tableFooter}>
          <span role="status">
            {total > 0
              ? t.showing(count(offset + 1), count(Math.min(offset + pageSize, total)), count(total), what)
              : ""}
          </span>
          <span className={styles.spacer} />
          {run.interchangeable.devices > 0 && (
            <Button
              size={32}
              title={t.groupsHint}
              onClick={() => applyQuery("group>0 status:identical,mismatch,conn,a-only,b-only,waived")}
            >
              {t.groups(count(run.interchangeable.devices))}
            </Button>
          )}
          <Button size={32} disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>
            {t.previous}
          </Button>
          <Button
            size={32}
            disabled={offset + pageSize >= total}
            onClick={() => setOffset(offset + pageSize)}
          >
            {t.next}
          </Button>
        </footer>
      </section>

      {selected !== null && (
        <DetailPanel
          ref={panelRef}
          run={run}
          id={selected}
          onClose={() => {
            setSelected(null);
            tableRef.current?.focus();
          }}
          onSelect={(id) => {
            if (!rows.some((r) => r.id === id))
              onView({ ...view, sel: String(id), q: `status:identical,mismatch,conn,a-only,b-only` });
            else setSelected(id);
          }}
          onSource={(side, file, line) =>
            go("source", { sel: String(selected), [`f${side}`]: file, [`l${side}`]: String(line) })
          }
          onNet={(side, net) => go("nets", { q: `${side}.net=${quote(net)}` })}
          onReclassify={(p) => void reclassify(p)}
          onPair={
            onPair &&
            ((pair, drop) => {
              // Row IDs belong to this run: the selection goes with it.
              onView({ ...view, sel: "" });
              onPair(pair, drop);
            })
          }
        />
      )}
    </div>
  );
}

function Row({
  row,
  index,
  selected,
  onSelect,
}: {
  row: DeviceRow;
  index: number;
  selected: boolean;
  onSelect: () => void;
}) {
  const model = row.a?.model || row.b?.model || "";
  const merged = (e: DeviceRow["a"]) => (e && e.merged > 1 ? ` (m=${e.merged})` : "");
  const bad = new Set(row.bad_roles);
  const delta = row.status === "mismatch" || row.status === "conn" ? row.delta : undefined;
  return (
    <tr
      data-row={row.id}
      aria-rowindex={index}
      aria-selected={selected}
      className={selected ? styles.selected : undefined}
      onClick={onSelect}
    >
      <td>
        <StatusBadge status={row.status} />
      </td>
      <td>
        <div>{strings.types[row.type as keyof typeof strings.types] ?? row.type}</div>
        {model && <div className={styles.model}>{model}</div>}
      </td>
      <td className={styles.instance}>
        <div className={styles.pathA}>{row.a ? row.a.path + merged(row.a) : "—"}</div>
        <div className={styles.pathB}>{row.b ? row.b.path + merged(row.b) : "—"}</div>
      </td>
      <td className={styles.nets}>
        {(row.a ?? row.b)?.nets.map((n, i) => {
          const role = (row.a ?? row.b)?.roles[i] ?? "";
          return (
            <span key={i} className={bad.has(role) ? styles.badNet : undefined} title={role}>
              {n || "?"}
              {i < ((row.a ?? row.b)?.nets.length ?? 0) - 1 ? " " : ""}
            </span>
          );
        })}
      </td>
      <td>
        <div className={styles.diff}>
          <span>{row.summary}</span>
          {row.model_changed && (
            <OutlineBadge title={strings.devices.modelCardHint}>{strings.devices.modelCard}</OutlineBadge>
          )}
          {row.group > 0 && (
            <OutlineBadge title={strings.devices.groupHint(row.group)}>{strings.devices.group}</OutlineBadge>
          )}
          <DeltaBadge delta={delta} />
        </div>
      </td>
    </tr>
  );
}
