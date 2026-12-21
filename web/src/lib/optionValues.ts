import type { CompareOptions } from "../api/types.gen";
import { parseValue } from "./format";

/**
 * The control of a comparison option. Every option is read and written in
 * the text form of --set, whether it has its own field in CompareOptions
 * or is in its values.
 */
export type Control =
  | { kind: "switch" }
  | { kind: "choice"; choices: readonly string[] }
  /** A percentage; with same, it can follow Relative tolerance ("same"). */
  | { kind: "percent"; same?: boolean }
  | { kind: "number"; unit: string; scale: number; min?: number; max?: number; integer?: boolean }
  | { kind: "list"; suggestions?: readonly string[]; lower?: boolean }
  /** NAME = VALUE lines. An ordered list keeps the order of its lines. */
  | { kind: "pairs"; example: string; value?: (v: string) => boolean; ordered?: boolean }
  | { kind: "queries" };

const isPercent = (v: string) => /^\+?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?\s*%?$/i.test(v);
const isNumber = (v: string) => !v.endsWith("%") && parseValue(v) !== null;
const isPositive = (v: string) => isNumber(v) && !v.startsWith("-");

const onOff: Control = { kind: "switch" };
const names = (...suggestions: string[]): Control => ({ kind: "list", suggestions });
const map = (example: string, value?: (v: string) => boolean): Control => ({ kind: "pairs", example, value });
const farads: Control = { kind: "number", unit: "fF", scale: 1e-15 };

/** Every comparison option (specs/config/presets-and-config.md#comparison-options). */
export const controls = {
  compare_mode: { kind: "choice", choices: ["auto", "netlists", "libraries"] },
  exclude: { kind: "queries" },
  exclude_sources: onOff,

  ignore_instance_names: onOff,
  match_model: onOff,
  net_names: { kind: "choice", choices: ["exact", "ports", "auto"] },
  hierarchy: { kind: "choice", choices: ["flatten", "per_subckt"] },
  net_map: map("VDDA = VDD"),
  model_map: map("nch = nch_mac"),
  cell_map: map("inv = inverter"),
  device_map: { kind: "pairs", example: "MN12 = XI3.M0", ordered: true },
  partial_match_threshold: { kind: "number", unit: "0–1", scale: 1, max: 1 },

  name_case: { kind: "choice", choices: ["auto", "sensitive", "insensitive"] },
  path_separators: names(".", "/", "_", ":", "|", "$"),
  normalize_busbits: onOff,
  strip_bang: onOff,
  merge_ground_aliases: onOff,
  ground_aliases: names("0", "gnd", "gnd!", "vss", "vss!"),
  shorts: { kind: "pairs", example: "vss = vssa", ordered: true },

  parasitic_resistors: { kind: "choice", choices: ["fold", "keep"] },
  merge_caps: onOff,
  merge_parallel_mos: onOff,
  merge_series_mos: onOff,
  merge_series_r: onOff,
  merge_parallel_r: onOff,
  drop_shorted_devices: onOff,
  min_cap: farads,

  mos_width_convention: { kind: "choice", choices: ["total", "per_finger"] },
  per_finger_models: names(),
  apply_scale: onOff,

  tolerance: { kind: "percent" },
  tolerance_per_param: map("w = 1%", isPercent),
  abs_tolerance_per_param: map("l = 1n", isPositive),
  ignore_params: { kind: "list", lower: true },
  compare_params: { kind: "list", suggestions: ["w", "l", "nf", "m", "r", "c"], lower: true },
  ignore_params_for: { kind: "pairs", example: "nch* = sa|sb", ordered: true },
  param_aliases: map("mos.width = w"),
  param_defaults: map("mos.nf = 1", isNumber),

  cap_tolerance: { kind: "percent", same: true },
  cap_abs_tolerance: farads,
  cap_ground_names: names("0", "gnd", "gnd!", "vss", "vss!"),
  top_contributors: { kind: "number", unit: "caps", scale: 1, min: 1, integer: true },

  res_tolerance: { kind: "percent", same: true },
  res_abs_tolerance: { kind: "number", unit: "Ω", scale: 1 },

  compare_settings: onOff,
  compare_library_params: onOff,
  option_map: map("reltol = rel_tol"),
  ignore_options: names("post", "probe", "list", "node"),
  ignore_global_params: names(),

  model_cards: { kind: "choice", choices: ["ignore", "flag", "mismatch"] },
  sections: names(),
  section_map: map("tt = typical"),
  bin_range_params: {
    kind: "list",
    suggestions: ["lmin", "lmax", "wmin", "wmax", "nfinmin", "nfinmax", "nfmin", "nfmax"],
    lower: true,
  },
  compare_section_params: onOff,
  model_param_defaults: {
    kind: "pairs",
    example: "nch* = vth0:0.4|k2:0",
    ordered: true,
    value: (v) => v.split("|").every((x) => /^[^:]+:[^:]+$/.test(x) && isNumber(x.slice(x.indexOf(":") + 1))),
  },
} satisfies Record<string, Control>;

