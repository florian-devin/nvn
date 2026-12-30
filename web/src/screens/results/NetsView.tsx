import { forwardRef, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { api, errorMessage } from "../../api/client";
import type { NetDetail, NetPage, NetResSummary, NetRow, QueryError } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { SegmentedControl } from "../../components/Controls";
import {
  DeltaBadge,
  EmptyState,
  LinkButton,
  OutlineBadge,
  StatCard,
  StatusBadge,
} from "../../components/Display";
import { Icon } from "../../components/Icon";
import { QueryBox } from "../../components/QueryBox";
import { SavedFiltersMenu } from "../../components/SavedFiltersMenu";
import { count, eng, percent } from "../../lib/format";
import { formatSort, parseSort, quote } from "../../lib/nav";
import { clauseValues, setClause } from "../../lib/queryText";
import { useSettings } from "../../lib/settings";
import { useResizable } from "../../components/Resize";
import { strings } from "../../strings";
import { panelBounds } from "./DetailPanel";
import { capText, capValue } from "./CapacitanceView";
import devStyles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";
import styles from "./Views.module.css";

const sortKeys = ["a", "b", "method", "pins", "ctotal", "delta", "rtotal", "rdelta"] as const;
type SortKey = (typeof sortKeys)[number];

/** Method segments and the method values each one selects. */
const segments = {
  all: null,
  name: ["anchor-name", "anchor-port", "anchor-user"],
  auto: ["topology", "tie-break", "partial", "vote"],
  unmatched: ["unmatched"],
} as const;
type Segment = keyof typeof segments;

function segmentOf(q: string): Segment {
  const v = clauseValues(q, ["method"]);
  if (!v) return "all";
  for (const [k, vals] of Object.entries(segments)) {
    if (vals && vals.length === v.length && vals.every((x) => v.includes(x))) return k as Segment;
  }
  return "all";
}

/** Net mapping tab (specs/ui/screens/net-mapping.md). */
export function NetsView({ run, view, onView, go, onError }: ViewProps) {
  const pageSize = useSettings().settings.page_size;
  const t = strings.nets;
  const q = view.q ?? "";
  const portsOnly = view.ports === "1";
  const sort = parseSort<SortKey>(view.sort, sortKeys, { key: "a", desc: false });
  const selected = view.sel ? Number(view.sel) : null;
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<NetPage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);
  const tableRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLElement>(null);

  const key = `${q}|${portsOnly}|${view.sort ?? ""}`;
  const [seen, setSeen] = useState(key);
  if (seen !== key) {
    setSeen(key);
    setOffset(0);
  }

  useEffect(() => {
    const ctl = new AbortController();
    api
      .nets(
        run.id,
        {
          q,
          sort: formatSort(sort),
          offset,
          limit: pageSize,
          facets: ["method", "kind"],
          flags: { ports_only: portsOnly },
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
  }, [run.id, run.version, q, view.sort, offset, pageSize, portsOnly, onError]);

  const set = (patch: Record<string, string>) => onView({ ...view, ...patch });
  const select = (id: number | null) => set({ sel: id === null ? "" : String(id) });

  const methodCounts = new Map((page?.facets["method"] ?? []).map((f) => [f.value, f.count]));
  const segCount = (s: Segment) => {
    const vals = segments[s];
    if (!vals) return [...methodCounts.values()].reduce((a, b) => a + b, 0);
    return vals.reduce((a, v) => a + (methodCounts.get(v) ?? 0), 0);
  };
  const seg = segmentOf(q);

  const rows = page?.rows ?? [];
  const selIndex = rows.findIndex((r) => r.id === selected);
  const move = (d: number) => {
    const r =
      rows[
        Math.min(rows.length - 1, Math.max(0, (selIndex < 0 ? (d > 0 ? -1 : rows.length) : selIndex) + d))
      ];
    if (!r) return;
    select(r.id);
    tableRef.current
      ?.querySelector<HTMLElement>(`[data-row="${r.id}"]`)
      ?.scrollIntoView({ block: "nearest" });
  };
  const onTableKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "Enter" && selected !== null) {
      e.preventDefault();
      panelRef.current?.focus();
    } else if (e.key === "Escape" && selected !== null) {
      select(null);
    }
  };

  const sortHeader = (k: SortKey, label: string) => {
    const active = sort.key === k;
    return (
      <th aria-sort={active ? (sort.desc ? "descending" : "ascending") : "none"} scope="col">
        <button
          type="button"
          className={devStyles.sortButton}
          onClick={() =>
            set({
              sort: formatSort(
                active
                  ? { key: k, desc: !sort.desc }
                  : { key: k, desc: k !== "a" && k !== "b" && k !== "method" },
              ),
            })
          }
        >
          {label}
          {active && <span aria-hidden="true">{sort.desc ? " ↓" : " ↑"}</span>}
        </button>
      </th>
    );
  };

  const sum = page?.summary;
  const total = page?.total ?? 0;
  return (
    <div className={styles.view}>
      <div className={styles.head}>
        <div className={styles.titleBlock}>
          <h2 className={styles.title}>{t.title}</h2>
          <p className={styles.lead}>{t.lead}</p>
        </div>
        <div className={styles.toolbar}>
          <div className={styles.toolbarQuery}>
            <QueryBox
              value={q}
              label={t.queryLabel}
              placeholder={t.query}
              error={error}
              onChange={(next) => set({ q: next })}
              complete={(text, cursor) => api.complete("nets", text, cursor, run.id)}
            />
            <SavedFiltersMenu tab="nets" query={q} onApply={(next) => set({ q: next })} />
          </div>
          <SegmentedControl<Segment>
            label={t.method}
            value={seg}
            segments={(Object.keys(segments) as Segment[]).map((s) => ({
              value: s,
              label: `${t.methods[s]} · ${count(segCount(s))}`,
            }))}
            onChange={(s) => {
              const vals = segments[s];
              set({ q: setClause(q, ["method"], "method", vals ? [...vals] : null) });
            }}
          />
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={portsOnly}
              onChange={() => set({ ports: portsOnly ? "" : "1" })}
            />
            {t.portsOnly}
          </label>
        </div>
      </div>

      {sum && (
        <div className={styles.cards}>
          <StatCard
            label={t.cards.paired}
            value={count(sum.paired)}
            total={count(Math.max(sum.nets_a, sum.nets_b))}
            progress={Math.max(sum.nets_a, sum.nets_b) ? sum.paired / Math.max(sum.nets_a, sum.nets_b) : 0}
          />
          <StatCard
            label={t.cards.anchored}
            value={count(sum.anchored)}
            onClick={() => set({ q: setClause(q, ["method"], "method", [...segments.name]) })}
          />
          <StatCard
            label={t.cards.auto}
            value={count(sum.auto)}
            onClick={() => set({ q: setClause(q, ["method"], "method", [...segments.auto]) })}
          />
          <StatCard
            label={t.cards.unA}
            value={count(sum.unpaired_a)}
            onClick={() => set({ q: setClause(q, ["method"], "method", ["unmatched"]) })}
          />
          <StatCard
            label={t.cards.unB}
            value={count(sum.unpaired_b)}
            onClick={() => set({ q: setClause(q, ["method"], "method", ["unmatched"]) })}
          />
          {run.interchangeable.nets > 0 && (
            <StatCard
              label={t.cards.groups}
              value={count(run.interchangeable.nets)}
              onClick={() => set({ q: "group>0" })}
            />
          )}
          {sum.resistance.compared ? (
            <StatCard
              label={t.cards.res(percent(sum.resistance.tolerance))}
              value={count(sum.resistance.outside)}
              total={count(sum.resistance.nets)}
              onClick={() => set({ q: setClause(q, ["routside"], "routside", ["true"]) })}
            />
          ) : (
            sum.resistance.total_a + sum.resistance.total_b > 0 && (
              <StatCard label={t.cards.resNotCompared} value="—" sub={sum.resistance.reason} />
            )
          )}
        </div>
      )}

      <div className={styles.body}>
        <section className={devStyles.tableCard} aria-label={t.title}>
          <div className={devStyles.tableScroll} ref={tableRef} tabIndex={0} onKeyDown={onTableKey}>
            <table className={devStyles.table} aria-rowcount={total + 1}>
              <thead>
                <tr aria-rowindex={1}>
                  {sortHeader("a", t.cols.a)}
                  {sortHeader("b", t.cols.b)}
                  {sortHeader("method", t.cols.method)}
                  {sortHeader("pins", t.cols.pins)}
                  <th scope="col">{t.cols.subnodes}</th>
                  {sortHeader("ctotal", t.cols.c)}
                  {sortHeader("rtotal", t.cols.r)}
                </tr>
              </thead>
              <tbody>
                {rows.map((r, i) => (
                  <Row
                    key={r.id}
                    row={r}
                    index={offset + i + 2}
                    selected={r.id === selected}
                    onSelect={() => select(r.id === selected ? null : r.id)}
                  />
                ))}
              </tbody>
            </table>
            {page && rows.length === 0 && (
              <EmptyState
                action={
                  <Button size={32} onClick={() => set({ q: "", ports: "" })}>
                    {strings.devices.clearQuery}
                  </Button>
                }
              >
                {t.noMatch}
              </EmptyState>
            )}
          </div>
          <footer className={devStyles.tableFooter}>
            <span role="status">
              {total > 0
                ? t.showing(count(offset + 1), count(Math.min(offset + pageSize, total)), count(total))
                : ""}
            </span>
            <span className={devStyles.spacer} />
            <Button
              size={32}
              disabled={offset === 0}
              onClick={() => setOffset(Math.max(0, offset - pageSize))}
            >
              {strings.devices.previous}
            </Button>
            <Button
              size={32}
              disabled={offset + pageSize >= total}
              onClick={() => setOffset(offset + pageSize)}
            >
              {strings.devices.next}
            </Button>
          </footer>
        </section>
        {selected !== null && (
          <NetPanel
            ref={panelRef}
            runId={run.id}
            version={run.version}
            id={selected}
            resSum={sum?.resistance}
            go={go}
            onClose={() => {
              select(null);
              tableRef.current?.focus();
            }}
          />
        )}
      </div>
    </div>
  );
}

