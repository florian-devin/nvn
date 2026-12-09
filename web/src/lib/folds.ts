/**
 * Folded line ranges of the side-by-side source (specs/ui/screens/source.md):
 * each fold shows as one row in place of its lines. Rows and lines are
 * numbered from 1.
 */
export interface Fold {
  from: number;
  to: number;
  cell: string;
  /** Number of definitions folded together (cell names the first and last). */
  cells?: number;
}

export type Row = { line: number; fold?: undefined } | { line?: undefined; fold: Fold };

export class LineMap {
  private readonly folds: Fold[];
  /** Row of each fold. */
  private readonly rowOf: number[];
  /** Lines hidden by the folds before each fold (and after the last). */
  private readonly hiddenBefore: number[];

  /** folds may be unsorted; overlapping or empty ones are dropped. */
  constructor(folds: Fold[]) {
    const sorted = [...folds].filter((f) => f.from >= 1 && f.to >= f.from).sort((a, b) => a.from - b.from);
    this.folds = [];
    for (const f of sorted) {
      const prev = this.folds[this.folds.length - 1];
      if (!prev || f.from > prev.to) this.folds.push(f);
    }
    this.rowOf = [];
    this.hiddenBefore = [0];
    let hidden = 0;
    for (const f of this.folds) {
      this.rowOf.push(f.from - hidden);
      hidden += f.to - f.from;
      this.hiddenBefore.push(hidden);
    }
  }

  /** Number of rows for a file of `total` lines. */
  rows(total: number): number {
    let hidden = 0;
    for (const f of this.folds) {
      if (f.to > total) break;
      hidden += f.to - f.from;
    }
    return total - hidden;
  }

  /** The row that shows a line: its fold's row when it is folded. */
  row(line: number): number {
    let lo = 0;
    let hi = this.folds.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (this.folds[mid]!.from <= line) lo = mid + 1;
      else hi = mid;
    }
    if (lo === 0) return line;
    const f = this.folds[lo - 1]!;
    if (line <= f.to) return this.rowOf[lo - 1]!;
    return line - this.hiddenBefore[lo]!;
  }

  /** What a row shows: a line, or a fold. */
  at(row: number): Row {
    let lo = 0;
    let hi = this.folds.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (this.rowOf[mid]! <= row) lo = mid + 1;
      else hi = mid;
    }
    if (lo === 0) return { line: row };
    if (this.rowOf[lo - 1] === row) return { fold: this.folds[lo - 1]! };
    return { line: row + this.hiddenBefore[lo]! };
  }
}