export type OptionKey = keyof typeof controls;

export function isOptionKey(k: string): k is OptionKey {
  return Object.prototype.hasOwnProperty.call(controls, k);
}

export type OptionGroup =
  "scope" | "matching" | "names" | "reduction" | "mos" | "params" | "caps" | "res" | "settings" | "models";

/** The groups of the Advanced section, by domain. */
export const groups: { id: OptionGroup; keys: OptionKey[] }[] = [
  { id: "scope", keys: ["compare_mode", "exclude_sources", "exclude"] },
  {
    id: "matching",
    keys: [
      "ignore_instance_names",
      "match_model",
      "net_names",
      "partial_match_threshold",
      "net_map",
      "model_map",
      "cell_map",
      "device_map",
    ],
  },
  {
    id: "names",
    keys: [
      "name_case",
      "path_separators",
      "normalize_busbits",
      "strip_bang",
      "merge_ground_aliases",
      "ground_aliases",
      "shorts",
    ],
  },
  {
    id: "reduction",
    keys: [
      "parasitic_resistors",
      "merge_caps",
      "merge_parallel_mos",
      "merge_series_mos",
      "merge_series_r",
      "merge_parallel_r",
      "drop_shorted_devices",
      "min_cap",
    ],
  },
  { id: "mos", keys: ["mos_width_convention", "per_finger_models", "apply_scale"] },
  {
    id: "params",
    keys: [
      "tolerance_per_param",
      "abs_tolerance_per_param",
      "compare_params",
      "ignore_params_for",
      "param_aliases",
      "param_defaults",
    ],
  },
  { id: "caps", keys: ["cap_tolerance", "cap_abs_tolerance", "cap_ground_names", "top_contributors"] },
  { id: "res", keys: ["res_tolerance", "res_abs_tolerance"] },
  {
    id: "settings",
    keys: [
      "compare_settings",
      "compare_library_params",
      "ignore_options",
      "ignore_global_params",
      "option_map",
    ],
  },
  {
    id: "models",
    keys: [
      "model_cards",
      "sections",
      "section_map",
      "bin_range_params",
      "compare_section_params",
      "model_param_defaults",
    ],
  },
];

/** Options with a control in the columns above the Advanced section. */
export const columnKeys: Record<"netlists" | "libraries", OptionKey[]> = {
  netlists: [
    "ignore_instance_names",
    "match_model",
    "net_names",
    "path_separators",
    "hierarchy",
    "parasitic_resistors",
    "merge_caps",
    "merge_parallel_mos",
    "merge_series_r",
    "merge_series_mos",
    "min_cap",
    "tolerance",
    "ignore_params",
  ],
  // A library comparison is always per subcircuit: hierarchy has no effect.
  libraries: [
    "hierarchy",
    "sections",
    "section_map",
    "model_map",
    "bin_range_params",
    "compare_section_params",
    "tolerance",
    "ignore_params",
  ],
};

