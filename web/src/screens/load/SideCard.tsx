import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { api, errorMessage, type SideLetter } from "../../api/client";
import type { Job, Side, SideSections } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { DialectBadge, JobProgress, LinkButton } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { SideBadge } from "../../components/SideBadge";
import { useInWindow } from "../../lib/client";
import { bytes, count, plural, relativeTime } from "../../lib/format";
import { strings } from "../../strings";
import { droppedFiles } from "./drop";
import { DiagnosticsDrawer, FileBrowserDialog, IncludeDrawer } from "./dialogs";
import { ParametersBox } from "./ParametersBox";
import { SideDevicesDrawer } from "./SideDevices";
import styles from "./LoadScreen.module.css";

interface SideCardProps {
  letter: SideLetter;
  role: string;
  side: Side;
  job?: Job;
  onUpload: (files: { file: File; path: string }[]) => void;
  onPaste: () => void;
  onError: (m: string) => void;
  onSwap?: () => void;
  /** The sections of the side in library mode. */
  sections?: SideSections;
}

/** Netlist A/B card: empty, loading, loaded and error states. */
export function SideCard({
  letter,
  role,
  side,
  job,
  onUpload,
  onPaste,
  onError,
  onSwap,
  sections,
}: SideCardProps) {
  const t = strings.load;
  const L = letter.toUpperCase();
  const [replacing, setReplacing] = useState(false);
  const [drawer, setDrawer] = useState<"includes" | "diagnostics" | "devices" | null>(null);
  const loading = side.state === "loading" || side.state === "pending";
  const showPicker = side.state === "empty" || (replacing && !loading);

  const [prevState, setPrevState] = useState(side.state);
  if (prevState !== side.state) {
    setPrevState(side.state);
    if (side.state === "loading") setReplacing(false);
  }

  const patch = (p: Parameters<typeof api.patchSide>[1]) =>
    api.patchSide(letter, p).catch((e: unknown) => onError(errorMessage(e)));

  return (
    <section className={styles.card} aria-label={`${L} · ${role}`}>
      <header className={styles.cardHead}>
        <SideBadge side={L as "A" | "B"} />
        <h2 className={styles.role}>{role}</h2>
        <span className={styles.spacer} />
        {side.state === "loaded" && !replacing && (
          <Button size={32} onClick={() => setReplacing(true)}>
            {t.replace}
          </Button>
        )}
        {onSwap && (
          <Button
            variant="icon"
            size={32}
            aria-label={t.swap}
            title={t.swap}
            onClick={onSwap}
            disabled={loading}
          >
            <Icon name="swap" size={16} />
          </Button>
        )}
      </header>

      {loading && (
        <>
          <FileRow name={side.paths[0] ?? ""} meta={t.loadingEntry} />
          {job && <JobProgress job={job} compact onCancel={() => void api.cancel(job.id)} />}
        </>
      )}

      {side.state === "error" && side.error && !replacing && (
        <Callout variant="danger" role="alert">
          <strong>{t.errorTitle(L)}</strong>
          <div className={styles.mono}>{side.error.message}</div>
          <div className={styles.calloutActions}>
            <LinkButton onClick={() => setReplacing(true)}>{t.replace}</LinkButton>
          </div>
        </Callout>
      )}

      {showPicker && (
        <Picker letter={letter} side={side} onUpload={onUpload} onPaste={onPaste} onError={onError} />
      )}

      {side.state === "loaded" && side.summary && !replacing && (
        <Loaded letter={L} side={side} sections={sections} onDrawer={setDrawer} onPatch={patch} />
      )}

      {drawer === "includes" && (
        <IncludeDrawer letter={letter} side={side} onClose={() => setDrawer(null)} onError={onError} />
      )}
      {drawer === "diagnostics" && <DiagnosticsDrawer letter={letter} onClose={() => setDrawer(null)} />}
      {drawer === "devices" && (
        <SideDevicesDrawer letter={letter} generation={side.generation} onClose={() => setDrawer(null)} />
      )}
    </section>
  );
}

function FileRow({
  name,
  meta,
  badge,
  title,
}: {
  name: string;
  meta: string;
  badge?: ReactNode;
  title?: string;
}) {
  const base = name.split("/").filter(Boolean).pop() ?? name;
  return (
    <div className={styles.fileRow}>
      <Icon name="file" size={18} />
      <div className={styles.fileText}>
        <span className={styles.fileName} title={title ?? name}>
          {base}
        </span>
        <span className={styles.fileMeta}>{meta}</span>
      </div>
      {badge}
    </div>
  );
}

