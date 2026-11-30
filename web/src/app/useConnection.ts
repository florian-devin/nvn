import { useEffect, useRef, useState } from "react";
import { api } from "../api/client";

/** State of the link to the nvn process. */
export type Connection = "connecting" | "open" | "lost";

/** Server-sent events of the session (specs/api/http-api.md). */
export const eventNames = ["job.progress", "job.done", "job.failed", "side.changed", "run.updated"] as const;
export type EventName = (typeof eventNames)[number];

/**
 * Keeps one server-sent events connection open while the tab is open. The
 * server counts open streams as connected tabs (idle timeout); a dropped
 * stream means nvn is not running anymore. Session events go to onEvent.
 */
export function useConnection(
  enabled: boolean,
  onEvent?: (name: EventName, data: unknown) => void,
): Connection {
  const [state, setState] = useState<Connection>("connecting");
  const handler = useRef(onEvent);
  useEffect(() => {
    handler.current = onEvent;
  });
  useEffect(() => {
    if (!enabled) return;
    const source = new EventSource(api.eventsUrl);
    source.onopen = () => setState("open");
    source.addEventListener("heartbeat", () => setState("open"));
    for (const name of eventNames) {
      source.addEventListener(name, (e: Event) => {
        try {
          handler.current?.(name, JSON.parse((e as MessageEvent<string>).data));
        } catch {
          // Malformed event: ignore.
        }
      });
    }
    source.onerror = () => setState("lost");
    return () => source.close();
  }, [enabled]);
  return state;
}
