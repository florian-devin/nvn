import { useEffect, useState } from "react";
import { api } from "../../api/client";
import type { CompareOptions, Preset, Side } from "../../api/types.gen";
import { optionsDiffer } from "../../app/App";
import {
  AddChip,
  Overline,
  RemovableChip,
  SegmentedControl,
  Switch,
  UnitInput,
} from "../../components/Controls";
import { Button } from "../../components/Button";
import { Icon } from "../../components/Icon";
import { optionOrigin } from "../../lib/origins";
import { withoutPair } from "../../lib/deviceMap";
import { pairedSection, type Libraries } from "./library";
import { strings } from "../../strings";
import styles from "./LoadScreen.module.css";

type NetNames = "exact" | "ports" | "auto";

/** Option keys of the boolean switches, so that Other options lines move into them. */
const switchKeys = [
  "ignore_instance_names",
  "match_model",
  "merge_caps",
  "merge_parallel_mos",
  "merge_series_r",
  "merge_series_mos",
] as const;

// The values Go's strconv.ParseBool accepts (the --set syntax).
const boolValues: Record<string, boolean> = {
  "1": true,
  t: true,
  T: true,
  true: true,
  TRUE: true,
  True: true,
  "0": false,
  f: false,
  F: false,
  false: false,
  FALSE: false,
  False: false,
};

/** The separators offered when adding one (specs/comparison/normalization.md#names). */
const separatorSuggestions = [".", "/", "_", ":", "|", "$"];

/** Reads a separator list as the --set syntax does (commas or spaces). */
function parseList(v: string): string[] {
  const out: string[] = [];
  for (const x of v.split(/[, ]+/)) if (x && !out.includes(x)) out.push(x);
  return out;
}

/**
 * Applies the Other options lines that set an option with its own control
 * (a switch, or the hierarchy separators) to that control and drops them,
 * so that a line never overrides a control without the control showing
 * it. It returns the options and the keys moved.
 */
export function absorbExtra(options: CompareOptions, lines: string[]): [CompareOptions, string[]] {
  const out: CompareOptions = { ...options };
  const moved: string[] = [];
  const extra = lines.filter((line) => {
    const i = line.indexOf("=");
    if (i < 0) return true;
    const key = line.slice(0, i).trim() as (typeof switchKeys)[number];
    if ((key as string) === "path_separators") {
      out.path_separators = parseList(line.slice(i + 1));
      if (!moved.includes(key)) moved.push(key);
      return false;
    }
    const value = boolValues[line.slice(i + 1).trim()];
    if (!switchKeys.includes(key) || value === undefined) return true;
    out[key] = value;
    if (!moved.includes(key)) moved.push(key);
    return false;
  });
  return [{ ...out, extra }, moved];
}
type Hierarchy = "flatten" | "per_subckt";

