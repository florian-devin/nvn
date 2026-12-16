import { createContext, useContext } from "react";
import type { Client } from "../api/types.gen";

/**
 * What shows the page (GET /session `client`). nvn's embedded window has
 * no file chooser, download or drop from outside the page: files are
 * chosen and written on the host through nvn's file browser
 * (REQ-UI-023, specs/cli/embedded-window.md).
 */
export const ClientContext = createContext<Client>("browser");

/** Whether the page is shown in nvn's embedded window. */
export function useInWindow(): boolean {
  return useContext(ClientContext) === "window";
}
