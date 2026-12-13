import { forwardRef, useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { LibraryDetail, LibraryParam, RunSummary } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { DeltaBadge, LinkButton, OutlineBadge, StatusBadge } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { useResizable } from "../../components/Resize";
import { eng } from "../../lib/format";
import { strings } from "../../strings";
import { CoverageSketch } from "./CoverageSketch";
import { panelBounds } from "./DetailPanel";
import { itemQuery } from "./ModelsView";
import { kindLabel, sectionLabel } from "./library";
import { MarkLibraryDialog } from "./Waivers";
import styles from "./DevicesView.module.css";
import lib from "./Library.module.css";

interface LibraryDetailPanelProps {
  run: RunSummary;
  /** The per-section row shown. */
  row: number;
  onClose: () => void;
  /** Opens another per-section row of the same item. */
  onSelect: (row: number) => void;
  /**
   * Filters the Models table and selects a row (cross-links of section
   * parameters).
   */
  onQuery: (q: string, row?: number) => void;
  /** Opens the Side-by-side source tab at a file:line of a side. */
  onSource: (side: "a" | "b", file: string, line: number) => void;
}

/** "path:line" as written by the server. */
function splitLoc(loc: string): { file: string; line: number } | null {
  const m = /^(.*):(\d+)$/.exec(loc);
  return m ? { file: m[1] ?? "", line: Number(m[2]) } : null;
}

/** Detail panel of a library row (specs/ui/screens/models.md#detail-panel). */
export const LibraryDetailPanel = forwardRef<HTMLElement, LibraryDetailPanelProps>(
  function LibraryDetailPanel({ run, row: id, onClose, onSelect, onQuery, onSource }, ref) {
    const t = strings.library.detail;
    const [d, setD] = useState<LibraryDetail | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [showAll, setShowAll] = useState(false);
    // Mark as expected: the whole row ("") or one parameter.
    const [marking, setMarking] = useState<string | null>(null);
    useEffect(() => {
      api.libraryRow(run.id, id).then(
        (x) => {
          setD(x);
          setError(null);
        },
        (e: unknown) => setError(errorMessage(e)),
      );
    }, [run.id, run.version, id]);

    const sized = useResizable("detail-panel", panelBounds, "--panel-width", "left", strings.common.resize);
    const row = d?.row;
    const structural = d?.params.filter((p) => p.structural) ?? [];
    const others = d?.params.filter((p) => !p.structural) ?? [];
    const differing = others.filter((p) => !p.equal && !p.ignored);
    const identical = others.filter((p) => p.equal || p.ignored);
    const markable = !!row && row.status !== "identical" && row.status !== "waived";
    // Card parameters are marked one by one on a model or bin whose card
    // parameters differ; a structural pair or a family is marked whole
    // (as the server does).
    const perParam =
      markable &&
      row?.status === "mismatch" &&
      row.kind === "model" &&
      !row.structural &&
      row.changed.length > 0;
    const section = row ? sectionLabel(row.section_a, row.section_b) : "";

    return (
      <aside
        ref={ref}
        tabIndex={-1}
        className={`${styles.panel} ${styles.sized}`}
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
        <div className={styles.panelHead}>
          <div className={styles.panelTitle}>
            <span className={styles.overline}>
              {t.overline}
              {row && ` · ${kindLabel(row.kind)}`}
            </span>
            {row && (
              <span className={styles.pairNames}>
                <span className={styles.mono}>{row.label}</span> <StatusBadge status={row.status} />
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
            {row.summary && (
              <Callout variant={row.status === "mismatch" ? "info" : "warning"}>{row.summary}</Callout>
            )}

            <section className={styles.panelSection}>
              <h3 className={styles.overline}>{t.sections}</h3>
              <div className={lib.sectionChips}>
                {d.items.map((it) => (
                  <button
                    key={it.row}
                    type="button"
                    className={`${lib.sectionChip} ${it.row === id ? lib.sectionChipActive : ""}`}
                    aria-pressed={it.row === id}
                    title={strings.status.names[it.status as keyof typeof strings.status.names] ?? it.status}
                    onClick={() => onSelect(it.row)}
                  >
                    <span className={lib[`glyph-${it.status}`]}>{it.section}</span>
                  </button>
                ))}
                {d.items.length === 0 && <span className={styles.mono}>{section}</span>}
              </div>
            </section>

            {(d.name_a !== d.name_b || d.range_a || d.range_b) && (
              <section className={styles.panelSection}>
                <h3 className={styles.overline}>{t.bin}</h3>
                {d.name_a !== d.name_b && (
                  <p className={styles.mono}>
                    {t.pairedBins}: <span className={styles.pathA}>{d.name_a || "—"}</span> ↔{" "}
                    <span className={styles.pathB}>{d.name_b || "—"}</span>
                  </p>
                )}
                {d.range_a && (
                  <p>
                    {t.range("A")}: <span className={styles.mono}>{d.range_a}</span>
                  </p>
                )}
                {d.range_b && (
                  <p>
                    {t.range("B")}: <span className={styles.mono}>{d.range_b}</span>
                  </p>
                )}
              </section>
            )}

            {structural.length > 0 && (
              <section className={styles.panelSection}>
                <h3 className={styles.overline}>{t.structural}</h3>
                <ParamTable params={structural} />
              </section>
            )}

            {others.length > 0 && (
              <section className={styles.panelSection}>
                <h3 className={styles.overline}>{t.params}</h3>
                <ParamTable
                  params={showAll ? [...differing, ...identical] : differing}
                  onMark={perParam ? (p) => setMarking(p) : undefined}
                />
                {identical.length > 0 && (
                  <LinkButton onClick={() => setShowAll(!showAll)}>
                    {showAll ? t.hideIdentical : t.showIdentical(identical.length)}
                  </LinkButton>
                )}
              </section>
            )}

            {d.coverage && (
              <section className={styles.panelSection}>
                <h3 className={styles.overline}>{t.coverage}</h3>
                {d.coverage.rebinned && <p className={styles.hint}>{t.rebinned}</p>}
                {d.coverage.not_computed ? (
                  <p className={styles.hint}>{t.coverageNotComputed}</p>
                ) : (
                  <CoverageSketch coverage={d.coverage} onBin={onSelect} />
                )}
                <p className={styles.faint}>
                  {t.binsOf("A", d.coverage.bins_a)} · {t.binsOf("B", d.coverage.bins_b)}
                </p>
                {d.coverage.only_a.length > 0 && (
                  <p>
                    {t.onlyIn("A")}: <span className={styles.mono}>{d.coverage.only_a.join(", ")}</span>
                  </p>
                )}
                {d.coverage.only_b.length > 0 && (
                  <p>
                    {t.onlyIn("B")}: <span className={styles.mono}>{d.coverage.only_b.join(", ")}</span>
                  </p>
                )}
              </section>
            )}

            {d.moves.length > 0 && (
              <section className={styles.panelSection}>
                <h3 className={styles.overline}>{t.moves}</h3>
                <ul className={styles.plain}>
                  {d.moves.map((m) => (
                    <li key={`${m.row}-${m.param}`}>
                      <LinkButton
                        onClick={() => onQuery(itemQuery(row.section_a || row.section_b, m.name), m.row)}
                      >
                        <span className={styles.mono}>
                          {m.model}.{m.param}
                        </span>
                      </LinkButton>{" "}
                      <span className={styles.faint}>
                        {m.a} → {m.b}
                      </span>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            {d.cell && (
              <section className={styles.panelSection}>
                <p className={styles.mono}>
                  {t.ports("A")}: {d.cell.ports_a.join(" ") || "—"}
                </p>
                <p className={styles.mono}>
                  {t.ports("B")}: {d.cell.ports_b.join(" ") || "—"}
                </p>
                <p className={styles.faint}>
                  {t.cellDevices(d.cell.devices_a, d.cell.devices_b, d.cell.differences)}
                </p>
              </section>
            )}

            {(d.source_a || d.source_b) && (
              <section className={styles.panelSection}>
                {(["a", "b"] as const).map((s) => {
                  const loc = s === "a" ? d.source_a : d.source_b;
                  const at = splitLoc(loc);
                  if (!loc) return null;
                  // The file name, the full path in the tooltip.
                  const short = at ? `${at.file.split("/").pop() ?? at.file}:${at.line}` : loc;
                  return (
                    <p key={s}>
                      {t.source(s.toUpperCase())}:{" "}
                      {at ? (
                        <LinkButton onClick={() => onSource(s, at.file, at.line)} title={loc}>
                          <span className={styles.loc}>{short}</span>
                        </LinkButton>
                      ) : (
                        <span className={styles.loc}>{loc}</span>
                      )}
                    </p>
                  );
                })}
                {(d.sha256_a || d.sha256_b) && (
                  <p className={styles.faint}>
                    {t.digest}: {d.sha256_a.slice(0, 12) || "—"} / {d.sha256_b.slice(0, 12) || "—"}
                  </p>
                )}
              </section>
            )}

            <div className={styles.panelActions}>
              {markable && (
                <Button size={32} onClick={() => setMarking("")}>
                  {t.mark}
                </Button>
              )}
            </div>
            {d.waived_by.length > 0 && (
              <p className={styles.faint} role="status">
                {t.waivedBy}: {d.waived_by.join(", ")}
              </p>
            )}
            {marking !== null && (
              <MarkLibraryDialog
                run={run.id}
                row={row.index}
                param={marking || undefined}
                hint={
                  marking
                    ? t.markParamHint(marking)
                    : perParam && row.changed.length > 0
                      ? t.markChangedHint(row.changed.join(", "))
                      : t.markRowHint
                }
                onClose={() => setMarking(null)}
                onDone={() => setMarking(null)}
              />
            )}
          </>
        )}
      </aside>
    );
  },
);

/**
 * Parameters with their expressions (ParamTable): each side shows its
 * value, with the expression as written below it when there is one.
 */
function ParamTable({ params, onMark }: { params: LibraryParam[]; onMark?: (p: string) => void }) {
  const t = strings.library.detail;
  const show = (s: string, n: number | null) => (n !== null ? eng(n) : s || "—");
  const side = (v: string, n: number | null, expr: string) => (
    <>
      <div className={styles.mono}>{show(v, n)}</div>
      {expr && expr !== v && (
        <div className={`${styles.mono} ${lib.expr}`} title={expr}>
          {expr}
        </div>
      )}
    </>
  );
  return (
    <table className={styles.grid}>
      <thead>
        <tr>
          <th scope="col">{t.cols.name}</th>
          <th scope="col" title={`${t.cols.a} / ${t.cols.exprA}`}>
            A
          </th>
          <th scope="col" title={`${t.cols.b} / ${t.cols.exprB}`}>
            B
          </th>
          <th scope="col">{t.cols.delta}</th>
          {onMark && (
            <th scope="col">
              <span className="visually-hidden">{t.mark}</span>
            </th>
          )}
        </tr>
      </thead>
      <tbody>
        {params.map((p) => {
          const differs = !p.equal && !p.ignored;
          return (
            <tr
              key={p.name}
              data-param={p.name}
              className={differs ? styles.diffRow : p.ignored ? styles.ignoredRow : undefined}
            >
              <td>
                {p.name}
                {p.ignored && <span className={styles.faint}> {strings.detail.ignored}</span>}
                {p.expr_changed && (
                  <div>
                    <OutlineBadge>{t.exprChanged}</OutlineBadge>
                  </div>
                )}
              </td>
              <td>{side(p.a, p.a_num, p.expr_a)}</td>
              <td>{side(p.b, p.b_num, p.expr_b)}</td>
              <td>{differs && p.delta !== null && <DeltaBadge delta={p.delta} />}</td>
              {onMark && (
                <td>
                  {differs && (
                    <Button
                      variant="icon"
                      size={32}
                      aria-label={t.markParam(p.name)}
                      title={t.markParam(p.name)}
                      onClick={() => onMark(p.name)}
                    >
                      <Icon name="check" size={14} />
                    </Button>
                  )}
                </td>
              )}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
