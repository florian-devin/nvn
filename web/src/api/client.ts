import type { Error as ApiError, QuitResponse, Session } from "./types.gen";

/** Base path of the local API (specs/api/http-api.md). */
export const apiBase = "/api/v1";

/** An error answered by the API, with its stable code. */
export class ApiRequestError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "ApiRequestError";
  }
}

async function request<T>(method: string, path: string): Promise<T> {
  const res = await fetch(apiBase + path, {
    method,
    credentials: "same-origin",
    headers: { Accept: "application/json" },
  });
  if (!res.ok) {
    let code = "API-E-HTTP";
    let message = `${res.status} ${res.statusText}`;
    try {
      const body = (await res.json()) as ApiError;
      code = body.error.code;
      message = body.error.message;
    } catch {
      // Not a JSON error body.
    }
    throw new ApiRequestError(res.status, code, message);
  }
  return (await res.json()) as T;
}

export const api = {
  session: () => request<Session>("GET", "/session"),
  quit: () => request<QuitResponse>("POST", "/quit"),
  eventsUrl: apiBase + "/events",
};
