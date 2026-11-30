import { useEffect, useState } from "react";
import { api, errorMessage } from "../../api/client";
import type { Preset, SavedFilter, Session, Settings, WaiverList } from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { useSettings } from "../../lib/settings";
import { strings } from "../../strings";
import styles from "./SettingsDialog.module.css";

interface SettingsDialogProps {
  session: Session;
  presets: Preset[];
  /** The latest finished run, for the waiver states ("" for none). */
  run: string;
  onPresets: (ps: Preset[]) => void;
  onClose: () => void;
  onQuit: () => Promise<void>;
}

const sections = ["general", "filters", "presets", "waivers", "about"] as const;
type Section = (typeof sections)[number];

/**
 * Settings dialog (specs/ui/screens/settings.md): changes are saved to
 * the user config at once. Include paths and netlist rules are edited
 * in the config file for now.
 */
export function SettingsDialog({ session, presets, run, onPresets, onClose, onQuit }: SettingsDialogProps) {
  const t = strings.settings;
  const [section, setSection] = useState<Section>("general");
  const [error, setError] = useState<string | null>(null);
  const { settings, setSettings } = useSettings();
  const apply = (p: Promise<Settings>) =>
    p.then(
      (s) => {
        setSettings(s);
        setError(null);
      },
      (e: unknown) => setError(errorMessage(e)),
    );
  const applyPresets = (p: Promise<Preset[]>) =>
    p.then(
      (ps) => {
        onPresets(ps);
        setError(null);
        // default_preset may have followed a rename or a delete.
        api.config().then(setSettings, () => {});
      },
      (e: unknown) => setError(errorMessage(e)),
    );

  return (
    <Dialog title={t.title} closeLabel={t.close} onClose={onClose} wide>
      <div className={styles.body}>
        <nav className={styles.sections} aria-label={t.title}>
          {sections.map((s) => (
            <button
              key={s}
              type="button"
              className={styles.section}
              aria-current={s === section ? "page" : undefined}
              onClick={() => {
                setSection(s);
                setError(null);
              }}
            >
              {t.sections[s]}
            </button>
          ))}
        </nav>
        <section className={styles.content} aria-labelledby={`settings-${section}`}>
          <h3 id={`settings-${section}`} className={styles.overline}>
            {t.sections[section]}
          </h3>
          {section !== "about" && section !== "waivers" && (
            <p className={styles.hint}>
              {settings.editable ? t.savedTo(settings.config_file) : t.notEditable}
            </p>
          )}
          {settings.error && <Callout variant="danger">{settings.error}</Callout>}
          {error && <Callout variant="danger">{error}</Callout>}
          {section === "general" && (
            <General settings={settings} presets={presets} onPatch={(p) => apply(api.updateConfig(p))} />
          )}
          {section === "filters" && (
            <Filters
              settings={settings}
              onSave={(f, name, query) =>
                apply(api.saveFilter(f.view, name, { query, rename: f.name, overwrite: false }))
              }
              onDelete={(f) => apply(api.deleteFilter(f.view, f.name))}
              onRestore={() => apply(api.restoreFilters())}
            />
          )}
          {section === "presets" && (
            <Presets
              presets={presets.filter((p) => p.user)}
              onRename={(p, to) => applyPresets(api.renamePreset(p.name, to))}
              onDelete={(p) => applyPresets(api.deletePreset(p.name))}
            />
          )}
          {section === "waivers" && <Waivers run={run} />}
          {section === "about" && <About session={session} onQuit={onQuit} />}
        </section>
      </div>
    </Dialog>
  );
}

