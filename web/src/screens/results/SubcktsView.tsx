import { useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { QueryError, SubcktPage } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { EmptyState, OutlineBadge, StatusBadge } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { QueryBox } from "../../components/QueryBox";
import { count } from "../../lib/format";
import { strings } from "../../strings";
import devStyles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";
import styles from "./Views.module.css";

const pageSize = 250;

/** Subcircuits tab, flatten mode (specs/ui/screens/subcircuits.md). */
export function SubcktsView({ run, view, onView, go, onError }: ViewProps) {
  const t = strings.subckts;
  const q = view.q ?? "";
  const showAll = view.all === "1";
  const [toggled, setToggled] = useState<string[]>([]);
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<SubcktPage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);

  const key = `${q}|${showAll}`;
  const [seen, setSeen] = useState(key);
  if (seen !== key) {
    setSeen(key);
    setOffset(0);
    setToggled([]);
  }

  useEffect(() => {
    const ctl = new AbortController();
    api
      .subckts(
        run.id,
        {
          q,
          offset,
          limit: pageSize,
          facets: ["status"],
          flags: { show_all: showAll },
          repeated: { toggle: toggled },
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
  }, [run.id, run.version, q, offset, showAll, toggled, onError]);

  const rows = page?.rows ?? [];
  const maxDiff = Math.max(1, ...rows.map((r) => r.differences));
  const virtual = rows.some((r) => r.virtual);
  const tree = q === "";
  const toggle = (path: string) =>
    setToggled((cur) => (cur.includes(path) ? cur.filter((p) => p !== path) : [...cur, path]));
  const total = page?.total ?? 0;

  return (
    <div className={styles.view}>
      <div className={styles.head}>
        <div className={styles.titleBlock}>
          <h2 className={styles.title}>{t.title}</h2>
          <p className={styles.lead}>{virtual ? t.leadVirtual : t.lead}</p>
        </div>
        <div className={styles.toolbar}>
          <div className={styles.toolbarQuery}>
            <QueryBox
              value={q}
              label={t.queryLabel}
              placeholder={t.query}
              error={error}
              onChange={(next) => onView({ ...view, q: next })}
              complete={(text, cursor) => api.complete("subckts", text, cursor, run.id)}
            />
          </div>
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={showAll}
              onChange={() => onView({ ...view, all: showAll ? "" : "1" })}
            />
            {t.showAll}
          </label>
        </div>
      </div>
      <section className={devStyles.tableCard} aria-label={t.title}>
        <div className={devStyles.tableScroll}>
          <table className={devStyles.table} role={tree ? "treegrid" : undefined}>
            <thead>
              <tr>
                <th scope="col">{t.cols.path}</th>
                <th scope="col">{t.cols.cell}</th>
                <th scope="col">{t.cols.devices}</th>
                <th scope="col">{t.cols.diffs}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr
                  key={r.id}
                  aria-level={tree ? r.depth + 1 : undefined}
                  aria-expanded={tree && r.children > 0 ? r.expanded : undefined}
                  tabIndex={0}
                  onClick={() => go("devices", r.query ? { q: r.query } : {})}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") go("devices", r.query ? { q: r.query } : {});
                    else if ((e.key === "ArrowRight" && !r.expanded) || (e.key === "ArrowLeft" && r.expanded))
                      if (tree && r.children > 0) toggle(r.path);
                  }}
                >
                  <td className={styles.mono}>
                    <span
                      className={styles.tree}
                      style={tree ? { paddingLeft: `${r.depth * 16}px` } : undefined}
                    >
                      {tree && r.children > 0 ? (
                        <button
                          type="button"
                          className={styles.chevron}
                          aria-expanded={r.expanded}
                          aria-label={r.expanded ? t.collapse(r.path || t.top) : t.expand(r.path || t.top)}
                          onClick={(e) => {
                            e.stopPropagation();
                            toggle(r.path);
                          }}
                        >
                          <Icon name="chevronRight" size={14} />
                        </button>
                      ) : (
                        tree && <span className={styles.treeSpacer} />
                      )}
                      {r.path === "" ? t.top : tree ? lastComponent(r.path) : r.path}
                    </span>
                  </td>
                  <td className={styles.mono}>
                    {r.cell_a || (r.virtual ? "" : "—")}
                    {r.cell_b && r.cell_b !== r.cell_a && (
                      <span className={styles.badges}>
                        <OutlineBadge>{t.cellB(r.cell_b)}</OutlineBadge>
                      </span>
                    )}
                  </td>
                  <td className={styles.mono}>
                    {count(r.devices_a)}
                    {r.devices_b !== r.devices_a && (
                      <span className={devStyles.faint}> / {count(r.devices_b)}</span>
                    )}
                  </td>
                  <td>
                    <div className={styles.diffCell}>
                      <span className={styles.mono}>{count(r.differences)}</span>
                      {r.differences > 0 && (
                        <span
                          className={styles.miniBar}
                          style={{ width: `${Math.max(2, (r.differences / maxDiff) * 80)}px` }}
                          aria-hidden="true"
                        />
                      )}
                    </div>
                    {r.worst && <StatusBadge status={r.worst} />}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {page && rows.length === 0 && (
            <EmptyState
              action={
                <Button size={32} onClick={() => onView({ ...view, q: "" })}>
                  {strings.devices.clearQuery}
                </Button>
              }
            >
              {t.noMatch}
            </EmptyState>
          )}
        </div>
        <footer className={devStyles.tableFooter}>
          <span role="status">{page ? t.showing(count(total), count(page.with_differences)) : ""}</span>
          <span className={devStyles.spacer} />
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
        </footer>
      </section>
    </div>
  );
}

function lastComponent(p: string): string {
  const i = Math.max(p.lastIndexOf("."), p.lastIndexOf("/"));
  return i >= 0 ? p.slice(i + 1) : p;
}
