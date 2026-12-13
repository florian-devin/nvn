import { useId } from "react";
import type { LibraryBox, LibraryCoverage } from "../../api/types.gen";
import { eng } from "../../lib/format";
import { strings } from "../../strings";
import styles from "./Library.module.css";

const W = 260;
const H = 180;
const pad = 28;

/**
 * Sketch of the bins of a family in the plane of its first two range
 * dimensions: the areas covered by one side only are hatched, so that
 * they do not rely on colour alone (REQ-UI-003).
 */
export function CoverageSketch({
  coverage: c,
  onBin,
}: {
  coverage: LibraryCoverage;
  onBin?: (row: number) => void;
}) {
  const id = useId().replace(/:/g, "");
  const boxes = [...c.bins.map((b) => b.box), ...c.only_a_boxes, ...c.only_b_boxes];
  if (boxes.length === 0 || c.dims.length < 2) return null;
  // Open upper bounds are drawn a little past the largest finite bound.
  const axis = (d: number) => {
    const vals = boxes
      .flatMap((b) => [b.lo[d] ?? 0, b.hi_open[d] ? NaN : (b.hi[d] ?? 0)])
      .filter(Number.isFinite);
    let lo = Math.min(...vals);
    let hi = Math.max(...vals);
    const log = lo > 0 && hi / lo > 20;
    if (hi <= lo) hi = lo + 1;
    if (log) {
      lo = Math.log10(lo);
      hi = Math.log10(hi);
    }
    const span = hi - lo;
    const top = hi + span * 0.15;
    const f = (v: number, open: boolean) => {
      if (open || !Number.isFinite(v)) return 1;
      const x = log ? Math.log10(Math.max(v, 1e-300)) : v;
      return Math.min(1, Math.max(0, (x - lo) / (top - lo)));
    };
    return f;
  };
  const fx = axis(0);
  const fy = axis(1);
  const rect = (b: LibraryBox) => {
    const x0 = pad + fx(b.lo[0] ?? 0, false) * (W - pad - 4);
    const x1 = pad + fx(b.hi[0] ?? 0, !!b.hi_open[0]) * (W - pad - 4);
    const y0 = H - pad - fy(b.lo[1] ?? 0, false) * (H - pad - 4);
    const y1 = H - pad - fy(b.hi[1] ?? 0, !!b.hi_open[1]) * (H - pad - 4);
    return { x: x0, y: y1, width: Math.max(1, x1 - x0), height: Math.max(1, y0 - y1) };
  };
  const t = strings.library.detail;
  const title = (b: LibraryBox) =>
    c.dims
      .slice(0, 2)
      .map((d, i) => `${d} [${eng(b.lo[i] ?? 0)}, ${b.hi_open[i] ? "∞" : eng(b.hi[i] ?? 0)})`)
      .join(" × ");
  return (
    <figure className={styles.sketch}>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={t.coverageLegend}>
        <defs>
          <pattern
            id={`ha${id}`}
            width="6"
            height="6"
            patternUnits="userSpaceOnUse"
            patternTransform="rotate(45)"
          >
            <line x1="0" y1="0" x2="0" y2="6" className={styles.hatchA} />
          </pattern>
          <pattern
            id={`hb${id}`}
            width="6"
            height="6"
            patternUnits="userSpaceOnUse"
            patternTransform="rotate(-45)"
          >
            <line x1="0" y1="0" x2="0" y2="6" className={styles.hatchB} />
          </pattern>
        </defs>
        <line x1={pad} y1={H - pad} x2={W - 4} y2={H - pad} className={styles.axis} />
        <line x1={pad} y1={4} x2={pad} y2={H - pad} className={styles.axis} />
        <text x={W - 4} y={H - 8} textAnchor="end" className={styles.axisLabel}>
          {c.dims[0]}
        </text>
        <text x={4} y={12} className={styles.axisLabel}>
          {c.dims[1]}
        </text>
        {c.bins.map((b, i) => (
          <rect
            key={`b${i}`}
            {...rect(b.box)}
            className={`${styles.bin} ${styles[`bin-${b.status}`] ?? ""}`}
            onClick={onBin && b.row >= 0 ? () => onBin(b.row) : undefined}
          >
            <title>{`${b.name_a || "—"} ↔ ${b.name_b || "—"} · ${title(b.box)}`}</title>
          </rect>
        ))}
        {c.only_a_boxes.map((b, i) => (
          <rect key={`a${i}`} {...rect(b)} fill={`url(#ha${id})`} className={styles.onlyA}>
            <title>{`${t.onlyIn("A")} · ${title(b)}`}</title>
          </rect>
        ))}
        {c.only_b_boxes.map((b, i) => (
          <rect key={`o${i}`} {...rect(b)} fill={`url(#hb${id})`} className={styles.onlyB}>
            <title>{`${t.onlyIn("B")} · ${title(b)}`}</title>
          </rect>
        ))}
      </svg>
      <figcaption className={styles.caption}>{t.coverageLegend}</figcaption>
    </figure>
  );
}
