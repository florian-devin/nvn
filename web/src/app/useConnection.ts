import { useEffect, useState } from "react";
import { api } from "../api/client";

/** State of the link to the nvn process. */
export type Connection = "connecting" | "open" | "lost";

/**
 * Keeps one server-sent events connection open while the tab is open. The
 * server counts open streams as connected tabs (idle timeout); a dropped
 * stream means nvn is not running anymore.
 */
export function useConnection(enabled: boolean): Connection {
  const [state, setState] = useState<Connection>("connecting");
  useEffect(() => {
    if (!enabled) return;
    const source = new EventSource(api.eventsUrl);
    source.onopen = () => setState("open");
    source.addEventListener("heartbeat", () => setState("open"));
    source.onerror = () => setState("lost");
    return () => source.close();
  }, [enabled]);
  return state;
}