function methodBadge(m: string) {
  const t = strings.nets;
  const text = t.methodBadge[m] ?? m;
  if (m === "unmatched")
    return (
      <OutlineBadge>
        <span className={styles.unmatched}>{text}</span>
      </OutlineBadge>
    );
  return (
    <OutlineBadge title={t.methodHint[m] ?? strings.methods[m as keyof typeof strings.methods]}>
      {text}
    </OutlineBadge>
  );
}

function Row({
  row,
  index,
  selected,
  onSelect,
}: {
  row: NetRow;
  index: number;
  selected: boolean;
  onSelect: () => void;
}) {
  const t = strings.nets;
  return (
    <tr
      data-row={row.id}
      aria-rowindex={index}
      aria-selected={selected}
      className={selected ? devStyles.selected : undefined}
      onClick={onSelect}
    >
      <td className={styles.mono}>
        <span className={devStyles.pathA}>{row.a || "—"}</span>
        {(row.port || row.global) && (
          <span className={styles.badges}>
            {row.port && <OutlineBadge>{t.port}</OutlineBadge>}
            {row.global && <OutlineBadge>{t.global}</OutlineBadge>}
          </span>
        )}
      </td>
      <td className={styles.mono}>
        <span className={devStyles.pathB}>{row.b || "—"}</span>
        {row.aliases_b > 0 && (
          <span className={styles.badges}>
            <OutlineBadge>{t.aliases(row.aliases_b)}</OutlineBadge>
          </span>
        )}
      </td>
      <td>
        {methodBadge(row.method)}
        {row.group > 0 && (
          <span className={styles.badges}>
            <OutlineBadge title={strings.devices.groupHint(row.group)}>{strings.devices.group}</OutlineBadge>
          </span>
        )}
      </td>
      <td className={styles.mono}>
        {row.pins_a} / {row.pins_b}
      </td>
      <td className={styles.mono}>{row.aliases_a + row.aliases_b || ""}</td>
      <td>
        <div className={devStyles.diff}>
          <span className={styles.mono}>
            {capText(row.ctotal_a, "fF")} → {capText(row.ctotal_b, "fF")}
          </span>
          {row.ctotal_a > 0 && Math.abs(row.delta) >= 0.0005 && <DeltaBadge delta={row.delta} />}
        </div>
      </td>
      <td>
        {row.rcount_a + row.rcount_b > 0 && (
          <div className={devStyles.diff}>
            <span className={styles.mono}>
              {resText(row.rtotal_a)} → {resText(row.rtotal_b)}
            </span>
            {row.routside && (row.rnew ? <DeltaBadge text={t.resNew} /> : <DeltaBadge delta={row.rdelta} />)}
            {row.rwaived && (
              <OutlineBadge title={t.waivedBy(row.rwaived_by.join(", "))}>{t.waived}</OutlineBadge>
            )}
          </div>
        )}
      </td>
    </tr>
  );
}