/** Comparison options card (specs/ui/screens/load-and-configure.md#comparison-options). */
export function OptionsCard({
  options,
  initial,
  origins,
  presets,
  sides,
  library,
  onChange,
}: {
  options: CompareOptions;
  initial: CompareOptions;
  origins: Record<string, string>;
  presets: Preset[];
  sides: { a: Side; b: Side };
  /** The sections of both sides in library mode. */
  library?: Libraries;
  onChange: (o: CompareOptions) => void;
}) {
  const t = strings.load.options;
  // Each control shows the layer that set its value as a tooltip (REQ-CFG-001).
  const origin = (f: keyof CompareOptions) => {
    const o = optionOrigin(f, options, initial, origins, presets);
    return { title: o, "data-origin": o };
  };
  const set = <K extends keyof CompareOptions>(k: K, v: CompareOptions[K]) =>
    onChange({ ...options, [k]: v });
  const preset = presets.find((p) => p.name === options.preset);
  const modified = preset ? optionsDiffer({ ...preset.options, preset: options.preset }, options) : false;
  // Per subcircuit needs subcircuits on both sides (REQ-CMP-021).
  // Without a top cell, every cell is compared by name, flat cells
  // included (REQ-CMP-022).
  const noTopSides = (["a", "b"] as const)
    .filter((s) => sides[s].summary?.no_top)
    .map((s) => s.toUpperCase());
  const allCellsNote = noTopSides.length
    ? t.allCells(noTopSides.length === 2 ? "A and B have" : `${noTopSides[0]} has`)
    : undefined;
  const flatSides = noTopSides.length
    ? []
    : (["a", "b"] as const).filter((s) => sides[s].summary?.flat).map((s) => s.toUpperCase());
  const flatReason = flatSides.length
    ? t.perSubcktFlat(flatSides.length === 2 ? "A and B are" : `${flatSides[0]} is`)
    : undefined;
  const separators = options.path_separators ?? [".", "/"];
  const paramSuggestions = [
    "w",
    "l",
    "nf",
    "m",
    "ad",
    "as",
    "pd",
    "ps",
    "nrd",
    "nrs",
    "sa",
    "sb",
    "sd",
    "r",
    "c",
  ];

  return (
    <section className={styles.options} aria-labelledby="options-title">
      <header className={styles.optionsHead}>
        <h2 id="options-title" className={styles.cardTitle}>
          {t.title}
        </h2>
        <label className={styles.presetField}>
          <span>{t.preset}</span>
          <select
            value={options.preset}
            onChange={(e) => {
              const p = presets.find((x) => x.name === e.target.value);
              if (p)
                onChange({
                  ...p.options,
                  exclude: options.exclude,
                  extra: options.extra,
                  // A preset with manual pairs brings them; otherwise the
                  // pairs made for these netlists stay.
                  device_map: p.options.device_map?.length ? p.options.device_map : options.device_map,
                });
            }}
          >
            {[
              { label: t.builtinPresets, list: presets.filter((p) => !p.user) },
              { label: t.userPresets, list: presets.filter((p) => p.user) },
            ]
              .filter((g) => g.list.length > 0)
              .map((g) => (
                <optgroup key={g.label} label={g.label}>
                  {g.list.map((p) => (
                    <option key={p.name} value={p.name} title={p.description}>
                      {p.name}
                      {p.name === options.preset && modified ? ` ${t.modified}` : ""}
                    </option>
                  ))}
                </optgroup>
              ))}
          </select>
        </label>
      </header>
      <div className={styles.columns}>
        {library && (
          <LibraryColumns options={options} library={library} origin={origin} onChange={onChange} />
        )}
        {!library && (
          <>
            <div className={styles.column}>
              <Overline>{t.matching}</Overline>
              <div {...origin("ignore_instance_names")}>
                <Switch
                  label={t.ignoreNames}
                  hint={t.ignoreNamesHint}
                  checked={options.ignore_instance_names}
                  onChange={(v) => set("ignore_instance_names", v)}
                />
              </div>
              <div {...origin("match_model")}>
                <Switch
                  label={t.matchModel}
                  hint={t.matchModelHint}
                  checked={options.match_model ?? true}
                  onChange={(v) => set("match_model", v)}
                />
              </div>
              <div className={styles.field} {...origin("net_names")}>
                <span className={styles.fieldLabel}>{t.netNames}</span>
                <SegmentedControl<NetNames>
                  label={t.netNames}
                  value={options.net_names as NetNames}
                  segments={(["exact", "ports", "auto"] as const).map((v) => ({
                    value: v,
                    label: t.netNameChoices[v],
                  }))}
                  onChange={(v) => set("net_names", v)}
                />
                <span className={styles.hint}>{t.netNameHints[options.net_names as NetNames]}</span>
              </div>
              <div className={styles.field} {...origin("path_separators")}>
                <span className={styles.fieldLabel}>{t.separators}</span>
                <div className={styles.chipRow}>
                  {separators.map((p) => (
                    <RemovableChip
                      key={p}
                      label={p}
                      onRemove={() =>
                        set(
                          "path_separators",
                          separators.filter((x) => x !== p),
                        )
                      }
                    />
                  ))}
                  <AddChip
                    label={t.addSeparator}
                    inputLabel={t.addSeparatorLabel}
                    suggestions={separatorSuggestions.filter((p) => !separators.includes(p))}
                    onAdd={(v) => {
                      const add = parseList(v).filter((p) => !separators.includes(p));
                      if (add.length) set("path_separators", [...separators, ...add]);
                    }}
                  />
                </div>
                <span className={styles.hint}>{t.separatorsHint}</span>
              </div>
              <div className={styles.field} {...origin("hierarchy")}>
                <span className={styles.fieldLabel}>{t.hierarchy}</span>
                <SegmentedControl<Hierarchy>
                  label={t.hierarchy}
                  value={options.hierarchy as Hierarchy}
                  segments={[
                    { value: "flatten", label: t.hierarchyChoices.flatten },
                    {
                      value: "per_subckt",
                      label: t.hierarchyChoices.per_subckt,
                      disabled: !!flatReason,
                      reason: flatReason,
                    },
                  ]}
                  onChange={(v) => set("hierarchy", v)}
                />
                {options.hierarchy === "per_subckt" && flatReason && (
                  <span className={styles.hint}>{flatReason}</span>
                )}
                {allCellsNote && <span className={styles.hint}>{allCellsNote}</span>}
              </div>
              {(options.device_map?.length ?? 0) > 0 && (
                <div className={styles.field} {...origin("device_map")}>
                  <span className={styles.fieldLabel}>{t.deviceMap}</span>
                  <div className={styles.chipRow}>
                    {options.device_map!.map((p) => (
                      <RemovableChip
                        key={`${p.a}\u0000${p.b}`}
                        label={`${p.a} ↔ ${p.b}`}
                        onRemove={() => set("device_map", withoutPair(options.device_map, p))}
                      />
                    ))}
                    <Button variant="ghost" size={32} onClick={() => set("device_map", [])}>
                      {t.clearPairs}
                    </Button>
                  </div>
                  <span className={styles.hint}>{t.deviceMapHint}</span>
                </div>
              )}
            </div>
            <div className={styles.column}>
              <Overline>{t.reduction}</Overline>
              <div {...origin("fold_parasitics")}>
                <Switch
                  label={t.fold}
                  hint={t.foldHint}
                  checked={options.fold_parasitics}
                  onChange={(v) => set("fold_parasitics", v)}
                />
              </div>
              <div {...origin("merge_caps")}>
                <Switch
                  label={t.mergeCaps}
                  hint={t.mergeCapsHint}
                  checked={options.merge_caps}
                  onChange={(v) => set("merge_caps", v)}
                />
              </div>
              <div {...origin("merge_parallel_mos")}>
                <Switch
                  label={t.mergeMos}
                  hint={t.mergeMosHint}
                  checked={options.merge_parallel_mos}
                  onChange={(v) => set("merge_parallel_mos", v)}
                />
              </div>
              <div {...origin("merge_series_r")}>
                <Switch
                  label={t.mergeR}
                  hint={t.mergeRHint}
                  checked={options.merge_series_r}
                  onChange={(v) => set("merge_series_r", v)}
                />
              </div>
              <div {...origin("merge_series_mos")}>
                <Switch
                  label={t.mergeStacks}
                  hint={t.mergeStacksHint}
                  checked={options.merge_series_mos}
                  onChange={(v) => set("merge_series_mos", v)}
                />
              </div>
              <div {...origin("min_cap")}>
                <UnitInput
                  label={t.minCap}
                  value={options.min_cap}
                  scale={1e-15}
                  unit="fF"
                  onChange={(v) => set("min_cap", v)}
                />
              </div>
            </div>
          </>
        )}
        <div className={styles.column}>
          <Overline>{t.parameters}</Overline>
          <div {...origin("tolerance")}>
            <UnitInput
              label={t.tolerance}
              value={options.tolerance}
              scale={0.01}
              unit="%"
              max={1}
              onChange={(v) => set("tolerance", v)}
            />
          </div>
          <div className={styles.field} {...origin("ignore_params")}>
            <span className={styles.fieldLabel}>{t.ignored}</span>
            <div className={styles.chipRow}>
              {options.ignore_params.map((p) => (
                <RemovableChip
                  key={p}
                  label={p}
                  onRemove={() =>
                    set(
                      "ignore_params",
                      options.ignore_params.filter((x) => x !== p),
                    )
                  }
                />
              ))}
              <AddChip
                label={t.addParam}
                inputLabel={t.addParamLabel}
                suggestions={paramSuggestions.filter((p) => !options.ignore_params.includes(p))}
                onAdd={(v) => {
                  const p = v.toLowerCase();
                  if (!options.ignore_params.includes(p)) set("ignore_params", [...options.ignore_params, p]);
                }}
              />
            </div>
          </div>
          <p className={styles.note}>{t.note}</p>
        </div>
      </div>
      <Advanced options={options} library={!!library} onChange={onChange} />
    </section>
  );
}

