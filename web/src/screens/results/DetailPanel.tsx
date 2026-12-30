import { forwardRef, useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type {
  ClassificationPatch,
  DeviceDetail,
  DevicePair,
  Origin,
  Param,
  RunSummary,
} from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { DeltaBadge, LinkButton, OutlineBadge } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { useResizable } from "../../components/Resize";
import { eng, signedPercent } from "../../lib/format";
import { strings } from "../../strings";
import { MarkExpectedDialog } from "./Waivers";
import { PairDialog } from "./PairDialog";
import styles from "./DevicesView.module.css";

interface DetailPanelProps {
  run: RunSummary;
  id: number;
  onClose: () => void;
  onSelect: (id: number) => void;
  onReclassify: (p: Partial<ClassificationPatch>) => void;
  /** Opens the Side-by-side source tab at a file:line of a side. */
  onSource: (side: "a" | "b", file: string, line: number) => void;
  /** Opens a net of a side in the Net mapping tab. */
  onNet: (side: "a" | "b", net: string) => void;
  /**
   * Pairs two devices by hand, or removes a manual pair (unpair), and
   * compares again (specs/ui/screens/devices.md#pairing-devices-by-hand).
   * Absent while a comparison runs.
   */
  onPair?: (pair: DevicePair | null, drop: DevicePair[]) => void;
}

/** Width bounds of the detail panel (px). */
export const panelBounds = { min: 300, max: 900, initial: 380 };

/** Detail panel of the selected pair (specs/ui/screens/devices.md#detail-panel). */
export const DetailPanel = forwardRef<HTMLElement, DetailPanelProps>(function DetailPanel(
  { run, id, onClose, onSelect, onReclassify, onSource, onNet, onPair },
  ref,
) {
  const t = strings.detail;
  const [d, setD] = useState<DeviceDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [marking, setMarking] = useState(false);
  const [pairing, setPairing] = useState(false);
  useEffect(() => {
    api.device(run.id, id).then(
      (x) => {
        setD(x);
        setError(null);
      },
      (e: unknown) => setError(errorMessage(e)),
    );
  }, [run.id, run.version, id]);

  const row = d?.row;
  const model = row?.a?.model || row?.b?.model || "";
  const differing = d?.params.filter((p) => !p.equal && !p.ignored && p.name !== "model") ?? [];
  const ignoreFor = (p: string) =>
    onReclassify({
      ignore_params_for: [
        ...run.options.ignore_params_for.filter((m) => m.model !== model),
        {
          model,
          params: [...(run.options.ignore_params_for.find((m) => m.model === model)?.params ?? []), p],
        },
      ],
    });

  const sized = useResizable("detail-panel", panelBounds, "--panel-width", "left", strings.common.resize);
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
          <span className={styles.overline}>{t.overline}</span>
          {row && (
            <span className={styles.pairNames}>
              <span className={styles.pathA}>{row.a?.path ?? "—"}</span>
              <span className={styles.faint}> ↔ </span>
              <span className={styles.pathB}>{row.b?.path ?? "—"}</span>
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
          <Callout
            variant={row.status === "identical" ? "info" : row.status === "mismatch" ? "info" : "warning"}
          >
            {!row.a || !row.b ? (
              <>
                {t.notFoundIn(row.a ? "B" : "A")}{" "}
                {d.closest && (
                  <>
                    {t.closest}{" "}
                    <LinkButton onClick={() => d.closest_id >= 0 && onSelect(d.closest_id)}>
                      <span className={styles.mono}>{d.closest}</span>
                    </LinkButton>
                  </>
                )}
                {row.group > 0 && <> {strings.devices.groupHint(row.group)}.</>}
              </>
            ) : (
              <>
                {d.explanation}
                {d.score > 0 && <span className={styles.faint}> ({t.score(d.score.toFixed(2))})</span>}
              </>
            )}
          </Callout>

          <section className={styles.panelSection}>
            <h3 className={styles.overline}>{t.source}</h3>
            <SourceLines
              side="A"
              origins={d.origins_a.slice(0, 4)}
              params={differing}
              which="a"
              onOpen={(f, l) => onSource("a", f, l)}
            />
            <SourceLines
              side="B"
              origins={d.origins_b.slice(0, 4)}
              params={differing}
              which="b"
              onOpen={(f, l) => onSource("b", f, l)}
            />
          </section>

          {d.terminals.length > 0 && (
            <section className={styles.panelSection}>
              <h3 className={styles.overline}>{t.terminals}</h3>
              <table className={styles.grid}>
                <thead>
                  <tr>
                    <th scope="col">{t.role}</th>
                    <th scope="col">A</th>
                    <th scope="col">B</th>
                  </tr>
                </thead>
                <tbody>
                  {d.terminals.map((x) => (
                    <tr key={x.role} className={x.paired ? undefined : styles.badRow}>
                      <td>{x.role}</td>
                      <td className={styles.pathA}>
                        {x.a ? <NetLink name={x.a} onClick={() => onNet("a", x.a)} /> : "—"}
                      </td>
                      <td className={styles.pathB}>
                        {x.b ? <NetLink name={x.b} onClick={() => onNet("b", x.b)} /> : "—"}{" "}
                        {x.auto_mapped && (
                          <OutlineBadge title={t.autoMappedHint}>{t.autoMapped}</OutlineBadge>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )}

          {d.params.length > 0 && (
            <section className={styles.panelSection}>
              <h3 className={styles.overline}>{t.params}</h3>
              <table className={styles.grid}>
                <thead>
                  <tr>
                    <th scope="col">{t.param}</th>
                    <th scope="col">A</th>
                    <th scope="col">B</th>
                    <th scope="col">{t.delta}</th>
                  </tr>
                </thead>
                <tbody>
                  {d.params.map((p) => (
                    <ParamRow key={p.name} p={p} />
                  ))}
                </tbody>
              </table>
            </section>
          )}

          {d.model_card && (
            <section className={styles.panelSection}>
              <h3 className={styles.overline}>{t.modelCard}</h3>
              <p className={d.model_card.reason ? styles.faint : undefined}>
                {d.model_card.reason
                  ? t.modelCardNotCompared(d.model_card.reason)
                  : t.modelCardChanged(d.model_card.card_a, d.model_card.card_b, d.model_card.summary)}
              </p>
            </section>
          )}

          {(d.origins_a.length > 1 || d.origins_b.length > 1) && (
            <section className={styles.panelSection}>
              <h3 className={styles.overline}>{t.merged}</h3>
              <ul className={styles.plain}>
                {[
                  ...d.origins_a.map((o) => ["A", o] as const),
                  ...d.origins_b.map((o) => ["B", o] as const),
                ].map(([s, o], i) =>
                  (s === "A" ? d.origins_a : d.origins_b).length > 1 ? (
                    <li key={i}>
                      <span className={s === "A" ? styles.pathA : styles.pathB}>
                        {s} {o.path}
                      </span>{" "}
                      <span className={styles.faint}>{o.location}</span>
                    </li>
                  ) : null,
                )}
              </ul>
            </section>
          )}

          <div className={styles.panelActions}>
            {differing[0] && model && (
              <Button size={32} onClick={() => ignoreFor(differing[0]!.name)}>
                {t.ignoreFor(differing[0].name, model)}
              </Button>
            )}
            {row && row.status !== "identical" && row.status !== "waived" && (
              <Button size={32} onClick={() => setMarking(true)}>
                {t.markExpected}
              </Button>
            )}
            {row.method === "manual" ? (
              <Button
                size={32}
                title={t.unpairHint}
                disabled={!onPair || !row.device_map}
                onClick={() => row.device_map && onPair?.(null, [row.device_map])}
              >
                {t.unpair}
              </Button>
            ) : (
              <Button size={32} disabled={!onPair} onClick={() => setPairing(true)}>
                {t.pairWith}
              </Button>
            )}
          </div>
          {d.waived_by.length > 0 && (
            <p className={styles.faint} role="status">
              {row?.status === "waived"
                ? t.markedBy(d.waived_by.join(", "))
                : t.partlyWaived(d.waived_by.join(", "))}
            </p>
          )}
          {pairing && onPair && (
            <PairDialog
              run={run.id}
              detail={d}
              onClose={() => setPairing(false)}
              onPair={(pair, drop) => {
                setPairing(false);
                onPair(pair, drop);
              }}
            />
          )}
          {marking && (
            <MarkExpectedDialog
              run={run.id}
              detail={d}
              params={d.row.changed}
              onClose={() => setMarking(false)}
              onDone={() => setMarking(false)}
            />
          )}
        </>
      )}
    </aside>
  );
});

function NetLink({ name, onClick }: { name: string; onClick: () => void }) {
  return (
    <LinkButton onClick={onClick} title={strings.results.netLink(name)}>
      <span className={styles.mono}>{name}</span>
    </LinkButton>
  );
}

function ParamRow({ p }: { p: Param }) {
  const t = strings.detail;
  const differs = !p.equal && !p.ignored;
  const show = (s: string, n: number | null) => (n !== null ? eng(n) : s || "—");
  return (
    <tr className={differs ? styles.diffRow : p.ignored ? styles.ignoredRow : undefined}>
      <td>
        {p.name}
        {p.ignored && <span className={styles.faint}> {t.ignored}</span>}
        {p.default && <span className={styles.faint}> {t.dflt}</span>}
      </td>
      <td>{show(p.a, p.a_num)}</td>
      <td>{show(p.b, p.b_num)}</td>
      <td>
        {differs && p.delta !== null && !p.new && <DeltaBadge delta={p.delta} />}
        {differs && p.new && p.delta !== null && <DeltaBadge text={`+${eng(p.delta)} (new)`} />}
        {!differs && p.delta !== null && p.delta !== 0 && (
          <span className={styles.faint}>{signedPercent(p.delta)}</span>
        )}
      </td>
    </tr>
  );
}

/** Source lines as written, differing values highlighted, with file:line. */
function SourceLines({
  side,
  origins,
  params,
  which,
  onOpen,
}: {
  side: string;
  origins: Origin[];
  params: Param[];
  which: "a" | "b";
  onOpen: (file: string, line: number) => void;
}) {
  if (origins.length === 0) return null;
  const names = params.map((p) => p.name).filter((n) => /^[a-z0-9_]+$/i.test(n));
  const re = names.length ? new RegExp(`\\b(${names.join("|")})\\s*=\\s*[^\\s)]+`, "gi") : null;
  return (
    <div className={styles.source}>
      {origins.map((o, i) => (
        <div key={i} className={styles.sourceLine}>
          <span className={`${styles.sideLabel} ${which === "a" ? styles.pathA : styles.pathB}`}>{side}</span>
          <code className={styles.code}>{highlight(o.text || strings.detail.noSourceText, re)}</code>
          {o.file ? (
            <LinkButton onClick={() => onOpen(o.file, o.line)} title={strings.results.sourceLink}>
              <span className={styles.loc}>{o.location}</span>
            </LinkButton>
          ) : (
            <span className={styles.loc}>{o.location}</span>
          )}
        </div>
      ))}
    </div>
  );
}

function highlight(text: string, re: RegExp | null) {
  if (!re) return text;
  const out: (string | JSX.Element)[] = [];
  let last = 0;
  for (const m of text.matchAll(re)) {
    const i = m.index ?? 0;
    out.push(text.slice(last, i));
    out.push(
      <mark key={i} className={styles.mark}>
        {m[0]}
      </mark>,
    );
    last = i + m[0].length;
  }
  out.push(text.slice(last));
  return out;
}
