import { useCallback, useEffect, useLayoutEffect, useRef, useState, type DragEvent } from "react";
import { flushSync } from "react-dom";
import { api, errorMessage, type SideLetter } from "../../api/client";
import type { CompareOptions, Preset } from "../../api/types.gen";
import type { AppState } from "../../app/App";
import { Button } from "../../components/Button";
import { Dialog } from "../../components/Dialog";
import { Icon } from "../../components/Icon";
import { useInWindow } from "../../lib/client";
import { strings } from "../../strings";
import { droppedFiles } from "./drop";
import { isLibraryMode, useLibraries } from "./library";
import { OptionsCard } from "./OptionsCard";
import { ParametersBox } from "./ParametersBox";
import { SideCard } from "./SideCard";
import { PasteDialog, SavePresetDialog } from "./dialogs";
import styles from "./LoadScreen.module.css";

interface LoadScreenProps {
  state: AppState;
  disabled: boolean;
  upToDate: boolean;
  onOptions: (o: CompareOptions) => void;
  onPresets: (ps: Preset[]) => void;
  onCompare: () => void;
  onViewResults: () => void;
  onError: (m: string) => void;
}

/** Load & configure screen (specs/ui/screens/load-and-configure.md). */
export function LoadScreen({
  state,
  disabled,
  upToDate,
  onOptions,
  onPresets,
  onCompare,
  onViewResults,
  onError,
}: LoadScreenProps) {
  const t = strings.load;
  const [dragging, setDragging] = useState(false);
  const [askDrop, setAskDrop] = useState<{ file: File; path: string }[] | null>(null);
  const [paste, setPaste] = useState<SideLetter | null>(null);
  const [savingPreset, setSavingPreset] = useState(false);
  const [savedNote, setSavedNote] = useState<string | null>(null);
  const [prelude, setPrelude] = useState(state.prelude);
  useEffect(() => {
    if (!savedNote) return;
    const id = window.setTimeout(() => setSavedNote(null), 6000);
    return () => window.clearTimeout(id);
  }, [savedNote]);
  const { a, b } = state.sides;
  const libs = useLibraries(state.sides);
  const libraryMode = isLibraryMode(state.options, libs);
  const tl = strings.library.load;

  const upload = useCallback(
    async (side: SideLetter, files: { file: File; path: string }[]) => {
      try {
        await api.upload(side, files);
      } catch (e) {
        onError(errorMessage(e));
      }
    },
    [onError],
  );

  const inWindow = useInWindow();
  const onDrop = async (e: DragEvent) => {
    e.preventDefault();
    setDragging(false);
    if (inWindow) return;
    const files = await droppedFiles(e.dataTransfer);
    if (files.length === 0) return;
    if (a.state === "empty") void upload("a", files);
    else if (b.state === "empty") void upload("b", files);
    else setAskDrop(files);
  };

  // Footer status (specs/ui/screens/load-and-configure.md#footer-bar).
  const status = (() => {
    const f = t.footer;
    if (state.runJob) return { text: f.running, ready: false };
    for (const [letter, side] of [
      ["A", a],
      ["B", b],
    ] as const) {
      if (side.state === "loading" || side.state === "pending") {
        const j = side.job ? state.jobs[side.job] : undefined;
        return { text: f.parsing(letter, j?.files_done ?? 0, j?.files ?? 0), ready: false };
      }
    }
    if (a.state === "error") return { text: f.sideError("A"), ready: false };
    if (b.state === "error") return { text: f.sideError("B"), ready: false };
    if (a.state !== "loaded") return { text: f.missing("A"), ready: false };
    if (b.state !== "loaded") return { text: f.missing("B"), ready: false };
    if (upToDate) return { text: f.upToDate, ready: true, view: true };
    for (const [letter, side] of [
      ["A", a],
      ["B", b],
    ] as const) {
      const n = side.summary?.missing_includes ?? 0;
      if (n > 0) return { text: f.withErrors(letter, n), ready: true, warn: true };
    }
    return { text: libraryMode ? tl.ready : f.ready, ready: true };
  })();

  const primary = () => {
    if (!status.ready || disabled) return;
    if (status.view) onViewResults();
    else onCompare();
  };

  const latestPrimary = useRef(primary);
  // Layout effects: Ctrl+Enter must work as soon as the status shows ready.
  useLayoutEffect(() => {
    latestPrimary.current = primary;
  });
  useLayoutEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        // An option being typed is applied first, as when its field loses focus.
        const field = document.activeElement;
        if (field instanceof HTMLElement && field.closest("[data-options-card]"))
          flushSync(() => field.blur());
        latestPrimary.current();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <main
      className={`${styles.page} ${dragging ? styles.dragging : ""}`}
      onDragOver={(e) => {
        // No drop from outside the page in the embedded window (REQ-UI-023).
        if (!inWindow && e.dataTransfer.types.includes("Files")) {
          e.preventDefault();
          setDragging(true);
        }
      }}
      onDragLeave={(e) => e.currentTarget === e.target && setDragging(false)}
      onDrop={(e) => void onDrop(e)}
    >
      <div className={styles.titleBlock}>
        <div className={styles.intro}>
          <h1 className={styles.title}>{libraryMode ? tl.title : t.title}</h1>
          <p className={styles.lead}>{libraryMode ? tl.lead : t.lead}</p>
        </div>
        <ul className={styles.chips} aria-label={t.dialectsLabel}>
          {t.dialects.map((d) => (
            <li key={d.label} className={styles.chip} title={d.hint}>
              {d.label}
            </li>
          ))}
        </ul>
      </div>
      <div className={styles.sides}>
        <SideCard
          letter="a"
          role={t.sideA}
          side={a}
          job={a.job ? state.jobs[a.job] : undefined}
          sections={libraryMode ? libs.a : undefined}
          onUpload={(f) => void upload("a", f)}
          onPaste={() => setPaste("a")}
          onError={onError}
        />
        <SideCard
          letter="b"
          role={t.sideB}
          side={b}
          job={b.job ? state.jobs[b.job] : undefined}
          sections={libraryMode ? libs.b : undefined}
          onUpload={(f) => void upload("b", f)}
          onPaste={() => setPaste("b")}
          onError={onError}
          onSwap={() => api.swap().catch((e: unknown) => onError(errorMessage(e)))}
        />
      </div>
      <p className={styles.dropHint}>
        <Icon name="upload" size={16} />
        <span>
          {t.dropHint1}
          <button
            type="button"
            className={styles.inlineLink}
            onClick={() => setPaste(a.state === "empty" ? "a" : "b")}
          >
            {t.pasteLink}
          </button>
          {t.dropHint2}
          <span className={styles.mono}>{t.dropHint3}</span>.
        </span>
      </p>
      <section className={styles.card} aria-label={t.parameters.both}>
        <ParametersBox
          label={t.parameters.both}
          hint={t.parameters.bothHint}
          value={prelude}
          disabled={disabled}
          onApply={(text) =>
            api.setPrelude(text).then(
              () => setPrelude(text),
              (e: unknown) => onError(errorMessage(e)),
            )
          }
        />
      </section>
      <OptionsCard
        options={state.options}
        initial={state.initialOptions}
        origins={state.optionOrigins}
        presets={state.presets}
        sides={state.sides}
        library={libraryMode ? libs : undefined}
        onChange={onOptions}
      />
      <footer className={styles.footer}>
        <span className={`${styles.footerStatus} ${status.warn ? styles.warn : ""}`} role="status">
          {savedNote ?? status.text}
        </span>
        <Button disabled={disabled} onClick={() => setSavingPreset(true)}>
          {t.footer.savePreset}
        </Button>
        <Button variant="primary" size={46} disabled={!status.ready || disabled} onClick={primary}>
          {status.view ? t.footer.viewResults : libraryMode ? tl.compare : t.footer.compare}
          <Icon name="arrowRight" size={16} />
        </Button>
      </footer>
      {askDrop && (
        <Dialog title={t.dropAsk} closeLabel={strings.common.close} onClose={() => setAskDrop(null)}>
          <div className={styles.dialogActions}>
            {(["a", "b"] as const).map((s) => (
              <Button
                key={s}
                onClick={() => {
                  void upload(s, askDrop);
                  setAskDrop(null);
                }}
              >
                {t.dropReplace(s.toUpperCase())}
              </Button>
            ))}
          </div>
        </Dialog>
      )}
      {savingPreset && (
        <SavePresetDialog
          options={state.options}
          presets={state.presets}
          onClose={() => setSavingPreset(false)}
          onSaved={(res) => {
            setSavingPreset(false);
            onPresets(res.presets);
            // The preset now holds every option, also the Other options
            // lines: start from it, so that it is not shown as modified.
            onOptions(res.preset.options);
            setSavedNote(t.savePreset.saved(res.preset.name, res.path));
          }}
        />
      )}
      {paste && <PasteDialog side={paste} onClose={() => setPaste(null)} onError={onError} />}
    </main>
  );
}