/** Advanced options: scope filters (validated as you type) and KEY = VALUE lines. */
function Advanced({
  options,
  library,
  onChange,
}: {
  options: CompareOptions;
  library: boolean;
  onChange: (o: CompareOptions) => void;
}) {
  const tl = strings.library.load;
  const t = strings.load.options;
  const [open, setOpen] = useState(options.exclude.length > 0 || options.extra.length > 0);
  const [exclude, setExclude] = useState(options.exclude.join("\n"));
  const [extra, setExtra] = useState(options.extra.join("\n"));
  const [errors, setErrors] = useState<string[]>([]);
  const [moved, setMoved] = useState<string[]>([]);
  const [prev, setPrev] = useState(options);
  if (prev.exclude !== options.exclude || prev.extra !== options.extra) {
    setPrev(options);
    setExclude(options.exclude.join("\n"));
    setExtra(options.extra.join("\n"));
  }
  useEffect(() => {
    const lines = exclude.split("\n").filter((l) => l.trim());
    const timer = setTimeout(() => {
      Promise.all(lines.map((q) => api.validate("scope", q, ""))).then(
        (rs) =>
          setErrors(
            rs.flatMap((r, i) => (r.ok ? [] : r.errors.map((e) => `${lines[i] ?? ""}: ${e.message}`))),
          ),
        () => setErrors([]),
      );
    }, 250);
    return () => clearTimeout(timer);
  }, [exclude]);
  return (
    <details className={styles.advanced} open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <Icon name={open ? "chevronDown" : "chevronRight"} size={14} />
        {t.advanced}
      </summary>
      <div className={styles.advancedBody}>
        <Switch
          label={tl.switch}
          hint={tl.switchHint}
          checked={library}
          onChange={(v) => onChange({ ...options, compare_mode: v ? "libraries" : "netlists" })}
        />
        <label className={styles.selectField}>
          <span>{t.exclude}</span>
          <span className={styles.hint}>{t.excludeHint}</span>
          <textarea
            className={styles.textarea}
            rows={3}
            spellCheck={false}
            value={exclude}
            aria-invalid={errors.length > 0}
            onChange={(e) => setExclude(e.target.value)}
            onBlur={() => onChange({ ...options, exclude: exclude.split("\n").filter((l) => l.trim()) })}
          />
        </label>
        {errors.map((e) => (
          <p key={e} className={styles.fieldError} role="alert">
            {e}
          </p>
        ))}
        <label className={styles.selectField}>
          <span>{t.extra}</span>
          <span className={styles.hint}>{t.extraHint}</span>
          <textarea
            className={styles.textarea}
            rows={3}
            spellCheck={false}
            value={extra}
            onChange={(e) => setExtra(e.target.value)}
            onBlur={() => {
              const [next, keys] = absorbExtra(
                options,
                extra.split("\n").filter((l) => l.trim()),
              );
              setMoved(keys);
              onChange(next);
            }}
          />
        </label>
        {moved.length > 0 && <p className={styles.hint}>{t.extraMoved(moved.join(", "))}</p>}
      </div>
    </details>
  );
}

