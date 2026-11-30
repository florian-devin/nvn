import type { RunSummary } from "../../api/types.gen";
import type { TabId, ViewState } from "../../lib/nav";

/** Props shared by the result tabs. */
export interface ViewProps {
  run: RunSummary;
  /** The tab's view state, also written in the URL fragment. */
  view: ViewState;
  /** Replaces the tab's view state (no new history entry). */
  onView: (v: ViewState) => void;
  /** Opens another tab with a view state (cross-link, new history entry). */
  go: (tab: TabId, view: ViewState) => void;
  onError: (m: string) => void;
}
