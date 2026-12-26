import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { api, errorMessage, type SideLetter } from "../../api/client";
import { ApiRequestError } from "../../api/client";
import type {
  CompareOptions,
  Diagnostic,
  FsList,
  IncludeNode,
  IncludeTree,
  Preset,
  SavePresetResponse,
  Side,
  WrittenFile,
} from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { Drawer, OutlineBadge } from "../../components/Display";
import { Icon } from "../../components/Icon";
import { bytes, cssKey } from "../../lib/format";
import { strings } from "../../strings";
import styles from "./LoadScreen.module.css";

/**
 * Server-side file browser (REQ-IN-002): folders and files, recent paths.
 * In *open* mode a click on a file chooses it, and the folder too when
 * `folders` is set; in *save* mode (REQ-UI-023) the user picks a folder
 * and a file name, empty for the default name of the server.
 */
export function FileBrowserDialog({
  letter,
  title,
  start,
  mode = "open",
  folders = true,
  notice,
  busy = false,
  onClose,
  onChoose,
}: {
  letter?: SideLetter;
  title?: string;
  start: string;
  mode?: "open" | "save";
  folders?: boolean;
  /** Shown above the buttons: an error or a confirmation. */
  notice?: ReactNode;
  busy?: boolean;
  onClose: () => void;
  onChoose: (path: string) => void;
}) {
  const t = strings.load.browser;
  const tf = strings.files;
  const save = mode === "save";
  const [list, setList] = useState<FsList | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [typed, setTyped] = useState("");
  const [name, setName] = useState("");
  // Only the latest listing request may update the dialog: an earlier
  // answer arriving late must not replace the folder the user opened.
  // The folder field is not rewritten while the user is typing in it.
  const latest = useRef(0);
  const editing = useRef(false);
  const field = useRef<HTMLInputElement>(null);
  const open = useCallback((p: string) => {
    const n = ++latest.current;
    editing.current = false;
    api.fsList(p).then(
      (l) => {
        if (n !== latest.current) return;
        // Never rewrite the field under the user's cursor: a listing that
        // arrives while they type would merge with what they type. The
        // update is synchronous, so that the field cannot take the focus
        // between this check and the new value.
        flushSync(() => {
          setList(l);
          if (!editing.current && document.activeElement !== field.current) setTyped(l.path);
          setError(null);
        });
      },
      (e: unknown) => {
        if (n === latest.current) setError(errorMessage(e));
      },
    );
  }, []);
  useEffect(() => {
    const dir = start && !start.endsWith("/") ? start.replace(/\/[^/]*$/, "") : start;
    open(dir);
  }, [open, start]);
  const join = (n: string) => (list ? (list.path.endsWith("/") ? list.path + n : `${list.path}/${n}`) : n);
  const submitSave = () => {
    if (list && !busy) onChoose(name.trim() ? join(name.trim()) : list.path);
  };
  const heading = title ?? t.title((letter ?? "a").toUpperCase());
  return (
    <Dialog title={heading} closeLabel={strings.common.close} onClose={onClose} wide>
      <div className={styles.browser}>
        <div className={styles.pathRow}>
          <Button
            variant="icon"
            size={32}
            aria-label={t.up}
            title={t.up}
            disabled={!list?.parent}
            onClick={() => list?.parent && open(list.parent)}
          >
            <Icon name="arrowLeft" size={16} />
          </Button>
          <input
            ref={field}
            className={styles.pathInput}
            aria-label={t.pathLabel}
            value={typed}
            spellCheck={false}
            onChange={(e) => {
              editing.current = true;
              setTyped(e.target.value);
            }}
            onKeyDown={(e) => e.key === "Enter" && open(typed)}
          />
        </div>
        {error && <Callout variant="danger">{error}</Callout>}
        <ul className={styles.browserList} aria-label={list?.path}>
          {list?.entries.map((e) => (
            <li key={e.name}>
              <button
                type="button"
                className={styles.browserItem}
                onClick={() => (e.dir ? open(join(e.name)) : save ? setName(e.name) : onChoose(join(e.name)))}
              >
                <Icon name={e.dir ? "folder" : "file"} size={16} />
                <span className={styles.browserName}>{e.name}</span>
                {e.hint && <OutlineBadge>{e.hint}</OutlineBadge>}
                {!e.dir && <span className={styles.hint}>{bytes(e.size)}</span>}
              </button>
            </li>
          ))}
          {list && list.entries.length === 0 && <li className={styles.hint}>{t.empty}</li>}
        </ul>
        {!save && list && list.recent.length > 0 && (
          <div className={styles.recent}>
            <h3 className={styles.overline}>{t.recent}</h3>
            {list.recent.slice(0, 5).map((r) => (
              <button key={r} type="button" className={styles.browserItem} onClick={() => onChoose(r)}>
                <Icon name="file" size={14} />
                <span className={styles.browserName}>{r}</span>
              </button>
            ))}
          </div>
        )}
        {save && (
          <label className={styles.selectField}>
            <span>{tf.fileName}</span>
            <input
              className={styles.pathInput}
              value={name}
              spellCheck={false}
              placeholder={tf.fileNameHint}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && submitSave()}
            />
          </label>
        )}
        {notice}
        <div className={styles.dialogActions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          {save ? (
            <Button variant="primary" disabled={!list || busy} onClick={submitSave}>
              {tf.save}
            </Button>
          ) : (
            folders && (
              <Button variant="primary" disabled={!list} onClick={() => list && onChoose(list.path)}>
                {t.choose}
              </Button>
            )
          )}
        </div>
      </div>
    </Dialog>
  );
}