// The values Go's strconv.ParseBool accepts (the --set syntax).
const boolValues: Record<string, string> = {};
for (const x of ["1", "t", "T", "true", "TRUE", "True"]) boolValues[x] = "true";
for (const x of ["0", "f", "F", "false", "FALSE", "False"]) boolValues[x] = "false";

/** Reads a list as the --set syntax does (commas or spaces). */
export function parseList(v: string): string[] {
  return [...new Set(v.split(/[, ]+/).filter(Boolean))];
}

/** A fraction as a percentage: 0.005 is "0.5%". */
export function percentText(v: number): string {
  return `${Number((v * 100).toPrecision(12))}%`;
}

/** The fraction of a percentage text ("0.5%" or "0.005"). */
export function percentValue(text: string): number {
  const v = parseFloat(text);
  return text.trim().endsWith("%") ? Number((v / 100).toPrecision(12)) : v;
}

/** The items of a pairs text, "a=b" each; null when one is not a pair. */
export function parsePairs(text: string, c: Extract<Control, { kind: "pairs" }>): string[] | null {
  const items = text
    .split(/[,\n]/)
    .map((x) => x.trim().replace(/\s*=\s*/, "="))
    .filter(Boolean);
  for (const x of items) {
    const i = x.indexOf("=");
    if (i < 1 || i === x.length - 1 || /\s/.test(x)) return null;
    if (c.value && !c.value(x.slice(i + 1))) return null;
  }
  return c.ordered ? items : [...items].sort();
}

/** The normal text form of an option's value; null when it is not valid. */
export function normalText(key: OptionKey, text: string): string | null {
  const c: Control = controls[key];
  const v = text.trim();
  switch (c.kind) {
    case "switch":
      return boolValues[v] ?? null;
    case "choice":
      return c.choices.includes(v) ? v : null;
    case "percent":
      if (c.same && v === "same") return v;
      return isPercent(v) ? percentText(percentValue(v)) : null;
    case "number": {
      const n = isNumber(v) ? parseValue(v)!.value : NaN;
      const ok = n >= (c.min ?? 0) && n <= (c.max ?? Infinity) && (!c.integer || Number.isInteger(n));
      return ok ? String(n) : null;
    }
    case "list":
      return parseList(c.lower ? v.toLowerCase() : v).join(",");
    case "pairs":
      return parsePairs(v, c)?.join(",") ?? null;
    case "queries":
      return v
        .split(";")
        .map((q) => q.trim())
        .filter(Boolean)
        .join(";");
  }
}

const splitPairs = (text: string) =>
  text
    .split(",")
    .filter(Boolean)
    .map((x) => [x.slice(0, x.indexOf("=")), x.slice(x.indexOf("=") + 1)] as const);
const joinMap = (m: Record<string, string> | undefined) =>
  Object.entries(m ?? {})
    .map(([k, v]) => `${k}=${v}`)
    .sort()
    .join(",");

type Field = { get: (o: CompareOptions) => string; set: (v: string) => Partial<CompareOptions> };

