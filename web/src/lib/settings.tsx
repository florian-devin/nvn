import { createContext, useContext } from "react";
import type { Settings } from "../api/types.gen";

/** The user settings and a setter, shared by the screens. */
export interface SettingsState {
  settings: Settings;
  setSettings: (s: Settings) => void;
}

export const defaultSettings: Settings = {
  config_file: "",
  editable: false,
  default_preset: "",
  page_size: 100,
  idle_timeout: "15m",
  filters: [],
  error: "",
};

export const SettingsContext = createContext<SettingsState>({
  settings: defaultSettings,
  setSettings: () => {},
});

/** The user settings (specs/ui/screens/settings.md). */
export function useSettings(): SettingsState {
  return useContext(SettingsContext);
}

/** Saved filters use "subcircuits" where the tabs say "subckts". */
export function filterView(tab: string): string {
  return tab === "subckts" ? "subcircuits" : tab;
}
