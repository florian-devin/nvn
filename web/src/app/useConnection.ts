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
 * stream whose server no longer answers means nvn is not running anymore.
 * Session events go to onEvent.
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
    let source: EventSource | null = null;
    let closed = false;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let recheck: ReturnType<typeof setTimeout> | undefined;
    const connect = () => {
      source = new EventSource(api.eventsUrl);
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
      // A stream error is not proof that nvn stopped (a busy machine, a
      // dropped connection): ask the server before saying so. While it
      // answers, the stream is opened again: by us when the browser gave
      // up, else by the browser. A server that is shutting down ends the
      // stream and may still answer for a moment, and the browser waits
      // several seconds (5 s in Firefox) before it tries again: so ask
      // again every second until the stream is open.
      const check = (s: EventSource) => {
        api.session().then(
          () => {
            if (closed || s !== source) return;
            if (s.readyState === EventSource.CLOSED) {
              s.close();
              retry = setTimeout(() => !closed && connect(), 1000);
            } else if (s.readyState !== EventSource.OPEN) {
              clearTimeout(recheck);
              recheck = setTimeout(() => !closed && s === source && check(s), 1000);
            }
          },
          () => !closed && setState("lost"),
        );
      };
      const s = source;
      source.onerror = () => check(s);
    };
    connect();
    return () => {
      closed = true;
      clearTimeout(retry);
      clearTimeout(recheck);
      source?.close();
    };
  }, [enabled]);
  return state;
}