function Picker({
  letter,
  side,
  onUpload,
  onPaste,
  onError,
}: {
  letter: SideLetter;
  side: Side;
  onUpload: (f: { file: File; path: string }[]) => void;
  onPaste: () => void;
  onError: (m: string) => void;
}) {
  const t = strings.load;
  const [over, setOver] = useState(false);
  const [browse, setBrowse] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  // The embedded window has no file chooser and no drop from outside the
  // page: the path field and the file browser choose the input (REQ-UI-023).
  const inWindow = useInWindow();
  return (
    <>
      {!inWindow && (
        <div
          className={`${styles.dropZone} ${over ? styles.over : ""}`}
          onDragOver={(e) => {
            e.preventDefault();
            e.stopPropagation();
            setOver(true);
          }}
          onDragLeave={() => setOver(false)}
          onDrop={async (e) => {
            e.preventDefault();
            e.stopPropagation();
            setOver(false);
            const files = await droppedFiles(e.dataTransfer);
            if (files.length) onUpload(files);
          }}
        >
          <Icon name="upload" size={20} />
          <button type="button" className={styles.inlineLink} onClick={() => fileInput.current?.click()}>
            {t.dropHere}
          </button>
          <input
            ref={fileInput}
            type="file"
            multiple
            hidden
            onChange={(e) => {
              const fs = Array.from(e.target.files ?? []).map((f) => ({ file: f, path: f.name }));
              if (fs.length) onUpload(fs);
            }}
          />
        </div>
      )}
      <PathField letter={letter} initial={side.paths[0] ?? ""} onBrowse={() => setBrowse(true)} />
      <LinkButton onClick={onPaste}>{t.pasteLink}</LinkButton>
      {browse && (
        <FileBrowserDialog
          letter={letter}
          start={side.paths[0] ?? ""}
          onClose={() => setBrowse(false)}
          onChoose={(p) => {
            setBrowse(false);
            api
              .load(letter, { paths: [p], dialect: "", top: "", include_paths: [], recursive: false })
              .catch((e: unknown) => onError(errorMessage(e)));
          }}
        />
      )}
    </>
  );
}

