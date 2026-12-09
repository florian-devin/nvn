import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type RefObject,
} from "react";
import { api, errorMessage, type SideLetter } from "../../api/client";
import type { DeviceDetail, RunFile } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { ResizeHandle, useStoredSize } from "../../components/Resize";
import { SideBadge } from "../../components/SideBadge";
import { LineMap, type Fold } from "../../lib/folds";
import { count } from "../../lib/format";
import { highlightLine, isContinuation, type SpanKind } from "../../lib/highlight";
import { parseSort, type ViewState } from "../../lib/nav";
import { strings } from "../../strings";
import devStyles from "./DevicesView.module.css";
import type { ViewProps } from "./viewProps";
import styles from "./Views.module.css";

const lineHeight = 18;
const block = 200;
const overscan = 40;

const kindClass: Record<SpanKind, string | undefined> = {
  comment: styles.tkComment,
  keyword: styles.tkKeyword,
  element: styles.tkElement,
  param: styles.tkParam,
  number: styles.tkNumber,
  string: styles.tkString,
  plain: undefined,
};

interface Target {
  file: string;
  line: number;
}

interface SourceViewProps extends ViewProps {
  /** View state of the Devices tab: Previous / Next difference follow it. */
  devices: ViewState;
}

/** Side-by-side source tab (specs/ui/screens/source.md). */
export function SourceView({ run, view, onView, devices, onError }: SourceViewProps) {
  const t = strings.source;
  const sel = view.sel ? Number(view.sel) : null;
  const origin = Math.max(0, Number(view.o ?? "0") || 0);
  const [loaded, setLoaded] = useState<{ id: number; d: DeviceDetail } | null>(null);
  const detail = loaded && loaded.id === sel ? loaded.d : null;
  const [sync, setSync] = useState(false);
  // Fold the definitions the top cell does not reach.
  const [usedOnly, setUsedOnly] = useState(true);
  const paneA = useRef<HTMLDivElement>(null);
  const paneB = useRef<HTMLDivElement>(null);
  // Share of the width given to side A, in percent, set with the splitter.
  const panes = useRef<HTMLDivElement>(null);
  const [split, setSplit] = useStoredSize("source-split", splitBounds);

  useEffect(() => {
    if (sel === null) return;
    api.device(run.id, sel).then(
      (d) => setLoaded({ id: sel, d }),
      (e: unknown) => onError(errorMessage(e)),
    );
  }, [run.id, run.version, sel, onError]);

  // The target of each pane: the file:line given in the view, else the
  // origin of the selected pair, else the entry file.
  const target = (side: SideLetter): Target | null => {
    const f = view[`f${side}`];
    if (f) return { file: f, line: Number(view[`l${side}`] ?? "1") || 1 };
    const origins = side === "a" ? detail?.origins_a : detail?.origins_b;
    const o = origins?.[Math.min(origin, (origins?.length ?? 1) - 1)];
    if (o && o.file) return { file: o.file, line: o.line };
    const files = side === "a" ? run.a.files : run.b.files;
    const entry = files.find((x) => x.entry) ?? files[0];
    return entry ? { file: entry.path, line: 0 } : null;
  };
  const ta = target("a");
  const tb = target("b");
  const origins = Math.max(detail?.origins_a.length ?? 0, detail?.origins_b.length ?? 0);
  const differing = useMemo(
    () => detail?.params.filter((p) => !p.equal && !p.ignored && p.name !== "model").map((p) => p.name) ?? [],
    [detail],
  );

  // Previous / Next difference follow the Devices tab's query and sort.
  // The server lists differences only (an explicit status clause gets
  // -status:identical); pages are read until the selected row and its
  // neighbour are found, wrapping at both ends.
  const step = async (d: number) => {
    const sort = parseSort(devices.sort, ["status", "type", "instance", "delta"] as const, {
      key: "status",
      desc: false,
    });
    const q0 = (devices.q ?? "").trim();
    const q = /(^|[\s(!-])status\s*[:=]/i.test(q0) ? `(${q0}) -status:identical` : q0;
    const limit = 1000;
    try {
      let first: number | undefined;
      let prev: number | undefined;
      let found = false;
      for (let offset = 0; ; offset += limit) {
        const page = await api.devices(run.id, {
          q,
          sort: sort.key,
          desc: sort.desc,
          offset,
          limit,
          facets: [],
        });
        for (const r of page.rows) {
          if (first === undefined) first = r.id;
          if (found && d > 0) {
            onView({ sel: String(r.id) });
            return;
          }
          if (r.id === sel) {
            found = true;
            if (d < 0 && prev !== undefined) {
              onView({ sel: String(prev) });
              return;
            }
          }
          prev = r.id;
        }
        if (page.rows.length === 0 || offset + limit >= page.total) break;
      }
      // Wrap around: past the end to the first, before the start to the last.
      const next = d > 0 ? first : prev;
      if (next !== undefined) onView({ sel: String(next) });
    } catch (e) {
      onError(errorMessage(e));
    }
  };

  // Sync scroll moves the other pane by the same amount. The scroll event
  // that this causes in the other pane is not passed back (it would bounce
  // between the panes until both reach the end); the mark is cleared on
  // the next frame in case no event comes (the pane was at its end).
  const syncing = useRef<HTMLDivElement | null>(null);
  const onScroll = useCallback(
    (from: RefObject<HTMLDivElement>, delta: number) => {
      if (!sync || delta === 0) return;
      if (syncing.current && syncing.current === from.current) {
        syncing.current = null;
        return;
      }
      const other = from === paneA ? paneB.current : paneA.current;
      if (!other) return;
      syncing.current = other;
      other.scrollTop += delta;
      requestAnimationFrame(() => {
        if (syncing.current === other) syncing.current = null;
      });
    },
    [sync],
  );

  const row = detail?.row;
  return (
    <div className={styles.view}>
      <div className={styles.sourceBar}>
        <span className={devStyles.overline}>{t.pair}</span>
        {row ? (
          <span className={devStyles.pairNames}>
            <span className={devStyles.pathA}>{row.a?.path ?? "—"}</span>
            <span className={devStyles.faint}> ↔ </span>
            <span className={devStyles.pathB}>{row.b?.path ?? "—"}</span>
          </span>
        ) : (
          <span className={styles.sub}>{t.none}</span>
        )}
        {origins > 1 && (
          <span className={styles.toolbar}>
            <Button
              size={32}
              variant="ghost"
              disabled={origin === 0}
              onClick={() => onView({ ...view, o: String(origin - 1), fa: "", fb: "" })}
            >
              ‹
            </Button>
            <span className={styles.sub}>{t.origin(origin + 1, origins)}</span>
            <Button
              size={32}
              variant="ghost"
              disabled={origin >= origins - 1}
              onClick={() => onView({ ...view, o: String(origin + 1), fa: "", fb: "" })}
            >
              ›
            </Button>
          </span>
        )}
        <span className={devStyles.spacer} />
        <Button size={32} onClick={() => void step(-1)}>
          {t.previous}
        </Button>
        <Button size={32} onClick={() => void step(1)}>
          {t.next}
        </Button>
        <label className={styles.check}>
          <input type="checkbox" checked={sync} onChange={() => setSync(!sync)} />
          {t.sync}
        </label>
        <label className={styles.check} title={t.usedOnlyHint}>
          <input type="checkbox" checked={usedOnly} onChange={() => setUsedOnly(!usedOnly)} />
          {t.usedOnly}
        </label>
      </div>
      <div
        ref={panes}
        className={`${styles.panes} ${styles.split}`}
        style={{ "--split": `${split}%` } as CSSProperties}
      >
        <CodePane
          side="a"
          paneRef={paneA}
          files={run.a.files}
          target={ta}
          highlight={!!view.fa || !!detail}
          usedOnly={usedOnly}
          marks={differing}
          onFile={(f) => onView({ ...view, fa: f, la: "1" })}
          onScroll={(d) => onScroll(paneA, d)}
          onError={onError}
        />
        <div className={styles.splitter}>
          <ResizeHandle
            label={strings.common.resize}
            side="right"
            value={split}
            bounds={splitBounds}
            onChange={setSplit}
            unit={() => (panes.current?.clientWidth ?? 1000) / 100}
          />
        </div>
        <CodePane
          side="b"
          paneRef={paneB}
          files={run.b.files}
          target={tb}
          highlight={!!view.fb || !!detail}
          usedOnly={usedOnly}
          marks={differing}
          onFile={(f) => onView({ ...view, fb: f, lb: "1" })}
          onScroll={(d) => onScroll(paneB, d)}
          onError={onError}
        />
      </div>
    </div>
  );
}

/** Bounds of the share of side A in the side-by-side source (percent). */
const splitBounds = { min: 15, max: 85, initial: 50 };

function CodePane({
  side,
  paneRef,
  files,
  target,
  highlight,
  usedOnly,
  marks,
  onFile,
  onScroll,
  onError,
}: {
  side: SideLetter;
  paneRef: RefObject<HTMLDivElement>;
  files: RunFile[];
  target: Target | null;
  /** Highlight the target statement (a selected pair). */
  highlight: boolean;
  /** Fold the definitions the top cell does not reach. */
  usedOnly: boolean;
  /** Parameter names whose values are highlighted as differing. */
  marks: string[];
  onFile: (f: string) => void;
  onScroll: (delta: number) => void;
  onError: (m: string) => void;
}) {
  const t = strings.source;
  const letter = side.toUpperCase() as "A" | "B";
  const file = files.find((f) => f.path === target?.file) ?? null;
  const path = file?.path ?? target?.file ?? "";
  const [blocks, setBlocks] = useState<Map<number, string[]>>(new Map());
  const [total, setTotal] = useState(file?.lines ?? 0);
  const [view, setView] = useState({ top: 0, height: 600 });
  const [found, setFound] = useState<number | null>(null);
  const [findText, setFindText] = useState("");
  const [findMsg, setFindMsg] = useState("");
  const [goTo, setGoTo] = useState("");
  const pending = useRef(new Set<number>());
  const lastTop = useRef(0);
  const findRef = useRef<HTMLInputElement>(null);
  const dialect = file?.dialect ?? "";

  // A new file starts empty.
  // Folds opened by a click, by their first line.
  const [opened, setOpened] = useState<Set<number>>(new Set());
  const [seenPath, setSeenPath] = useState(path);
  if (seenPath !== path) {
    setSeenPath(path);
    setBlocks(new Map());
    setTotal(file?.lines ?? 0);
    setFound(null);
    setOpened(new Set());
  }

  // Unused definitions fold into one row each, except the ones holding
  // the selected statement or the last match of Find.
  const targetLine = target?.line ?? 0;
  const targetFile = target?.file ?? "";
  const onTarget = targetFile === path;
  const keep = (f: Fold) =>
    !opened.has(f.from) &&
    !(onTarget && targetLine >= f.from && targetLine <= f.to) &&
    !(found !== null && found >= f.from && found <= f.to);
  const map = new LineMap(usedOnly ? (file?.unused ?? []).filter(keep) : []);
  useEffect(() => {
    pending.current.clear();
  }, [path]);

  // Go to line and Find open the fold that holds the line, then scroll
  // once the fold is open (the row comes from the next render's map).
  const [scrollReq, setScrollReq] = useState<{ line: number; seq: number } | null>(null);
  const scrollTo = (line: number) => {
    if (line < 1) return;
    const f = (file?.unused ?? []).find((x) => line >= x.from && line <= x.to);
    if (f) setOpened((cur) => new Set(cur).add(f.from));
    setScrollReq((cur) => ({ line, seq: (cur?.seq ?? 0) + 1 }));
  };
  const reqRow = scrollReq ? map.row(scrollReq.line) : 0;
  useEffect(() => {
    const el = paneRef.current;
    if (!el || reqRow < 1) return;
    el.scrollTop = Math.max(0, (reqRow - 1) * lineHeight - el.clientHeight / 3);
  }, [scrollReq, reqRow, paneRef]);

  // Scrolling fires the scroll event, which updates the visible range.
  const targetRow = targetLine > 0 ? map.row(targetLine) : 0;
  useEffect(() => {
    const el = paneRef.current;
    if (!el) return;
    el.scrollTop = targetRow > 0 ? Math.max(0, (targetRow - 1) * lineHeight - el.clientHeight / 3) : 0;
  }, [targetFile, targetLine, targetRow, paneRef]);

  // Fetch the blocks of lines around the visible rows (REQ-UI-010).
  const first = Math.max(1, Math.floor(view.top / lineHeight) + 1 - overscan);
  const last = Math.floor((view.top + view.height) / lineHeight) + 1 + overscan;
  const rows = total > 0 ? map.rows(total) : 0;
  const lastRow = rows > 0 ? Math.min(last, rows) : last;
  // Blocks of the lines shown, and of the lines after a statement start
  // (its continuations); a fold reads nothing.
  const wanted = new Set<number>();
  for (let r = first; r <= lastRow; r++) {
    const line = map.at(r).line;
    if (line !== undefined) wanted.add(Math.floor((line - 1) / block));
  }
  const wantedKey = [...wanted].join(",");
  useEffect(() => {
    if (!path) return;
    for (const b of wantedKey ? wantedKey.split(",").map(Number) : []) {
      if (blocks.has(b) || pending.current.has(b)) continue;
      if (total > 0 && b * block >= total) break;
      pending.current.add(b);
      const from = b * block + 1;
      api.source(side, path, from, from + block - 1).then(
        (r) => {
          pending.current.delete(b);
          setBlocks((cur) => new Map(cur).set(b, r.lines));
          if (r.total > 0) setTotal(r.total);
          else if (r.lines.length < block) setTotal((cur) => Math.max(cur, from - 1 + r.lines.length));
        },
        (e: unknown) => {
          pending.current.delete(b);
          onError(errorMessage(e));
        },
      );
    }
  }, [path, wantedKey, blocks, total, side, onError]);

  const lineAt = (n: number): string | undefined =>
    blocks.get(Math.floor((n - 1) / block))?.[(n - 1) % block];

  // The highlighted statement: the target line and its continuations.
  const hl = new Set<number>();
  if (highlight && target && target.line > 0) {
    hl.add(target.line);
    for (let n = target.line + 1; ; n++) {
      const l = lineAt(n);
      if (l === undefined || !isContinuation(l, lineAt(n - 1), dialect)) break;
      hl.add(n);
    }
  }
  // Only plain parameter names make a pattern; with none, nothing is
  // marked (an empty alternation would mark every assignment).
  const markNames = marks.filter((m) => /^[a-z0-9_]+$/i.test(m));
  const markRe = markNames.length ? new RegExp(`\\b(${markNames.join("|")})\\s*=\\s*[^\\s)]+`, "gi") : null;

  const find = async () => {
    if (!findText || !path) return;
    const top = map.at(Math.floor(view.top / lineHeight) + 1);
    const from = found !== null ? found + 1 : (top.line ?? top.fold?.from ?? 1);
    try {
      const r = await api.find(side, path, findText, from);
      if (r.line === 0) {
        setFindMsg(t.notFound);
        return;
      }
      setFindMsg(r.wrapped ? t.wrapped : "");
      setFound(r.line);
      scrollTo(r.line);
    } catch (e) {
      onError(errorMessage(e));
    }
  };

  const onKey = (e: KeyboardEvent) => {
    if (e.key === "f" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      findRef.current?.focus();
    }
  };

  const lines = [];
  for (let r = first; r <= lastRow; r++) {
    const at = map.at(r);
    if (at.fold) {
      const f = at.fold;
      lines.push(
        <button
          type="button"
          key={`fold${f.from}`}
          className={`${styles.codeLine} ${styles.fold}`}
          style={{ top: (r - 1) * lineHeight }}
          title={t.unfold}
          onClick={() => setOpened((cur) => new Set(cur).add(f.from))}
        >
          <span className={styles.lineNo}>{f.from}</span>
          <span className={styles.lineText}>{t.folded(f.cell, f.cells ?? 1, count(f.to - f.from + 1))}</span>
        </button>,
      );
      continue;
    }
    const n = at.line;
    const text = lineAt(n);
    if (text === undefined && total === 0) break;
    const cls = [styles.codeLine, hl.has(n) ? styles.hl : "", found === n ? styles.found : ""].join(" ");
    lines.push(
      <div key={n} className={cls} style={{ top: (r - 1) * lineHeight }}>
        <span className={styles.lineNo}>{n}</span>
        <span className={styles.lineText}>
          {text === undefined ? "" : renderLine(text, dialect, hl.has(n) ? markRe : null)}
        </span>
      </div>,
    );
  }

  return (
    <section className={styles.pane} aria-label={t.file(letter)} onKeyDown={onKey}>
      <div className={styles.paneHead}>
        <SideBadge side={letter} small />
        <select
          className={styles.select}
          aria-label={t.file(letter)}
          value={path}
          onChange={(e) => onFile(e.target.value)}
        >
          {files.length === 0 && <option value="">{t.noFile}</option>}
          {files.map((f) => (
            <option key={f.path} value={f.path} title={f.path}>
              {f.name} · {f.dialect}
            </option>
          ))}
        </select>
        <input
          className={styles.small}
          aria-label={t.goTo}
          placeholder={t.goTo}
          inputMode="numeric"
          value={goTo}
          onChange={(e) => setGoTo(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") scrollTo(Number(goTo) || 1);
          }}
        />
        <input
          ref={findRef}
          className={`${styles.small} ${styles.findInput}`}
          aria-label={t.find}
          placeholder={t.find}
          value={findText}
          onChange={(e) => {
            setFindText(e.target.value);
            setFindMsg("");
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") void find();
          }}
        />
        <Button size={32} variant="ghost" onClick={() => void find()} disabled={!findText}>
          {t.findNext}
        </Button>
        {findMsg && <span className={styles.sub}>{findMsg}</span>}
        {total > 0 && <span className={styles.sub}>{t.lines(count(total))}</span>}
      </div>
      <div
        ref={paneRef}
        className={styles.code}
        tabIndex={0}
        onScroll={(e) => {
          const el = e.currentTarget;
          onScroll(el.scrollTop - lastTop.current);
          lastTop.current = el.scrollTop;
          setView({ top: el.scrollTop, height: el.clientHeight });
        }}
      >
        <div style={{ height: Math.max(rows, lines.length) * lineHeight, position: "relative" }}>{lines}</div>
      </div>
    </section>
  );
}

function renderLine(text: string, dialect: string, marks: RegExp | null) {
  const spans = highlightLine(text, dialect);
  if (!marks) {
    return spans.map((s, i) => (
      <span key={i} className={kindClass[s.kind]}>
        {s.text}
      </span>
    ));
  }
  // Differing parameter assignments get the mismatch highlight.
  const ranges: [number, number][] = [];
  for (const m of text.matchAll(marks)) ranges.push([m.index ?? 0, (m.index ?? 0) + m[0].length]);
  const out: JSX.Element[] = [];
  let pos = 0;
  spans.forEach((s, i) => {
    const start = pos;
    pos += s.text.length;
    const inMark = ranges.some(([a, b]) => start >= a && pos <= b);
    out.push(
      <span key={i} className={[kindClass[s.kind], inMark ? styles.tkMark : ""].join(" ")}>
        {s.text}
      </span>,
    );
  });
  return out;
}