/** Model map lines ("a = b") as written in the text area. */
function formatMap(m: Record<string, string> | undefined): string {
  return Object.entries(m ?? {})
    .map(([k, v]) => `${k} = ${v}`)
    .join("\n");
}

export function parseMap(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const i = line.indexOf("=");
    if (i < 0) continue;
    const k = line.slice(0, i).trim();
    const v = line.slice(i + 1).trim();
    if (k && v) out[k] = v;
  }
  return out;
}

/**
 * The Sections and Models columns of the options card in library mode
 * (specs/ui/screens/models.md#load-screen-in-library-mode).
 */
function LibraryColumns({
  options,
  library,
  origin,
  onChange,
}: {
  options: CompareOptions;
  library: Libraries;
  origin: (f: keyof CompareOptions) => { title: string; "data-origin": string };
  onChange: (o: CompareOptions) => void;
}) {
  const tl = strings.library.load;
  const namesA = (library.a?.sections ?? []).map((x) => x.name);
  const namesB = (library.b?.sections ?? []).map((x) => x.name);
  const map = options.section_map ?? {};
  const chosen = options.sections ?? [];
  const paired = new Set(namesA.map((n) => pairedSection(n, map, namesB)).filter(Boolean));
  const onlyB = namesB.filter((n) => !paired.has(n));
  const [modelMap, setModelMap] = useState(formatMap(options.model_map));
  const [prevMap, setPrevMap] = useState(options.model_map);
  if (prevMap !== options.model_map) {
    setPrevMap(options.model_map);
    setModelMap(formatMap(options.model_map));
  }
  const binParams = options.bin_range_params ?? [];
  // section_map pairs sections; it cannot unpair one (leave a section
  // out with its Compare checkbox instead).
  const setPair = (a: string, b: string) => {
    if (!b) return;
    const next = { ...map };
    // A pair by name needs no map entry.
    if (b === a) delete next[a];
    else next[a] = b;
    onChange({ ...options, section_map: next });
  };
  const toggle = (a: string) => {
    const cur = chosen.length ? chosen : namesA;
    let next = cur.includes(a) ? cur.filter((x) => x !== a) : [...cur, a];
    if (next.length === namesA.length) next = [];
    onChange({ ...options, sections: namesA.filter((n) => next.includes(n)) });
  };
  return (
    <>
      <div className={styles.column} {...origin("section_map")}>
        <Overline>{tl.sections}</Overline>
        <table className={styles.sectionTable} aria-label={tl.sections}>
          <thead>
            <tr>
              <th scope="col">{tl.mapCols.use}</th>
              <th scope="col">{tl.mapCols.a}</th>
              <th scope="col">{tl.mapCols.b}</th>
            </tr>
          </thead>
          <tbody>
            {namesA.map((a) => {
              const b = pairedSection(a, map, namesB);
              return (
                <tr key={a}>
                  <td>
                    <input
                      type="checkbox"
                      aria-label={`${tl.mapCols.use} ${a}`}
                      checked={chosen.length === 0 || chosen.includes(a)}
                      onChange={() => toggle(a)}
                    />
                  </td>
                  <td className={styles.mono}>{a}</td>
                  <td>
                    <select
                      className={styles.monoSelect}
                      aria-label={`${tl.mapCols.b} ${a}`}
                      value={b}
                      onChange={(e) => setPair(a, e.target.value)}
                    >
                      {!b && (
                        <option value="" disabled>
                          {tl.unpaired}
                        </option>
                      )}
                      {namesB.map((n) => (
                        <option key={n} value={n}>
                          {n}
                        </option>
                      ))}
                    </select>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {onlyB.length > 0 && <span className={styles.hint}>{tl.onlyB(onlyB.join(", "))}</span>}
        <span className={styles.hint}>{tl.sectionsHint}</span>
      </div>
      <div className={styles.column}>
        <Overline>{tl.models}</Overline>
        <label className={styles.selectField} {...origin("model_map")}>
          <span>{tl.modelMap}</span>
          <span className={styles.hint}>{tl.modelMapHint}</span>
          <textarea
            className={styles.textarea}
            rows={3}
            spellCheck={false}
            value={modelMap}
            onChange={(e) => setModelMap(e.target.value)}
            onBlur={() => onChange({ ...options, model_map: parseMap(modelMap) })}
          />
        </label>
        <div className={styles.field} {...origin("bin_range_params")}>
          <span className={styles.fieldLabel}>{tl.binRange}</span>
          <div className={styles.chipRow}>
            {binParams.map((p) => (
              <RemovableChip
                key={p}
                label={p}
                onRemove={() =>
                  onChange({
                    ...options,
                    bin_range_params: binParams.filter((x) => x !== p),
                  })
                }
              />
            ))}
            <AddChip
              label={tl.addBinParam}
              inputLabel={tl.addBinParamLabel}
              suggestions={["lmin", "lmax", "wmin", "wmax", "nfinmin", "nfinmax", "nfmin", "nfmax"].filter(
                (p) => !binParams.includes(p),
              )}
              onAdd={(v) => {
                const add = parseList(v.toLowerCase()).filter((p) => !binParams.includes(p));
                if (add.length) onChange({ ...options, bin_range_params: [...binParams, ...add] });
              }}
            />
          </div>
          {binParams.length === 0 && <span className={styles.hint}>{tl.binRangeDefault}</span>}
        </div>
        <div {...origin("compare_section_params")}>
          <Switch
            label={tl.sectionParams}
            hint={tl.sectionParamsHint}
            checked={options.compare_section_params ?? true}
            onChange={(v) => onChange({ ...options, compare_section_params: v })}
          />
        </div>
      </div>
    </>
  );
}