/** Path input with server-side completion and a Browse… button (REQ-IN-002). */
function PathField({
  letter,
  initial,
  onBrowse,
}: {
  letter: SideLetter;
  initial: string;
  onBrowse: () => void;
}) {
  const t = strings.load;
  const [path, setPath] = useState(initial);
  const [completions, setCompletions] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const listId = useId();
  useEffect(() => {
    if (!path) return;
    const timer = setTimeout(() => {
      api.fsComplete(path).then(
        (c) => setCompletions(c.completions),
        () => setCompletions([]),
      );
    }, 150);
    return () => clearTimeout(timer);
  }, [path]);
  const submit = async () => {
    if (!path.trim()) return;
    try {
      setError(null);
      await api.load(letter, {
        paths: [path.trim()],
        dialect: "",
        top: "",
        include_paths: [],
        recursive: false,
      });
    } catch (e) {
      setError(errorMessage(e));
    }
  };
  return (
    <div className={styles.pathField}>
      <div className={styles.pathRow}>
        <input
          className={styles.pathInput}
          aria-label={t.pathLabel(letter.toUpperCase())}
          placeholder={t.pathPlaceholder}
          value={path}
          list={listId}
          spellCheck={false}
          onChange={(e) => setPath(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && void submit()}
          aria-invalid={!!error}
        />
        <datalist id={listId}>
          {completions.map((c) => (
            <option key={c} value={c} />
          ))}
        </datalist>
        <Button size={40} onClick={() => void submit()} disabled={!path.trim()}>
          {t.load}
        </Button>
        <Button size={40} onClick={onBrowse}>
          <Icon name="folder" size={16} />
          {t.browse}
        </Button>
      </div>
      {error && (
        <p className={styles.fieldError} role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

function Loaded({
  letter: L,
  side,
  sections,
  onDrawer,
  onPatch,
}: {
  letter: string;
  side: Side;
  sections?: SideSections;
  onDrawer: (d: "includes" | "diagnostics" | "devices") => void;
  onPatch: (p: Parameters<typeof api.patchSide>[1]) => void;
}) {
  const t = strings.load;
  const s = side.summary!;
  const [entries, setEntries] = useState<string[]>(s.entry_files);
  const [prevEntries, setPrevEntries] = useState(s.entry_files);
  if (prevEntries !== s.entry_files) {
    setPrevEntries(s.entry_files);
    setEntries(s.entry_files);
  }
  const tl = strings.library.load;
  const stats: [string, string][] = sections
    ? [
        [count(sections.sections.length), tl.stats.sections],
        [count(sections.models), tl.stats.models],
        [count(sections.subckts), tl.stats.subckts],
      ]
    : [
        [count(s.devices), t.stats.devices],
        [count(s.nets), t.stats.nets],
        s.flat ? ["1", t.stats.flat.replace(/^1 /, "")] : [count(s.subckts), t.stats.subckts],
      ];
  const dialects = Object.keys(strings.dialectNames);
  return (
    <>
      <FileRow
        name={s.entry_name}
        title={s.entry}
        meta={t.meta(bytes(s.size), plural(s.files, "file"), relativeTime(s.loaded_at))}
        badge={<DialectBadge dialect={s.dialect} confidence={s.confidence} />}
      />
      <dl className={styles.stats}>
        {stats.map(([v, l]) => (
          <div key={l}>
            <dt>{l}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
      {sections && sections.sections.length > 0 && (
        <table className={styles.sectionTable} aria-label={tl.sectionsTitle}>
          <thead>
            <tr>
              <th scope="col">{tl.sectionCols.name}</th>
              <th scope="col">{tl.sectionCols.models}</th>
              <th scope="col">{tl.sectionCols.params}</th>
            </tr>
          </thead>
          <tbody>
            {sections.sections.map((x) => (
              <tr key={x.name} title={x.defined}>
                <td className={styles.mono}>{x.implicit ? tl.implicit : x.name}</td>
                <td>{count(x.models)}</td>
                <td>{count(x.params)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className={styles.lines}>
        <LinkButton onClick={() => onDrawer("includes")}>
          <span className={s.missing_includes > 0 ? styles.warnText : undefined}>
            {t.includes(plural(s.files, "file"), s.missing_includes)}
          </span>
        </LinkButton>
        <LinkButton onClick={() => onDrawer("diagnostics")}>
          <span className={s.errors > 0 ? styles.dangerText : undefined}>
            {t.diagnostics(s.errors, s.warnings)}
          </span>
        </LinkButton>
      </div>
      {(s.parasitics.folded_resistors > 0 || s.parasitics.dropped_caps > 0) && (
        <span
          className={styles.hint}
          title={t.parasiticRules(
            count(s.parasitics.by_section),
            count(s.parasitics.by_naming),
            count(s.parasitics.by_network),
          )}
        >
          {t.parasitics(count(s.parasitics.folded_resistors), count(s.parasitics.dropped_caps))}
        </span>
      )}
      {s.memory && (
        <Callout variant="warning">
          <strong>{t.memory}</strong> {s.memory}
        </Callout>
      )}
      {s.roots.length > 1 && (
        <fieldset className={styles.entries}>
          <legend>{t.entryFiles}</legend>
          <p className={styles.hint}>{t.entryFilesHint}</p>
          {s.roots.map((r) => (
            <label key={r} className={styles.entry}>
              <input
                type="checkbox"
                checked={entries.includes(r)}
                onChange={() =>
                  setEntries(entries.includes(r) ? entries.filter((x) => x !== r) : [...entries, r])
                }
              />
              <span className={styles.mono}>{r.split("/").pop()}</span>
            </label>
          ))}
          <Button
            size={32}
            disabled={entries.length === 0 || JSON.stringify(entries) === JSON.stringify(s.entry_files)}
            onClick={() => onPatch({ entry_files: s.roots.filter((r) => entries.includes(r)) })}
          >
            {t.applyEntries}
          </Button>
        </fieldset>
      )}
      <div className={styles.selects}>
        {!sections && (
          <label className={styles.selectField}>
            <span>{t.topCell}</span>
            <select
              className={styles.monoSelect}
              value={side.top}
              onChange={(e) => onPatch({ top: e.target.value })}
            >
              <option value="">{s.no_top ? t.topAllCells(s.root_cells.length) : t.topAuto(s.top)}</option>
              {s.top_candidates.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
          </label>
        )}
        <label className={styles.selectField}>
          <span>{t.dialect}</span>
          <select value={side.dialect} onChange={(e) => onPatch({ dialect: e.target.value })}>
            <option value="">{t.dialectAuto}</option>
            {dialects.map((d) => (
              <option key={d} value={d}>
                {strings.dialectNames[d as keyof typeof strings.dialectNames]}
              </option>
            ))}
          </select>
        </label>
      </div>
      <ParametersBox
        label={t.parameters.side(L)}
        hint={t.parameters.sideHint}
        value={side.prelude}
        onApply={(text) => onPatch({ prelude: text })}
      />
      {!sections && (
        <div>
          <LinkButton onClick={() => onDrawer("devices")}>{t.browseDevices}</LinkButton>
        </div>
      )}
    </>
  );
}
