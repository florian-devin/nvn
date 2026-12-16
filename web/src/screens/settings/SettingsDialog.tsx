import { useEffect, useState } from "react";
import { api, ApiRequestError, errorMessage } from "../../api/client";
import type {
  IncludePaths,
  NetlistRules,
  Preset,
  SavedFilter,
  Session,
  Settings,
  WaiverList,
} from "../../api/types.gen";
import { Button } from "../../components/Button";
import { Callout } from "../../components/Callout";
import { Dialog } from "../../components/Dialog";
import { useInWindow } from "../../lib/client";
import { useSettings } from "../../lib/settings";
import { strings } from "../../strings";
import { FileBrowserDialog, SaveFileDialog } from "../load/dialogs";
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

const sections = ["general", "includes", "rules", "filters", "presets", "waivers", "about"] as const;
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
          {section === "includes" && (
            <IncludePathsSection
              settings={settings}
              onSave={(p) => apply(api.updateConfig({ include_paths: p }))}
            />
          )}
          {section === "rules" && (
            <NetlistRulesSection
              settings={settings}
              onSave={(r) => apply(api.updateConfig({ netlist_rules: r }))}
            />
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
            <>
              <Presets
                presets={presets.filter((p) => p.user)}
                onRename={(p, to) => applyPresets(api.renamePreset(p.name, to))}
                onDelete={(p) => applyPresets(api.deletePreset(p.name))}
              />
              <ImportPreset
                onImported={(ps) => {
                  onPresets(ps);
                  setError(null);
                }}
                onError={setError}
              />
            </>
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

const lines = (s: string) =>
  s
    .split("\n")
    .map((x) => x.trim())
    .filter(Boolean);

function ListField({
  label,
  hint,
  value,
  disabled,
  onChange,
}: {
  label: string;
  hint?: string;
  value: string;
  disabled: boolean;
  onChange: (v: string) => void;
}) {
  return (
    <label className={styles.field}>
      <span className={styles.label}>{label}</span>
      {hint && <span className={styles.hint}>{hint}</span>}
      <textarea
        className={styles.textarea}
        rows={3}
        spellCheck={false}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  );
}

function IncludePathsSection({
  settings,
  onSave,
}: {
  settings: Settings;
  onSave: (p: IncludePaths) => void;
}) {
  const t = strings.settings;
  const p = settings.include_paths;
  const [common, setCommon] = useState(p.common.join("\n"));
  const [a, setA] = useState(p.a.join("\n"));
  const [b, setB] = useState(p.b.join("\n"));
  const next = { common: lines(common), a: lines(a), b: lines(b) };
  const changed = JSON.stringify(next) !== JSON.stringify({ common: p.common, a: p.a, b: p.b });
  const disabled = !settings.editable;
  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault();
        onSave(next);
      }}
    >
      <p className={styles.hint}>
        {t.includeHint} {t.nextStart}
      </p>
      <ListField
        label={t.commonPaths}
        hint={t.onePerLine}
        value={common}
        disabled={disabled}
        onChange={setCommon}
      />
      <ListField label={t.sidePaths("A")} value={a} disabled={disabled} onChange={setA} />
      <ListField label={t.sidePaths("B")} value={b} disabled={disabled} onChange={setB} />
      <div>
        <Button type="submit" size={32} disabled={disabled || !changed}>
          {t.save}
        </Button>
      </div>
    </form>
  );
}

