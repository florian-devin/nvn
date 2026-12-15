import type { CompareOptions, Preset } from "../api/types.gen";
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
  const t = strings.load.options.origin;
  const key = optionKeys[field] ?? String(field);
  if (options.preset === initial.preset && same(options[field], initial[field])) {
    const o = origins[key];
    return o ? t.setBy(o) : t.builtin;
  }
  const preset = presets.find((p) => p.name === options.preset);
  if (preset && same(options[field], preset.options[field])) return t.setBy(`preset “${preset.name}”`);
  return t.ui;
}
