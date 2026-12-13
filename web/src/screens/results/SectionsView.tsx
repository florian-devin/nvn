import { useEffect, useRef, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { LibraryMatrix, RunSummary } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { EmptyState, StatusBadge } from "../../components/Display";
import { count, signedPercent } from "../../lib/format";
import { quote } from "../../lib/nav";
import { strings } from "../../strings";
import { LibraryDetailPanel } from "./LibraryDetailPanel";
import { kindLabel, matrixGlyph } from "./library";
import styles from "./DevicesView.module.css";
import lib from "./Library.module.css";
import type { ViewProps } from "./viewProps";

const pageSize = 500;

interface SectionsViewProps extends ViewProps {
  onRun: (r: RunSummary) => void;
}

/** Sections tab of a library run (specs/ui/screens/models.md#sections-tab). */
export function SectionsView({ run, view, onView, go, onError }: SectionsViewProps) {
  const t = strings.library.sections;
  const [m, setM] = useState<LibraryMatrix | null>(null);
  const [limit, setLimit] = useState(pageSize);
  const selected = view.sel ? Number(view.sel) : null;
  const panelRef = useRef<HTMLElement>(null);
  const setSelected = (id: number | null) => onView({ ...view, sel: id === null ? "" : String(id) });

  useEffect(() => {
    const ctl = new AbortController();
    api
      .libraryMatrix(run.id, { q: "", offset: 0, limit, facets: [] }, ctl.signal)
      .then(setM, (e: unknown) => {
        if ((e as Error).name !== "AbortError") onError(errorMessage(e));
      });
    return () => ctl.abort();
  }, [run.id, run.version, limit, onError]);

  const status = (s: string) => strings.status.names[s as keyof typeof strings.status.names] ?? s;
  // The Models query of one column: its A section, else its B section.
  const columnQuery = (c: LibraryMatrix["columns"][number]) => `section:${quote(c.section_a || c.section_b)}`;

  return (
    <div className={styles.body}>
      <div className={lib.sectionsPage} style={{ flex: 1, minWidth: 0 }}>
        <section className={lib.card} aria-labelledby="section-params-title">
          <h2 id="section-params-title" className={lib.cardTitle}>
            {t.paramsTitle}
          </h2>
          {m && m.params.length === 0 && <p className={styles.faint}>{t.noParams}</p>}
          {m && m.params.length > 0 && (
            <table className={styles.grid}>
              <thead>
                <tr>
                  <th scope="col">{strings.library.models.cols.section}</th>
                  <th scope="col">{strings.library.detail.cols.name}</th>
                  <th scope="col">A</th>
                  <th scope="col">B</th>
                  <th scope="col">{strings.library.models.cols.status}</th>
                </tr>
              </thead>
              <tbody>
                {m.params.map((p) => (
                  <tr
                    key={p.row}
                    className={selected === p.row ? styles.selected : undefined}
                    onClick={() => setSelected(selected === p.row ? null : p.row)}
                  >
                    <td className={styles.mono}>{p.section}</td>
                    <td className={styles.mono}>{p.name}</td>
                    <td className={styles.mono}>{p.a || "—"}</td>
                    <td className={styles.mono}>{p.b || "—"}</td>
                    <td>
                      <StatusBadge status={p.status} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>

        <section className={lib.card} aria-labelledby="matrix-title">
          <h2 id="matrix-title" className={lib.cardTitle}>
            {t.matrixTitle}
          </h2>
          {m && m.rows.length === 0 && <EmptyState>{t.noRows}</EmptyState>}
          {m && m.rows.length > 0 && (
            <div className={lib.matrixScroll}>
              <table className={lib.matrix} aria-label={t.matrixTitle}>
                <thead>
                  <tr>
                    <th scope="col">{t.item}</th>
                    {m.columns.map((c) => (
                      <th key={c.row} scope="col">
                        <button
                          type="button"
                          className={lib.headButton}
                          title={t.header(c.label, c.differences)}
                          onClick={() => go("models", { q: columnQuery(c) })}
                        >
                          {c.label}
                          <span className={lib.headCount}>{count(c.differences)}</span>
                        </button>
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {m.rows.map((r) => (
                    <tr key={r.group}>
                      <th scope="row" title={kindLabel(r.kind)}>
                        {r.label}
                      </th>
                      {r.cells.map((c, i) => {
                        const col = m.columns[i];
                        const label = col?.label ?? "";
                        if (c.row < 0) return <td key={i} aria-label={`${label} · —`} />;
                        const delta =
                          c.status === "mismatch" && c.delta_max ? signedPercent(c.delta_max) : "";
                        const tip = t.cell(label, status(c.status), delta);
                        return (
                          <td key={i}>
                            <button
                              type="button"
                              className={`${lib.cellButton} ${lib[`cell-${c.status}`] ?? ""} ${
                                selected === c.row ? lib.selectedCell : ""
                              }`}
                              title={tip}
                              aria-label={`${r.label} · ${tip}`}
                              data-cell={`${r.label}|${label}`}
                              onClick={() => setSelected(selected === c.row ? null : c.row)}
                            >
                              {matrixGlyph(c.status)}
                            </button>
                          </td>
                        );
                      })}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {m && (
            <footer className={styles.tableFooter}>
              <span role="status">{t.showing(count(m.rows.length), count(m.total))}</span>
              <span className={styles.spacer} />
              {m.rows.length < m.total && (
                <Button size={32} onClick={() => setLimit(limit + pageSize)}>
                  {t.more}
                </Button>
              )}
            </footer>
          )}
        </section>
      </div>

      {selected !== null && (
        <LibraryDetailPanel
          ref={panelRef}
          run={run}
          row={selected}
          onClose={() => setSelected(null)}
          onSelect={setSelected}
          onQuery={(q, row) => go("models", { q, sel: row === undefined ? "" : String(row) })}
          onSource={(side, file, line) => go("source", { [`f${side}`]: file, [`l${side}`]: String(line) })}
        />
      )}
    </div>
  );
}
