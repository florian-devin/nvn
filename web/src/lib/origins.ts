import type { CompareOptions, Preset } from "../api/types.gen";
import { getOption, type OptionKey } from "./optionValues";
import { strings } from "../strings";

/** Option keys of the configuration (REQ-CFG-001) for the Load screen controls. */
export const optionKeys: Partial<Record<keyof CompareOptions, string>> = {
  ignore_instance_names: "ignore_instance_names",
  match_model: "match_model",
  path_separators: "path_separators",
  net_names: "net_names",
  hierarchy: "hierarchy",
  fold_parasitics: "parasitic_resistors",
  merge_caps: "merge_caps",
  merge_parallel_mos: "merge_parallel_mos",
  merge_series_r: "merge_series_r",
  merge_series_mos: "merge_series_mos",
  min_cap: "min_cap",
  tolerance: "tolerance",
  ignore_params: "ignore_params",
  exclude: "exclude",
};

function same(a: unknown, b: unknown): boolean {
  if (Array.isArray(a) && Array.isArray(b))
    return JSON.stringify([...a].sort()) === JSON.stringify([...b].sort());
  return JSON.stringify(a) === JSON.stringify(b);
}

/** The layer of a value, given its texts in the initial options and the preset. */
function layer(
  key: string,
  samePreset: boolean,
  isInitial: boolean,
  origins: Record<string, string>,
  preset: Preset | undefined,
  isPreset: boolean,
): string {
  const t = strings.load.options.origin;
  if (samePreset && isInitial) {
    const o = origins[key];
    return o ? t.setBy(o) : t.builtin;
  }
  if (preset && isPreset) return t.setBy(`preset “${preset.name}”`);
  return t.ui;
}

/**
 * The layer that set an option of the Load screen, for its tooltip
 * (REQ-CFG-001): the layer of the initial value while it is unchanged,
 * the selected preset when the value is the preset's, else the UI.
 */
export function optionOrigin(
  field: keyof CompareOptions,
  options: CompareOptions,
  initial: CompareOptions,
  origins: Record<string, string>,
  presets: Preset[],
): string {
  const preset = presets.find((p) => p.name === options.preset);
  return layer(
    optionKeys[field] ?? String(field),
    options.preset === initial.preset,
    same(options[field], initial[field]),
    origins,
    preset,
    !!preset && same(options[field], preset.options[field]),
  );
}

/** optionOrigin by option key, for the controls of the Advanced section. */
export function valueOrigin(
  key: OptionKey,
  options: CompareOptions,
  initial: CompareOptions,
  origins: Record<string, string>,
  presets: Preset[],
): string {
  const preset = presets.find((p) => p.name === options.preset);
  const text = getOption(options, key);
  return layer(
    key,
    options.preset === initial.preset,
    text === getOption(initial, key),
    origins,
    preset,
    !!preset && text === getOption(preset.options, key),
  );
}
