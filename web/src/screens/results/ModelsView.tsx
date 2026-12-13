import { Fragment, useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { api, errorMessage } from "../../api/client";
import type { LibraryPage, LibraryRow, QueryError, RunSummary } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { ParamChip, RangeSlider, SegmentedControl } from "../../components/Controls";
import {
  DeltaBadge,
  EmptyState,
  FacetGroup,
  StatusBadge,
  StatusMarker,
  type FacetOption,
} from "../../components/Display";
import { Icon } from "../../components/Icon";
import { QueryBox } from "../../components/QueryBox";
import { useResizable } from "../../components/Resize";
import { count, percent } from "../../lib/format";
import { formatSort, parseSort, quote } from "../../lib/nav";
import { clauseValues, setClause } from "../../lib/queryText";
import { useSettings } from "../../lib/settings";
import { strings } from "../../strings";
import { kindLabel, sectionLabel } from "./library";
import { LibraryDetailPanel } from "./LibraryDetailPanel";
import styles from "./DevicesView.module.css";
import lib from "./Library.module.css";
import type { ViewProps } from "./viewProps";

/** Width bounds of the filter rail (px). */
const railBounds = { min: 180, max: 520, initial: 240 };

const facetNames = ["status", "kind", "section", "type", "changed"];
const statusOrder = ["mismatch", "a-only", "b-only", "identical", "waived"];
const defaultStatuses = ["mismatch", "a-only", "b-only"];
const kindOrder = ["section", "param", "model", "family", "subckt", "encrypted", "ahdl"];

const sortKeys = ["status", "kind", "name", "section", "delta"] as const;
type SortKey = (typeof sortKeys)[number];
type Group = "item" | "section";

interface ModelsViewProps extends ViewProps {
  onRun: (r: RunSummary) => void;
  /** A fixed kind: the Subcircuits tab of a library run lists the cells only. */
  kind?: string;
}

/** Models tab of a library run (specs/ui/screens/models.md#models-tab). */
export function ModelsView({ run, view, onView, go, onRun, onError, kind }: ModelsViewProps) {
  const pageSize = useSettings().settings.page_size;
  const t = strings.library.models;
  const td = strings.devices;
  const q = view.q ?? "";
  const group: Group = view.group === "section" ? "section" : "item";
  const sort = parseSort<SortKey>(view.sort, sortKeys, { key: "status", desc: false });
  const selected = view.sel ? Number(view.sel) : null;
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<LibraryPage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<Record<number, LibraryRow[]>>({});
  const tableRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLElement>(null);
  const setSelected = (id: number | null) => onView({ ...view, sel: id === null ? "" : String(id) });
  const columns = run.library?.columns.length ?? 0;
  // The query sent: the Subcircuits tab adds its kind.
  const sent = kind ? (q.trim() ? `kind:${kind} (${q})` : `kind:${kind}`) : q;

  const key = `${q}|${view.sort ?? ""}|${group}`;
  const [seen, setSeen] = useState(key);
  if (seen !== key) {
    setSeen(key);
    setOffset(0);
    setOpen({});
  }

  useEffect(() => {
    const ctl = new AbortController();
    api
      .libraryRows(
        run.id,
        {
          q: sent,
          sort: formatSort(sort),
          offset,
          limit: pageSize,
          facets: facetNames,
          group: group === "section" ? "none" : "item",
        },
        ctl.signal,
      )
      .then(
        (p) => {
          if (p.error) {
            setError(p.error);
            return;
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
  }, [run.id, run.version, sent, view.sort, group, offset, pageSize, onError]);

  // Expanded groups are read again when the run changes (a waiver, a
  // reclassification).
  useEffect(() => {
    const ids = Object.keys(open).map(Number);
    if (ids.length === 0) return;
    let live = true;
    Promise.all(
      ids.map((g) =>
        api
          .libraryRows(run.id, { q: sent, offset: 0, limit: 1000, facets: [], parent: g })
          .then((p) => [g, p.rows] as const),
      ),
    ).then(
      (res) => live && setOpen(Object.fromEntries(res)),
      () => undefined,
    );
    return () => {
      live = false;
    };
    // Only when the run changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.version]);

  const toggleGroup = async (g: number) => {
    if (open[g]) {
      const next = { ...open };
      delete next[g];
      setOpen(next);
      return;
    }
    try {
      const p = await api.libraryRows(run.id, { q: sent, offset: 0, limit: 1000, facets: [], parent: g });
      setOpen((cur) => ({ ...cur, [g]: p.rows }));
    } catch (e) {
      onError(errorMessage(e));
    }
  };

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
    field: string,
    label: (v: string) => string,
    marker?: (v: string) => FacetOption["marker"],
    order?: string[],
    defaults?: string[],
  ) => {
    const values = page?.facets[name] ?? [];
    const chosen = clauseValues(q, [field]);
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
        if (!opts.some((o) => o.value === s) && (name === "status" || checked?.includes(s)))
          opts.push({
            value: s,
            label: label(s),
            count: 0,
            checked: !!checked?.includes(s),
            marker: marker?.(s),
          });
      opts = opts.sort((a, b) => order.indexOf(a.value) - order.indexOf(b.value));
    }
    const toggle = (v: string) => {
      const cur = checked ?? [];
      let next = cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v];
      if (defaults && next.length === defaults.length && next.every((x) => defaults.includes(x))) next = [];
      applyQuery(setClause(q, [field], field, next.length ? next : null));
    };
    return { opts, toggle };
  };

  const status = facet(
    "status",
    "status",
    (v) => strings.status.names[v as keyof typeof strings.status.names] ?? v,
    (v) => <StatusMarker status={v} />,
    statusOrder.filter(
      (s) => s !== "waived" || (page?.facets["status"] ?? []).some((f) => f.value === "waived"),
    ),
    defaultStatuses,
  );
  // Every kind but section is listed by default: sections have their own tab.
  const kinds = (page?.facets["kind"] ?? []).map((f) => f.value);
  const kindFacet = facet(
    "kind",
    "kind",
    kindLabel,
    undefined,
    kindOrder,
    kinds.filter((k) => k !== "section"),
  );
  const section = facet("section", "section", (v) => v);
  const type = facet("type", "type", (v) => strings.types[v as keyof typeof strings.types] ?? v);
  const changed = facet("changed", "changed", (v) => v);

  const rows = page?.rows ?? [];
  // The visible rows in order, children of open groups included.
  const visible = rows.flatMap((r) => [r, ...(r.group >= 0 ? (open[r.group] ?? []) : [])]);
  const rowId = (r: LibraryRow) => (r.index >= 0 ? r.index : r.detail);
  const selIndex = visible.findIndex((r) => rowId(r) === selected);

  const move = (delta: number, onlyDiff = false) => {
    if (visible.length === 0) return;
    let i = selIndex < 0 ? (delta > 0 ? -1 : visible.length) : selIndex;
    for (;;) {
      i += delta;
      if (i < 0 || i >= visible.length) return;
      const r = visible[i];
      if (r && (!onlyDiff || r.status !== "identical")) {
        setSelected(rowId(r));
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
          title={td.sortBy(label)}
          onClick={() =>
            onView({
              ...view,
              sort: formatSort(active ? { key, desc: !sort.desc } : { key, desc: key === "delta" }),
            })
          }
        >
          {label}
          {active && <span aria-hidden="true">{sort.desc ? " ↓" : " ↑"}</span>}
        </button>
      </th>
    );
  };

  const ignored = new Set(run.options.ignore_params);
  const params = run.library?.param_names ?? [];
  const total = page?.total ?? 0;
  const tol = run.options.tolerance;
  const rail = useResizable("filter-rail", railBounds, "--rail-width", "right", strings.common.resize);
  const label = kind ? strings.results.tabs.subckts : strings.library.tabs.models;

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
          complete={(text, cursor) => api.complete("models", text, cursor, run.id)}
        />
        <FacetGroup title={td.statusFacet} options={status.opts} onToggle={status.toggle} limit={10} />
        {!kind && kindFacet.opts.length > 0 && (
          <FacetGroup title={t.kindFacet} options={kindFacet.opts} onToggle={kindFacet.toggle} />
        )}
        {section.opts.length > 0 && (
          <FacetGroup title={t.sectionFacet} options={section.opts} onToggle={section.toggle} />
        )}
        {type.opts.length > 0 && (
          <FacetGroup title={t.typeFacet} options={type.opts} onToggle={type.toggle} />
        )}
        {changed.opts.length > 0 && (
          <FacetGroup title={t.changedFacet} options={changed.opts} onToggle={changed.toggle} />
        )}
        {params.length > 0 && (
          <section className={styles.railSection} aria-label={td.parameters}>
            <h3 className={styles.overline}>
              {td.parameters} <span className={styles.overlineHint}>· {td.parametersHint}</span>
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
          <h3 className={styles.overline}>{td.tolerance}</h3>
          <RangeSlider
            label={td.tolerance}
            min={0}
            max={10}
            step={0.1}
            value={Math.round(tol * 1000) / 10}
            format={(v) => `±${percent(v / 100)}`}
            onCommit={(v) => void reclassify({ tolerance: v / 100 })}
          />
          {busy && <span className={styles.hint}>{td.reclassifying}</span>}
        </section>
      </aside>

      <section className={styles.tableCard} aria-label={label}>
        <div className={lib.toolbar}>
          <span className={styles.overline}>{t.groupBy}</span>
          <SegmentedControl<Group>
            label={t.groupBy}
            value={group}
            segments={[
              { value: "item", label: t.groupItem },
              { value: "section", label: t.groupSection },
            ]}
            onChange={(g) => onView({ ...view, group: g === "item" ? "" : g })}
          />
        </div>
        <div className={styles.tableScroll} ref={tableRef} tabIndex={0} onKeyDown={onTableKey}>
          <table className={styles.table}>
            <thead>
              <tr>
                {sortHeader("status", t.cols.status)}
                {sortHeader("kind", t.cols.kind)}
                {sortHeader("name", t.cols.name)}
                {sortHeader("section", t.cols.section)}
                <th scope="col">{t.cols.type}</th>
                <th scope="col">{t.cols.summary}</th>
                {sortHeader("delta", t.cols.delta)}
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <Fragment key={r.id}>
                  <Row
                    row={r}
                    columns={columns}
                    selected={rowId(r) === selected}
                    expanded={r.group >= 0 ? !!open[r.group] : undefined}
                    onExpand={r.group >= 0 && r.rows > 1 ? () => void toggleGroup(r.group) : undefined}
                    onSelect={() => setSelected(rowId(r) === selected ? null : rowId(r))}
                  />
                  {r.group >= 0 &&
                    (open[r.group] ?? []).map((c) => (
                      <Row
                        key={c.id}
                        row={c}
                        columns={columns}
                        child
                        selected={c.index === selected}
                        onSelect={() => setSelected(c.index === selected ? null : c.index)}
                      />
                    ))}
                </Fragment>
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
                    {td.clearQuery}
                  </Button>
                )
              }
            >
              {page.default_status && q === ""
                ? t.noDifferences(count(Object.values(run.library?.kinds ?? {}).reduce((n, x) => n + x, 0)))
                : t.noMatch}
            </EmptyState>
          )}
        </div>
        <footer className={styles.tableFooter}>
          <span role="status">
            {total > 0
              ? t.showing(
                  count(offset + 1),
                  count(Math.min(offset + pageSize, total)),
                  count(total),
                  page?.sections ?? 0,
                )
              : ""}
          </span>
          <span className={styles.spacer} />
          <Button size={32} disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>
            {td.previous}
          </Button>
          <Button
            size={32}
            disabled={offset + pageSize >= total}
            onClick={() => setOffset(offset + pageSize)}
          >
            {td.next}
          </Button>
        </footer>
      </section>

      {selected !== null && (
        <LibraryDetailPanel
          ref={panelRef}
          run={run}
          row={selected}
          onClose={() => {
            setSelected(null);
            tableRef.current?.focus();
          }}
          onSelect={setSelected}
          onQuery={(next, row) => onView({ ...view, q: next, sel: row === undefined ? "" : String(row) })}
          onSource={(side, file, line) => go("source", { [`f${side}`]: file, [`l${side}`]: String(line) })}
        />
      )}
    </div>
  );
}

function Row({
  row,
  columns,
  selected,
  child,
  expanded,
  onExpand,
  onSelect,
}: {
  row: LibraryRow;
  columns: number;
  selected: boolean;
  child?: boolean;
  expanded?: boolean;
  onExpand?: () => void;
  onSelect: () => void;
}) {
  const t = strings.library.models;
  const grouped = row.group >= 0;
  const section = grouped
    ? row.sections.length > 0
      ? t.sectionsOf(row.sections.join(", "), row.sections.length, columns)
      : sectionLabel(row.section_a, row.section_b)
    : sectionLabel(row.section_a, row.section_b);
  const delta = row.status === "mismatch" ? row.delta_max : undefined;
  return (
    <tr
      data-row={row.id}
      aria-selected={selected}
      className={`${selected ? styles.selected : ""} ${child ? lib.child : ""}`}
      onClick={onSelect}
    >
      <td>
        <span className={lib.statusCell}>
          {onExpand ? (
            <button
              type="button"
              className={lib.chevron}
              aria-expanded={expanded}
              aria-label={expanded ? t.collapse(row.label) : t.expand(row.label)}
              onClick={(e) => {
                e.stopPropagation();
                onExpand();
              }}
            >
              <Icon name={expanded ? "chevronDown" : "chevronRight"} size={14} />
            </button>
          ) : (
            <span className={lib.chevronSpace} />
          )}
          <StatusBadge status={row.status} />
        </span>
      </td>
      <td>{kindLabel(row.kind)}</td>
      <td className={styles.mono} title={row.id}>
        {row.label}
      </td>
      <td className={styles.mono}>{section}</td>
      <td>
        <div>{row.type ? (strings.types[row.type as keyof typeof strings.types] ?? row.type) : ""}</div>
        {row.mtype && <div className={styles.model}>{row.mtype}</div>}
      </td>
      <td>{row.summary}</td>
      <td>
        <DeltaBadge delta={delta} />
      </td>
    </tr>
  );
}

/** The Models query of one section and name, for cross-links. */
export function itemQuery(section: string, name: string): string {
  return `section:${quote(section)} name:${quote(name)}`;
}