function NetlistRulesSection({
  settings,
  onSave,
}: {
  settings: Settings;
  onSave: (r: NetlistRules) => void;
}) {
  const t = strings.settings;
  const r = settings.netlist_rules;
  const [blackbox, setBlackbox] = useState(r.blackbox_cells.join("\n"));
  const [nmos, setNmos] = useState(r.nmos_cells.join("\n"));
  const [pmos, setPmos] = useState(r.pmos_cells.join("\n"));
  const [notMos, setNotMos] = useState(r.not_mos_cells.join("\n"));
  const [pinSwap, setPinSwap] = useState(r.pin_swap.join("\n"));
  const [duplicate, setDuplicate] = useState(r.duplicate_subckt);
  const [title, setTitle] = useState(r.title_line);
  const [models, setModels] = useState(r.model_libraries);
  const [globs, setGlobs] = useState(r.model_library_globs.join("\n"));
  const [patterns, setPatterns] = useState(r.parasitic_name_patterns.join("\n"));
  const [subnode, setSubnode] = useState(r.subnode_pattern);
  const [ground, setGround] = useState(r.ground_aliases.join("\n"));
  const next: NetlistRules = {
    blackbox_cells: lines(blackbox),
    pin_swap: lines(pinSwap),
    nmos_cells: lines(nmos),
    pmos_cells: lines(pmos),
    not_mos_cells: lines(notMos),
    duplicate_subckt: duplicate,
    title_line: title,
    model_libraries: models,
    model_library_globs: lines(globs),
    parasitic_name_patterns: lines(patterns),
    subnode_pattern: subnode.trim(),
    ground_aliases: lines(ground),
  };
  const changed = JSON.stringify(next) !== JSON.stringify(r);
  const disabled = !settings.editable;
  const select = (
    label: string,
    value: string,
    choices: Record<string, string>,
    set: (v: string) => void,
  ) => (
    <label className={styles.field}>
      <span className={styles.label}>{label}</span>
      <select value={value} disabled={disabled} onChange={(e) => set(e.target.value)}>
        {Object.entries(choices).map(([k, v]) => (
          <option key={k} value={k}>
            {v}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault();
        onSave(next);
      }}
    >
      <p className={styles.hint}>{t.nextStart}</p>
      <ListField
        label={t.blackbox}
        hint={t.blackboxHint}
        value={blackbox}
        disabled={disabled}
        onChange={setBlackbox}
      />
      <ListField
        label={t.nmosCells}
        hint={t.mosCellsHint}
        value={nmos}
        disabled={disabled}
        onChange={setNmos}
      />
      <ListField
        label={t.pmosCells}
        hint={t.mosCellsHint}
        value={pmos}
        disabled={disabled}
        onChange={setPmos}
      />
      <ListField
        label={t.notMosCells}
        hint={t.notMosCellsHint}
        value={notMos}
        disabled={disabled}
        onChange={setNotMos}
      />
      <ListField
        label={t.pinSwap}
        hint={t.pinSwapHint}
        value={pinSwap}
        disabled={disabled}
        onChange={setPinSwap}
      />
      {select(t.duplicate, duplicate, t.duplicateChoices, setDuplicate)}
      {select(t.titleLine, title, t.titleChoices, setTitle)}
      {select(t.modelLibraries, models === "skipped" ? "skip" : models, t.modelChoices, setModels)}
      <ListField
        label={t.modelGlobs}
        hint={t.modelGlobsHint}
        value={globs}
        disabled={disabled}
        onChange={setGlobs}
      />
      <ListField
        label={t.parasiticPatterns}
        hint={t.parasiticPatternsHint}
        value={patterns}
        disabled={disabled}
        onChange={setPatterns}
      />
      <label className={styles.field}>
        <span className={styles.label}>{t.subnodePattern}</span>
        <span className={styles.hint}>{t.subnodeHint}</span>
        <input
          className={`${styles.input} ${styles.mono}`}
          value={subnode}
          disabled={disabled}
          spellCheck={false}
          onChange={(e) => setSubnode(e.target.value)}
        />
      </label>
      <ListField
        label={t.groundAliases}
        hint={t.onePerLine}
        value={ground}
        disabled={disabled}
        onChange={setGround}
      />
      <div>
        <Button type="submit" size={32} disabled={disabled || !changed}>
          {t.save}
        </Button>
      </div>
    </form>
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

function ImportPreset({
  onImported,
  onError,
}: {
  onImported: (ps: Preset[]) => void;
  onError: (m: string) => void;
}) {
  const t = strings.settings;
  const inWindow = useInWindow();
  const [browse, setBrowse] = useState(false);
  // The file is sent by its content (browser) or by its path on the host
  // (window, REQ-UI-023).
  const [pending, setPending] = useState<{ name: string; content: string; path: string } | null>(null);
  const send = (p: { name: string; content: string; path: string }, overwrite: boolean) =>
    (p.path ? api.importPresetPath(p.path, overwrite) : api.importPreset(p.name, p.content, overwrite)).then(
      (ps) => {
        setPending(null);
        onImported(ps);
      },
      (e: unknown) => {
        if (e instanceof ApiRequestError && e.code === "CFG-E-PRESET-EXISTS") setPending(p);
        else onError(errorMessage(e));
      },
    );
  return (
    <div className={styles.form}>
      {inWindow ? (
        <Button size={32} onClick={() => setBrowse(true)}>
          {t.importPreset}
        </Button>
      ) : (
        <label className={styles.importButton}>
          {t.importPreset}
          <input
            type="file"
            accept=".toml,application/toml,text/plain"
            className={styles.fileInput}
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (file)
                void file.text().then((content) => send({ name: file.name, content, path: "" }, false));
            }}
          />
        </label>
      )}
      {browse && (
        <FileBrowserDialog
          title={strings.files.openPreset}
          start=""
          folders={false}
          onClose={() => setBrowse(false)}
          onChoose={(path) => {
            setBrowse(false);
            void send({ name: path.replace(/^.*\//, ""), content: "", path }, false);
          }}
        />
      )}
      {pending && (
        <Callout variant="warning">
          {t.importReplace(pending.name)}{" "}
          <Button size={32} onClick={() => void send(pending, true)}>
            {t.replace}
          </Button>
        </Callout>
      )}
    </div>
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
  const inWindow = useInWindow();
  const [saving, setSaving] = useState(false);
  return (
    <li className={styles.item}>
      {saving && (
        <SaveFileDialog
          what={t.savePreset(p.name)}
          save={(path, overwrite) => api.exportPresetTo(p.name, path, overwrite)}
          onClose={() => setSaving(false)}
        />
      )}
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
        {inWindow ? (
          <Button size={32} title={t.exportPresetHintWindow} onClick={() => setSaving(true)}>
            {t.exportPreset}
          </Button>
        ) : (
          <a
            className={styles.linkButton}
            href={api.presetFileUrl(p.name)}
            download
            title={t.exportPresetHint}
          >
            {t.exportPreset}
          </a>
        )}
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