function General({
  settings,
  presets,
  onPatch,
}: {
  settings: Settings;
  presets: Preset[];
  onPatch: (p: { default_preset?: string; page_size?: number; idle_timeout?: string }) => void;
}) {
  const t = strings.settings;
  const [idle, setIdle] = useState(settings.idle_timeout);
  const disabled = !settings.editable;
  return (
    <div className={styles.form}>
      <label className={styles.field}>
        <span className={styles.label}>{t.defaultPreset}</span>
        <select
          value={settings.default_preset}
          disabled={disabled}
          onChange={(e) => onPatch({ default_preset: e.target.value })}
        >
          {presets.map((p) => (
            <option key={p.name} value={p.name}>
              {p.name}
            </option>
          ))}
        </select>
        <span className={styles.hint}>{t.defaultPresetHint}</span>
      </label>
      <fieldset className={styles.field}>
        <legend className={styles.label}>{t.pageSize}</legend>
        <div className={styles.row}>
          {[50, 100, 250].map((n) => (
            <label key={n} className={styles.radio}>
              <input
                type="radio"
                name="page-size"
                checked={settings.page_size === n}
                disabled={disabled}
                onChange={() => onPatch({ page_size: n })}
              />
              {n}
            </label>
          ))}
        </div>
      </fieldset>
      <form
        className={styles.field}
        onSubmit={(e) => {
          e.preventDefault();
          onPatch({ idle_timeout: idle });
        }}
      >
        <label className={styles.label} htmlFor="settings-idle">
          {t.idleTimeout}
        </label>
        <div className={styles.row}>
          <input
            id="settings-idle"
            className={styles.input}
            value={idle}
            disabled={disabled}
            onChange={(e) => setIdle(e.target.value)}
          />
          <Button type="submit" size={32} disabled={disabled || idle.trim() === settings.idle_timeout}>
            {t.save}
          </Button>
        </div>
        <span className={styles.hint}>{t.idleTimeoutHint}</span>
      </form>
    </div>
  );
}

function Filters({
  settings,
  onSave,
  onDelete,
  onRestore,
}: {
  settings: Settings;
  onSave: (f: SavedFilter, name: string, query: string) => void;
  onDelete: (f: SavedFilter) => void;
  onRestore: () => void;
}) {
  const t = strings.settings;
  const views = Object.keys(t.views).filter((v) => settings.filters.some((f) => f.view === v));
  return (
    <div className={styles.form}>
      {settings.filters.length === 0 && <p className={styles.hint}>{t.noFilters}</p>}
      {views.map((v) => (
        <div key={v} className={styles.group}>
          <h4 className={styles.groupTitle}>{t.views[v]}</h4>
          <ul className={styles.list}>
            {settings.filters
              .filter((f) => f.view === v)
              .map((f) => (
                <FilterRow
                  // A change from the server resets the fields.
                  key={`${f.name}\u0000${f.query}`}
                  f={f}
                  editable={settings.editable}
                  onSave={(name, q) => onSave(f, name, q)}
                  onDelete={() => onDelete(f)}
                />
              ))}
          </ul>
        </div>
      ))}
      <div>
        <Button size={32} disabled={!settings.editable} onClick={onRestore}>
          {t.restore}
        </Button>
      </div>
    </div>
  );
}

function FilterRow({
  f,
  editable,
  onSave,
  onDelete,
}: {
  f: SavedFilter;
  editable: boolean;
  onSave: (name: string, q: string) => void;
  onDelete: () => void;
}) {
  const t = strings.settings;
  const [name, setName] = useState(f.name);
  const [q, setQ] = useState(f.query);
  const [confirm, setConfirm] = useState(false);
  const changed = name.trim() !== f.name || q.trim() !== f.query;
  return (
    <li className={styles.item}>
      <form
        className={styles.row}
        onSubmit={(e) => {
          e.preventDefault();
          if (changed) onSave(name.trim(), q.trim());
        }}
      >
        <input
          className={styles.input}
          aria-label={t.filterName(f.name)}
          value={name}
          disabled={!editable}
          onChange={(e) => setName(e.target.value)}
        />
        <input
          className={`${styles.input} ${styles.mono}`}
          aria-label={t.filterQuery(f.name)}
          value={q}
          disabled={!editable}
          spellCheck={false}
          onChange={(e) => setQ(e.target.value)}
        />
        <span className={styles.tag}>{f.builtin ? t.builtin : ""}</span>
        <Button type="submit" size={32} disabled={!editable || !changed}>
          {t.save}
        </Button>
        {confirm ? (
          <Button size={32} variant="danger" onClick={onDelete}>
            {t.confirmRemove}
          </Button>
        ) : (
          <Button size={32} disabled={!editable} onClick={() => setConfirm(true)}>
            {t.remove}
          </Button>
        )}
      </form>
    </li>
  );
}