/** The options with their own field in CompareOptions; the others are in its values. */
const fields: Partial<Record<OptionKey, Field>> = {
  parasitic_resistors: {
    get: (o) => (o.fold_parasitics ? "fold" : "keep"),
    set: (v) => ({ fold_parasitics: v === "fold" }),
  },
  compare_mode: { get: (o) => o.compare_mode || "auto", set: (v) => ({ compare_mode: v }) },
  net_names: { get: (o) => o.net_names, set: (v) => ({ net_names: v }) },
  hierarchy: { get: (o) => o.hierarchy, set: (v) => ({ hierarchy: v }) },
  tolerance: { get: (o) => percentText(o.tolerance), set: (v) => ({ tolerance: percentValue(v) }) },
  min_cap: { get: (o) => String(o.min_cap), set: (v) => ({ min_cap: Number(v) }) },
  exclude: { get: (o) => o.exclude.join(";"), set: (v) => ({ exclude: v.split(";").filter(Boolean) }) },
  device_map: {
    get: (o) => (o.device_map ?? []).map((p) => `${p.a}=${p.b}`).join(","),
    set: (v) => ({ device_map: splitPairs(v).map(([a, b]) => ({ a, b })) }),
  },
  ignore_params_for: {
    get: (o) => o.ignore_params_for.map((m) => `${m.model}=${m.params.join("|")}`).join(","),
    set: (v) => ({
      ignore_params_for: splitPairs(v).map(([model, ps]) => ({
        model,
        params: ps.split("|").filter(Boolean),
      })),
    }),
  },
};
for (const k of [
  "ignore_instance_names",
  "match_model",
  "merge_caps",
  "merge_parallel_mos",
  "merge_series_r",
  "merge_series_mos",
  "compare_section_params",
] as const)
  // The two optional switches (match_model, compare_section_params) are on by default.
  fields[k] = { get: (o) => String(o[k] ?? true), set: (v) => ({ [k]: v === "true" }) };
for (const k of ["path_separators", "ignore_params", "sections", "bin_range_params"] as const)
  fields[k] = { get: (o) => (o[k] ?? []).join(","), set: (v) => ({ [k]: v.split(",").filter(Boolean) }) };
for (const k of ["model_map", "section_map"] as const)
  fields[k] = { get: (o) => joinMap(o[k]), set: (v) => ({ [k]: Object.fromEntries(splitPairs(v)) }) };

/** The text of an option's value. */
export function getOption(o: CompareOptions, key: OptionKey): string {
  return fields[key]?.get(o) ?? o.values?.[key] ?? "";
}

/** The options with one of them set from its normal text (normalText). */
export function setOption(o: CompareOptions, key: OptionKey, text: string): CompareOptions {
  const f = fields[key];
  return f ? { ...o, ...f.set(text) } : { ...o, values: { ...o.values, [key]: text } };
}

/**
 * The options after a change of preset: those of the preset, with what was
 * set by hand in the Advanced section (a value other than base's, the
 * options that the previous preset gave) and the Other options lines.
 */
export function withPreset(
  options: CompareOptions,
  base: CompareOptions | undefined,
  preset: CompareOptions,
  mode: "netlists" | "libraries",
): CompareOptions {
  let out: CompareOptions = { ...preset, exclude: options.exclude, extra: options.extra };
  for (const { keys } of groups)
    for (const k of keys) {
      if (k === "exclude" || columnKeys[mode].includes(k)) continue;
      const v = getOption(options, k);
      // A preset with manual pairs brings them; otherwise the pairs made
      // for these netlists stay.
      const keep = k === "device_map" ? !preset.device_map?.length : base && v !== getOption(base, k);
      if (keep) out = setOption(out, k, v);
    }
  return out;
}

/**
 * Moves the KEY = VALUE lines of Other options into the controls of their
 * options, so that a line never overrides a control without the control
 * showing it. It returns the options and the keys moved; comments and
 * lines that are not valid stay.
 */
export function absorbExtra(options: CompareOptions, lines: string[]): [CompareOptions, string[]] {
  let out = options;
  const moved: string[] = [];
  const extra = lines.filter((line) => {
    const i = line.indexOf("=");
    const key = line.slice(0, Math.max(i, 0)).trim();
    if (!isOptionKey(key)) return true;
    let v = normalText(key, line.slice(i + 1));
    if (v === null) return true;
    if (key === "param_defaults") {
      // --set adds to the defaults (specs/config/presets-and-config.md).
      const all = new Map([...splitPairs(getOption(out, key)), ...splitPairs(v)]);
      v = [...all].map(([k, x]) => `${k}=${x}`).join(",");
    }
    out = setOption(out, key, v);
    if (!moved.includes(key)) moved.push(key);
    return false;
  });
  return [{ ...out, extra }, moved];
}
