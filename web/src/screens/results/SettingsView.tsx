import { forwardRef, useEffect, useRef, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { QueryError, SettingDef, SettingDetail, SettingRow, SettingsPage } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { DeltaBadge, EmptyState, LinkButton, OutlineBadge, StatusBadge } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { QueryBox } from "../../components/QueryBox";
import { useResizable } from "../../components/Resize";
import { count } from "../../lib/format";
import { strings } from "../../strings";
import { panelBounds } from "./DetailPanel";
import devStyles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";
import styles from "./Views.module.css";
import { MarkLibraryDialog } from "./Waivers";

const pageSize = 1000;

/** The name of a row: "A → B" when option_map paired different names. */
export function settingName(r: SettingRow): string {
  if (r.name_a && r.name_b && r.name_a.toLowerCase() !== r.name_b.toLowerCase())
    return `${r.name_a} → ${r.name_b}`;
  return r.name_a || r.name_b;
}

function Value({ name, value, flag }: { name: string; value: SettingRow["value_a"]; flag: boolean }) {
  if (!name) return <span className={devStyles.faint}>—</span>;
  if (flag || !value) return <span className={styles.pill}>{strings.options.flag}</span>;
  return <span className={styles.mono}>{value.raw}</span>;
}

/** Options tab (specs/ui/screens/options.md, REQ-UI-024). */
export function SettingsView({ run, view, onView, go, onError }: ViewProps) {
  const t = strings.options;
  const q = view.q ?? "";
  const showAll = view.all === "1";
  const sel = view.sel ? Number(view.sel) : null;
  const [page, setPage] = useState<SettingsPage | null>(null);
  const [error, setError] = useState<QueryError | null>(null);
  const panelRef = useRef<HTMLElement>(null);

  useEffect(() => {
    const ctl = new AbortController();
    api
      .settings(
        run.id,
        { q, offset: 0, limit: pageSize, facets: [], flags: { identical: showAll } },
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
  }, [run.id, run.version, q, showAll, onError]);

  const select = (id: number | null) => onView({ ...view, sel: id === null ? "" : String(id) });
  const rows = page?.items ?? [];
  const groups = (["option", "param"] as const).map((kind) => ({
    kind,
    rows: rows.filter((r) => r.kind === kind),
  }));

  return (
    <div className={styles.view}>
      <div className={styles.head}>
        <div className={styles.titleBlock}>
          <h2 className={styles.title}>{t.title}</h2>
          <p className={styles.lead}>{t.lead}</p>
        </div>
        {page?.compared !== false && (
          <div className={styles.toolbar}>
            <div className={styles.toolbarQuery}>
              <QueryBox
                value={q}
                label={t.queryLabel}
                placeholder={t.query}
                error={error}
                onChange={(next) => onView({ ...view, q: next })}
                complete={(text, cursor) => api.complete("settings", text, cursor, run.id)}
              />
            </div>
            <label className={styles.check}>
              <input
                type="checkbox"
                checked={showAll}
                onChange={() => onView({ ...view, all: showAll ? "" : "1" })}
              />
              {t.showIdentical}
            </label>
          </div>
        )}
      </div>
      {page && !page.compared && <Callout variant="info">{t.notCompared(page.reason)}</Callout>}
      {page && page.compared && page.rows === 0 && <EmptyState icon="search">{t.none}</EmptyState>}
      {page && page.compared && page.rows > 0 && (
        <div className={styles.body}>
          <section className={devStyles.tableCard} aria-label={t.title}>
            <div className={devStyles.tableScroll}>
              <table className={devStyles.table}>
                <thead>
                  <tr>
                    <th scope="col">{t.cols.status}</th>
                    <th scope="col">{t.cols.name}</th>
                    <th scope="col">{t.cols.a}</th>
                    <th scope="col">{t.cols.b}</th>
                    <th scope="col">{t.cols.delta}</th>
                    <th scope="col">{t.cols.locA}</th>
                    <th scope="col">{t.cols.locB}</th>
                  </tr>
                </thead>
                {groups.map(
                  (g) =>
                    g.rows.length > 0 && (
                      <tbody key={g.kind}>
                        <tr className={styles.groupRow}>
                          <th scope="colgroup" colSpan={7}>
                            {t.groups[g.kind]} · {t.differ(g.kind === "option" ? page.options : page.params)}
                          </th>
                        </tr>
                        {g.rows.map((r) => (
                          <Row
                            key={r.id}
                            row={r}
                            selected={r.id === sel}
                            onSelect={() => select(r.id === sel ? null : r.id)}
                          />
                        ))}
                      </tbody>
                    ),
                )}
              </table>
              {rows.length === 0 && (
                <EmptyState
                  action={
                    q !== "" ? (
                      <Button size={32} onClick={() => onView({ ...view, q: "" })}>
                        {strings.devices.clearQuery}
                      </Button>
                    ) : (
                      <Button size={32} onClick={() => onView({ ...view, all: "1" })}>
                        {t.showIdentical}
                      </Button>
                    )
                  }
                >
                  {q !== "" ? t.noMatch : t.allIdentical}
                </EmptyState>
              )}
            </div>
            <footer className={devStyles.tableFooter}>
              <span role="status">{t.showing(count(page.total))}</span>
            </footer>
          </section>
          {sel !== null && (
            <SettingPanel
              ref={panelRef}
              run={run.id}
              version={run.version}
              row={sel}
              onClose={() => select(null)}
              onSource={(side, file, line) =>
                go("source", { [`f${side}`]: file, [`l${side}`]: String(line) })
              }
              onError={onError}
            />
          )}
        </div>
      )}
    </div>
  );
}

function Row({ row, selected, onSelect }: { row: SettingRow; selected: boolean; onSelect: () => void }) {
  const t = strings.options;
  const label = row.status === "mismatch" ? "≠ Value" : undefined;
  const struck = row.ignored ? styles.struck : undefined;
  return (
    <tr
      data-row={row.id}
      aria-selected={selected}
      className={selected ? devStyles.selected : undefined}
      tabIndex={0}
      onClick={onSelect}
      onKeyDown={(e) => {
        if (e.key === "Enter") onSelect();
      }}
      title={row.ignored ? t.ignored(row.ignored_by) : undefined}
    >
      <td>
        <StatusBadge status={row.status} label={label} />
      </td>
      <td className={`${styles.mono} ${struck ?? ""}`}>
        {settingName(row)}
        {row.library && (
          <span className={styles.badges}>
            <OutlineBadge title={t.libraryTip}>{t.library}</OutlineBadge>
          </span>
        )}
      </td>
      <td className={struck}>
        <Value name={row.name_a} value={row.value_a} flag={row.flag_a} />
        {row.overridden_a > 0 && (
          <span className={styles.badges} title={t.overriddenTip(row.overridden_a)}>
            <OutlineBadge>{t.overridden(row.overridden_a)}</OutlineBadge>
          </span>
        )}
      </td>
      <td className={struck}>
        <Value name={row.name_b} value={row.value_b} flag={row.flag_b} />
        {row.overridden_b > 0 && (
          <span className={styles.badges} title={t.overriddenTip(row.overridden_b)}>
            <OutlineBadge>{t.overridden(row.overridden_b)}</OutlineBadge>
          </span>
        )}
      </td>
      <td>{row.delta !== null && row.delta !== 0 && <DeltaBadge delta={row.delta} />}</td>
      <td className={`${styles.mono} ${devStyles.pathA}`}>{row.source_a.location}</td>
      <td className={`${styles.mono} ${devStyles.pathB}`}>{row.source_b.location}</td>
    </tr>
  );
}

interface SettingPanelProps {
  run: string;
  version: number;
  row: number;
  onClose: () => void;
  onSource: (side: "a" | "b", file: string, line: number) => void;
  onError: (m: string) => void;
}

/** Detail panel of a settings row: every definition of each side. */
const SettingPanel = forwardRef<HTMLElement, SettingPanelProps>(function SettingPanel(
  { run, version, row, onClose, onSource, onError },
  ref,
) {
  const t = strings.options;
  const [d, setD] = useState<SettingDetail | null>(null);
  const [marking, setMarking] = useState(false);
  const [reload, setReload] = useState(0);
  useEffect(() => {
    api.setting(run, row).then(setD, (e: unknown) => onError(errorMessage(e)));
  }, [run, version, row, reload, onError]);
  const sized = useResizable("detail-panel", panelBounds, "--panel-width", "left", strings.common.resize);
  const r = d?.row;
  const markable = !!r && r.status !== "identical" && r.status !== "waived" && !r.ignored;
  const defs = (side: "a" | "b", list: SettingDef[]) => (
    <section className={devStyles.panelSection}>
      <h3 className={devStyles.overline}>{t.definitions(side.toUpperCase())}</h3>
      {list.length === 0 && <p className={devStyles.faint}>{t.noDefinition}</p>}
      <ul>
        {list.map((x, i) => (
          <li key={i}>
            <span className={styles.mono}>{x.flag || !x.value ? t.flag : x.value.raw}</span>{" "}
            {x.source.file ? (
              <LinkButton
                onClick={() => onSource(side, x.source.file, x.source.line)}
                title={strings.results.sourceLink}
              >
                {x.source.location}
              </LinkButton>
            ) : (
              <span className={styles.mono}>{x.source.location || "—"}</span>
            )}
            {x.statement && <span className={devStyles.faint}> · {t.statement(x.statement)}</span>}
            {x.dialect && <span className={devStyles.faint}> · {x.dialect}</span>}
            {x.library && (
              <span className={devStyles.faint}> · {x.section ? t.section(x.section) : t.library}</span>
            )}
            {x.effective && list.length > 1 && (
              <span className={styles.badges}>
                <OutlineBadge>{t.effective}</OutlineBadge>
              </span>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
  return (
    <aside
      ref={ref}
      tabIndex={-1}
      className={`${devStyles.panel} ${devStyles.sized}`}
      {...sized.props}
      aria-label={r ? t.detailTitle(r.kind, settingName(r)) : t.title}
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
          {r && (
            <span className={devStyles.pairNames}>
              <span className={styles.mono}>{t.detailTitle(r.kind, settingName(r))}</span>{" "}
              <StatusBadge status={r.status} label={r.status === "mismatch" ? "≠ Value" : undefined} />
            </span>
          )}
        </div>
        <Button variant="icon" size={32} aria-label={t.close} onClick={onClose}>
          <Icon name="close" size={16} />
        </Button>
      </div>
      {r?.ignored && <Callout variant="info">{t.ignored(r.ignored_by)}</Callout>}
      {d && defs("a", d.defs_a)}
      {d && defs("b", d.defs_b)}
      {markable && (
        <Button size={32} onClick={() => setMarking(true)}>
          {t.mark}
        </Button>
      )}
      {marking && r && (
        <MarkLibraryDialog
          run={run}
          row={r.id}
          setting
          hint={t.markHint(r.kind, settingName(r))}
          onClose={() => setMarking(false)}
          onDone={() => {
            setMarking(false);
            setReload((n) => n + 1);
          }}
        />
      )}
    </aside>
  );
});