/** A resistance in ohms with a SPICE suffix: 1250 → "1.25k Ω". */
function resText(v: number): string {
  return `${eng(v, 4)} Ω`;
}

const NetPanel = forwardRef<
  HTMLElement,
  {
    runId: string;
    version: number;
    id: number;
    resSum?: NetResSummary;
    go: ViewProps["go"];
    onClose: () => void;
  }
>(function NetPanel({ runId, version, id, resSum, go, onClose }, ref) {
  const t = strings.nets;
  const [d, setD] = useState<NetDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [allNames, setAllNames] = useState(false);
  useEffect(() => {
    api.net(runId, id).then(
      (x) => {
        setD(x);
        setError(null);
      },
      (e: unknown) => setError(errorMessage(e)),
    );
  }, [runId, version, id]);
  const row = d?.row;
  const netQuery = row ? (row.a ? `a.net=${quote(row.a)}` : `b.net=${quote(row.b)}`) : "";
  const names = d ? (allNames ? d.aliases : d.aliases.slice(0, 8)) : [];
  const sized = useResizable("net-panel", panelBounds, "--panel-width", "left", strings.common.resize);
  return (
    <aside
      ref={ref}
      tabIndex={-1}
      className={`${devStyles.panel} ${devStyles.sized}`}
      {...sized.props}
      aria-label={t.overline}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onClose();
        }
      }}
    >
      {sized.handle}
      <div className={devStyles.panelHead}>
        <div className={devStyles.panelTitle}>
          <span className={devStyles.overline}>{t.overline}</span>
          {row && (
            <span className={devStyles.pairNames}>
              <span className={devStyles.pathA}>{row.a || "—"}</span>
              <span className={devStyles.faint}> ↔ </span>
              <span className={devStyles.pathB}>{row.b || "—"}</span>
            </span>
          )}
        </div>
        <Button variant="icon" size={32} aria-label={t.close} onClick={onClose}>
          <Icon name="close" size={16} />
        </Button>
      </div>
      {error && <Callout variant="danger">{error}</Callout>}
      {d && row && (
        <>
          <Callout variant={row.method === "unmatched" ? "warning" : "info"}>{d.explanation}</Callout>
          {d.alias_count > 0 && (
            <section className={devStyles.panelSection}>
              <h3 className={devStyles.overline}>{t.namesTitle}</h3>
              <ul className={styles.list}>
                {names.map((n) => (
                  <li key={n}>{n}</li>
                ))}
              </ul>
              {!allNames && d.alias_count > names.length && (
                <LinkButton onClick={() => setAllNames(true)}>
                  {t.showAllNames(d.alias_count - names.length)}
                </LinkButton>
              )}
            </section>
          )}
          <section className={devStyles.panelSection}>
            <h3 className={devStyles.overline}>{t.devicesTitle(count(d.device_count))}</h3>
            <ul className={styles.list}>
              {d.devices.map((x) => (
                <li key={x.id}>
                  <span className={devStyles.faint}>{x.role}</span>
                  <LinkButton onClick={() => go("devices", { q: netQuery, sel: String(x.id) })}>
                    <span className={devStyles.pathA}>{x.a || "—"}</span>
                    <span className={devStyles.faint}> ↔ </span>
                    <span className={devStyles.pathB}>{x.b || "—"}</span>
                  </LinkButton>
                  <StatusBadge status={x.status} />
                </li>
              ))}
            </ul>
            {d.device_count > d.devices.length && (
              <LinkButton onClick={() => go("devices", { q: netQuery })}>
                {t.devicesMore(count(d.device_count - d.devices.length))}
              </LinkButton>
            )}
          </section>
          {row.rcount_a + row.rcount_b > 0 && (
            <section className={devStyles.panelSection}>
              <h3 className={devStyles.overline}>{t.resTitle}</h3>
              <ul className={styles.list}>
                <li>
                  <span className={styles.value}>
                    {t.resLine(resText(row.rtotal_a), resText(row.rtotal_b))}
                  </span>
                  {row.routside &&
                    (row.rnew ? <DeltaBadge text={t.resNew} /> : <DeltaBadge delta={row.rdelta} />)}
                </li>
                <li className={styles.sub}>{t.resCounts(count(row.rcount_a), count(row.rcount_b))}</li>
                <li className={styles.sub}>
                  {row.rwaived
                    ? t.waivedBy(row.rwaived_by.join(", "))
                    : !resSum
                      ? ""
                      : !resSum.compared
                        ? t.resNotCompared(resSum.reason)
                        : row.routside
                          ? t.resOutside(percent(resSum.tolerance))
                          : t.resWithin}
                </li>
              </ul>
            </section>
          )}
          <section className={devStyles.panelSection}>
            <h3 className={devStyles.overline}>{t.capsTitle}</h3>
            {d.caps.length === 0 && <span className={styles.sub}>{t.noCaps}</span>}
            <ul className={styles.list}>
              {d.caps.map((c) => (
                <li key={c.id}>
                  <span className={styles.elementName}>{c.other}</span>
                  <span className={styles.value}>
                    {capValue(c.c_a, "fF", c.factor)} → {capValue(c.c_b, "fF", c.factor)}
                  </span>
                </li>
              ))}
            </ul>
            <LinkButton
              onClick={() =>
                go("capacitance", { q: `net=${quote(row.a || row.b)}`, outside: "0", ground: "0" })
              }
            >
              {t.openCaps}
            </LinkButton>
          </section>
        </>
      )}
    </aside>
  );
});