/** The folder of the last file saved on the host, where the next save starts. */
let lastSaveFolder = "";

/**
 * Save a file on the host through nvn's file browser (REQ-UI-023): the
 * user picks a folder and a name, confirms before a file is replaced,
 * and sees the absolute path written.
 */
export function SaveFileDialog({
  what,
  save,
  onClose,
}: {
  /** What is saved, e.g. "the HTML report". */
  what: string;
  save: (path: string, overwrite: boolean) => Promise<WrittenFile>;
  onClose: () => void;
}) {
  const tf = strings.files;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [existing, setExisting] = useState<string | null>(null);
  const [written, setWritten] = useState<string | null>(null);
  const write = async (path: string, overwrite: boolean) => {
    setBusy(true);
    setError(null);
    setExisting(null);
    try {
      const res = await save(path, overwrite);
      lastSaveFolder = res.path.replace(/\/[^/]*$/, "") || "/";
      setWritten(res.path);
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === "API-E-EXISTS") setExisting(e.details["path"] ?? path);
      else setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  if (written) {
    return (
      <Dialog title={tf.savedTitle} closeLabel={strings.common.close} onClose={onClose}>
        <div className={styles.browser}>
          <p role="status">
            {tf.written} <code className={styles.writtenPath}>{written}</code>
          </p>
          <div className={styles.dialogActions}>
            <Button variant="primary" onClick={onClose}>
              {strings.common.close}
            </Button>
          </div>
        </div>
      </Dialog>
    );
  }
  return (
    <FileBrowserDialog
      title={tf.saveTitle(what)}
      start={lastSaveFolder}
      mode="save"
      busy={busy}
      onClose={onClose}
      onChoose={(p) => void write(p, false)}
      notice={
        <>
          {error && <Callout variant="danger">{error}</Callout>}
          {existing && (
            <Callout variant="warning">
              {tf.exists(existing)}{" "}
              <Button size={32} disabled={busy} onClick={() => void write(existing, true)}>
                {tf.replace}
              </Button>
            </Callout>
          )}
        </>
      }
    />
  );
}

/** Paste netlist text for one side. */
export function PasteDialog({
  side,
  onClose,
  onError,
}: {
  side: SideLetter;
  onClose: () => void;
  onError: (m: string) => void;
}) {
  const t = strings.load.paste;
  const [text, setText] = useState("");
  const [dialect, setDialect] = useState("");
  const submit = async () => {
    try {
      await api.paste(side, { text, dialect });
      onClose();
    } catch (e) {
      onError(errorMessage(e));
    }
  };
  return (
    <Dialog title={t.title(side.toUpperCase())} closeLabel={strings.common.close} onClose={onClose} wide>
      <div className={styles.browser}>
        <label className={styles.selectField}>
          <span>{t.label}</span>
          <textarea
            className={styles.textarea}
            rows={14}
            spellCheck={false}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </label>
        <label className={styles.selectField}>
          <span>{t.dialect}</span>
          <select value={dialect} onChange={(e) => setDialect(e.target.value)}>
            <option value="">{strings.load.dialectAuto}</option>
            {Object.entries(strings.dialectNames).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </select>
        </label>
        <div className={styles.dialogActions}>
          <Button onClick={onClose}>{strings.common.cancel}</Button>
          <Button variant="primary" disabled={!text.trim()} onClick={() => void submit()}>
            {t.submit}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

/**
 * Save the options of the Load screen as a user preset
 * (specs/ui/screens/load-and-configure.md#footer-bar): name, optional
 * description, and a confirmation before replacing an existing preset.
 */
export function SavePresetDialog({
  options,
  presets,
  onClose,
  onSaved,
}: {
  options: CompareOptions;
  presets: Preset[];
  onClose: () => void;
  onSaved: (res: SavePresetResponse) => void;
}) {
  const t = strings.load.savePreset;
  const current = presets.find((p) => p.user && p.name === options.preset);
  const [name, setName] = useState(current?.name ?? "");
  const [description, setDescription] = useState(current?.description ?? "");
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const trimmed = name.trim();
  const builtin = presets.some((p) => !p.user && p.name.toLowerCase() === trimmed.toLowerCase());
  const save = async (overwrite: boolean) => {
    setBusy(true);
    setError(null);
    try {
      onSaved(await api.savePreset(trimmed, { description: description.trim(), options, overwrite }));
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === "CFG-E-PRESET-EXISTS") setConfirm(true);
      else setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog title={t.title} closeLabel={strings.common.close} onClose={onClose}>
      <form
        className={styles.browser}
        onSubmit={(e) => {
          e.preventDefault();
          if (trimmed && !builtin && !busy) void save(confirm);
        }}
      >
        <label className={styles.selectField}>
          <span>{t.name}</span>
          <input
            className={styles.pathInput}
            value={name}
            maxLength={100}
            aria-invalid={builtin}
            aria-describedby="save-preset-hint"
            onChange={(e) => {
              setName(e.target.value);
              setConfirm(false);
            }}
          />
        </label>
        <label className={styles.selectField}>
          <span>{t.description}</span>
          <input
            className={styles.pathInput}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
        </label>
        {builtin ? (
          <span id="save-preset-hint" className={styles.fieldError}>
            {t.builtin}
          </span>
        ) : (
          <span id="save-preset-hint" className={styles.hint}>
            {t.where}
          </span>
        )}
        {confirm && <Callout variant="warning">{t.exists(trimmed)}</Callout>}
        {error && <Callout variant="danger">{error}</Callout>}
        <div className={styles.dialogActions}>
          <Button type="button" onClick={onClose}>
            {strings.common.cancel}
          </Button>
          <Button type="submit" variant="primary" disabled={!trimmed || builtin || busy}>
            {confirm ? t.replace : t.save}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

const missingStatuses = new Set(["not-found", "no-section", "cycle", "depth", "not-a-file", "undefined-env"]);

/** Include tree with fix actions for missing includes (REQ-INC-008). */
export function IncludeDrawer({
  letter,
  side,
  onClose,
  onError,
}: {
  letter: SideLetter;
  side: Side;
  onClose: () => void;
  onError: (m: string) => void;
}) {
  const t = strings.load.includeTree;
  const [tree, setTree] = useState<IncludeTree | null>(null);
  const [ask, setAsk] = useState<{ kind: "path" | "locate"; node: IncludeNode } | null>(null);
  const [value, setValue] = useState("");
  useEffect(() => {
    api.includes(letter).then(setTree, (e: unknown) => onError(errorMessage(e)));
  }, [letter, side.generation, side.summary, onError]);

  const addPath = (dir: string) =>
    api
      .patchSide(letter, { include_paths: [...side.include_paths, dir] })
      .catch((e: unknown) => onError(errorMessage(e)));

  const act = () => {
    if (!ask || !value.trim()) return;
    const v = value.trim();
    // Locating a file adds its folder, minus the path as written, as a search path.
    let dir = v;
    if (ask.kind === "locate") {
      const written = ask.node.written.replace(/^\.?\//, "");
      dir = v.endsWith(written)
        ? v.slice(0, v.length - written.length).replace(/\/$/, "")
        : v.replace(/\/[^/]*$/, "");
    }
    void addPath(dir || "/");
    setAsk(null);
    setValue("");
  };

  const render = (n: IncludeNode, depth: number, key: string) => {
    const missing = missingStatuses.has(n.status);
    return (
      <li key={key}>
        <div className={styles.treeRow} style={{ paddingLeft: depth * 16 }}>
          <Icon name={missing ? "warning" : "file"} size={14} />
          <span className={`${styles.mono} ${missing ? styles.warnText : ""}`} title={n.path}>
            {depth === 0 ? n.path : n.written}
          </span>
          {n.section && <OutlineBadge>{n.section}</OutlineBadge>}
          {n.dialect && <span className={styles.hint}>{n.dialect}</span>}
          {n.size > 0 && <span className={styles.hint}>{bytes(n.size)}</span>}
          <OutlineBadge>{n.status === "not-found" ? t.notFound : n.status}</OutlineBadge>
          {n.at && <span className={styles.hint}>{n.at}</span>}
        </div>
        {missing && (
          <div className={styles.treeActions} style={{ paddingLeft: depth * 16 + 22 }}>
            <Button size={32} onClick={() => setAsk({ kind: "path", node: n })}>
              {t.addPath}
            </Button>
            <Button size={32} onClick={() => setAsk({ kind: "locate", node: n })}>
              {t.locate}
            </Button>
            <Button
              size={32}
              variant="ghost"
              onClick={() =>
                api
                  .patchSide(letter, { ignore_includes: [n.written] })
                  .catch((e: unknown) => onError(errorMessage(e)))
              }
            >
              {t.ignore}
            </Button>
          </div>
        )}
        {n.children.length > 0 && (
          <ul className={styles.tree}>{n.children.map((c, i) => render(c, depth + 1, `${key}.${i}`))}</ul>
        )}
      </li>
    );
  };

  return (
    <Drawer title={t.title(letter.toUpperCase())} onClose={onClose} sizeKey="includes">
      {ask && (
        <div className={styles.askRow}>
          <label className={styles.selectField}>
            <span>{ask.kind === "path" ? t.addPathLabel : t.locateLabel}</span>
            <input
              autoFocus
              className={styles.pathInput}
              value={value}
              spellCheck={false}
              onChange={(e) => setValue(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && act()}
            />
          </label>
          <Button variant="primary" size={40} onClick={act}>
            {ask.kind === "path" ? t.addPath.replace("…", "") : t.locate.replace("…", "")}
          </Button>
        </div>
      )}
      {!tree && <p className={styles.hint}>{strings.common.loading}</p>}
      {tree && <ul className={styles.tree}>{tree.roots.map((r, i) => render(r, 0, String(i)))}</ul>}
      {side.include_paths.length > 0 && (
        <div>
          <h3 className={styles.overline}>{t.searchPaths}</h3>
          <ul className={styles.plainList}>
            {side.include_paths.map((p) => (
              <li key={p} className={styles.mono}>
                {p}
              </li>
            ))}
          </ul>
        </div>
      )}
      {tree && tree.ignored.length > 0 && (
        <div>
          <h3 className={styles.overline}>{t.folderIgnored}</h3>
          <ul className={styles.plainList}>
            {tree.ignored.map((f) => (
              <li key={f.path}>
                <span className={styles.mono}>{f.path.split("/").pop()}</span>{" "}
                <span className={styles.hint}>{f.reason}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Drawer>
  );
}

/** Diagnostics of one side, with code and location. */
export function DiagnosticsDrawer({ letter, onClose }: { letter: SideLetter; onClose: () => void }) {
  const [rows, setRows] = useState<Diagnostic[] | null>(null);
  useEffect(() => {
    api.diagnostics(letter).then(
      (p) => setRows(p.rows),
      () => setRows([]),
    );
  }, [letter]);
  return (
    <Drawer
      title={strings.load.diagnosticsTitle(letter.toUpperCase())}
      onClose={onClose}
      sizeKey="diagnostics"
    >
      {!rows && <p className={styles.hint}>{strings.common.loading}</p>}
      {rows && rows.length === 0 && <p className={styles.hint}>{strings.load.noDiagnostics}</p>}
      {rows && rows.length > 0 && (
        <ul className={styles.diagList}>
          {rows.map((d, i) => (
            <li key={i} className={styles[cssKey(`sev-${d.severity}`)]}>
              <span className={styles.diagHead}>
                <OutlineBadge>{d.severity}</OutlineBadge>
                <span className={styles.mono}>{d.location}</span>
                <span className={styles.hint}>{d.code}</span>
              </span>
              <span>{d.message}</span>
            </li>
          ))}
        </ul>
      )}
    </Drawer>
  );
}