function Presets({
  presets,
  onRename,
  onDelete,
}: {
  presets: Preset[];
  onRename: (p: Preset, to: string) => void;
  onDelete: (p: Preset) => void;
}) {
  const t = strings.settings;
  if (presets.length === 0) return <p className={styles.hint}>{t.noPresets}</p>;
  return (
    <ul className={styles.list}>
      {presets.map((p) => (
        <PresetRow key={p.name} p={p} onRename={(to) => onRename(p, to)} onDelete={() => onDelete(p)} />
      ))}
    </ul>
  );
}

function PresetRow({
  p,
  onRename,
  onDelete,
}: {
  p: Preset;
  onRename: (to: string) => void;
  onDelete: () => void;
}) {
  const t = strings.settings;
  const [name, setName] = useState(p.name);
  const [confirm, setConfirm] = useState(false);
  return (
    <li className={styles.item}>
      <form
        className={styles.row}
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim() && name.trim() !== p.name) onRename(name.trim());
        }}
      >
        <input
          className={styles.input}
          aria-label={t.presetName(p.name)}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <Button type="submit" size={32} disabled={!name.trim() || name.trim() === p.name}>
          {t.rename}
        </Button>
        {confirm ? (
          <Button size={32} variant="danger" onClick={onDelete}>
            {t.confirmRemove}
          </Button>
        ) : (
          <Button size={32} onClick={() => setConfirm(true)}>
            {t.remove}
          </Button>
        )}
      </form>
      {p.description && <span className={styles.hint}>{p.description}</span>}
    </li>
  );
}

function Waivers({ run }: { run: string }) {
  const t = strings.settings;
  const [list, setList] = useState<WaiverList | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    api.waivers(run || undefined).then(setList, (e: unknown) => setError(errorMessage(e)));
  }, [run]);
  if (error) return <Callout variant="danger">{error}</Callout>;
  if (!list) return null;
  return (
    <dl className={styles.facts}>
      <dt>{t.waiverFile}</dt>
      <dd className={styles.mono}>{list.file || "—"}</dd>
      <dt>{t.sections["waivers"]}</dt>
      <dd>{t.waiverCounts(list.counts["applied"] ?? 0, list.counts["stale"] ?? 0, list.waivers.length)}</dd>
      <dt />
      <dd className={styles.hint}>{t.waiverHint}</dd>
    </dl>
  );
}

function About({ session, onQuit }: { session: Session; onQuit: () => Promise<void> }) {
  const t = strings.settings;
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const r = session.resources;
  const quit = async () => {
    try {
      await onQuit();
    } catch (e) {
      setError(`${t.quitError}: ${e instanceof Error ? e.message : String(e)}`);
    }
  };
  return (
    <>
      <dl className={styles.facts}>
        <dt>{t.version}</dt>
        <dd className={styles.mono}>nvn {session.version}</dd>
        <dt>{t.cpu}</dt>
        <dd data-testid="about-cpu">{r.cpu_summary}</dd>
        <dt>{t.memory}</dt>
        <dd data-testid="about-memory">{r.memory_summary}</dd>
        <dt>{t.configDir}</dt>
        <dd className={styles.mono}>{session.config_dir}</dd>
      </dl>
      {r.notes.map((n) => (
        <Callout key={n.code} variant={n.severity === "info" ? "info" : "warning"}>
          {n.message} <code>[{n.code}]</code>
        </Callout>
      ))}
      <p>
        <a href="/THIRD_PARTY_NOTICES.md" target="_blank" rel="noreferrer">
          {t.notices}
        </a>
      </p>
      <div className={styles.quit}>
        {confirming ? (
          <>
            <p role="alert">{t.quitConfirm}</p>
            <div className={styles.row}>
              <Button variant="danger" onClick={quit}>
                {t.quit}
              </Button>
              <Button onClick={() => setConfirming(false)}>{t.quitCancel}</Button>
            </div>
          </>
        ) : (
          <Button onClick={() => setConfirming(true)}>{t.quit}</Button>
        )}
        {error && <Callout variant="danger">{error}</Callout>}
      </div>
    </>
  );
}
