import type {
  CapElements,
  CapPage,
  ClassificationPatch,
  CompareOptions,
  DeviceDetail,
  DevicePage,
  DiagnosticPage,
  Error as ApiError,
  FsComplete,
  FsList,
  IncludeTree,
  Job,
  LibraryDetail,
  LibraryMatrix,
  LibraryPage,
  JobStarted,
  LoadRequest,
  NetDetail,
  NetPage,
  PasteRequest,
  MarkExpectedRequest,
  Preset,
  PreludeStarted,
  QueryCompletion,
  QueryValidation,
  QuitResponse,
  RunStarted,
  SavedFilterRequest,
  SavePresetRequest,
  SavePresetResponse,
  RunSummary,
  Session,
  Settings,
  SideDevicePage,
  SettingsPatch,
  Side,
  SidePatch,
  SideSections,
  Sides,
  SourceFind,
  SourceLines,
  SubcktPage,
  SettingsPage,
  SettingDetail,
  WaiverList,
  WrittenFile,
} from "./types.gen";

/** Base path of the local API (specs/api/http-api.md). */
export const apiBase = "/api/v1";

/** An error answered by the API, with its stable code. */
export class ApiRequestError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    /** Extra fields of the error, e.g. `path` of API-E-EXISTS. */
    readonly details: Record<string, string> = {},
  ) {
    super(message);
    this.name = "ApiRequestError";
  }
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  let payload: BodyInit | undefined;
  if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(apiBase + path, {
    method,
    credentials: "same-origin",
    headers,
    body: payload,
    signal,
  });
  if (!res.ok) {
    let code = "API-E-HTTP";
    let message = `${res.status} ${res.statusText}`;
    let details: Record<string, string> = {};
    try {
      const err = (await res.json()) as ApiError;
      code = err.error.code;
      message = err.error.message;
      details = err.error.details ?? {};
    } catch {
      // Not a JSON error body.
    }
    throw new ApiRequestError(res.status, code, message, details);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

const enc = encodeURIComponent;

export type SideLetter = "a" | "b";

/** Parameters of a device listing. */
export interface DeviceListing {
  q: string;
  sort: string;
  desc: boolean;
  offset: number;
  limit: number;
  facets: string[];
}

/** Parameters of a Capacitance, Net mapping or Subcircuits listing. */
export interface Listing {
  q: string;
  sort?: string;
  offset: number;
  limit: number;
  facets: string[];
  /** View settings: ground_merge, outside_only, ports_only, show_all. */
  flags?: Record<string, boolean>;
  /** Repeated parameters (toggle=path). */
  repeated?: Record<string, string[]>;
}

function listingQuery(l: Listing): string {
  const p = new URLSearchParams({ q: l.q, offset: String(l.offset), limit: String(l.limit) });
  if (l.sort) p.set("sort", l.sort);
  if (l.facets.length) p.set("facets", l.facets.join(","));
  for (const [k, v] of Object.entries(l.flags ?? {})) p.set(k, v ? "true" : "false");
  for (const [k, vs] of Object.entries(l.repeated ?? {})) for (const v of vs) p.append(k, v);
  return p.toString();
}

export const api = {
  session: () => request<Session>("GET", "/session"),
  quit: () => request<QuitResponse>("POST", "/quit"),
  eventsUrl: apiBase + "/events",

  side: (s: SideLetter) => request<Side>("GET", `/sides/${s}`),
  load: (s: SideLetter, req: LoadRequest) => request<JobStarted>("PUT", `/sides/${s}`, req),
  paste: (s: SideLetter, req: PasteRequest) => request<JobStarted>("POST", `/sides/${s}/paste`, req),
  upload: (s: SideLetter, files: { file: File; path: string }[]) => {
    const form = new FormData();
    for (const f of files) form.append("file", f.file, f.path);
    return request<JobStarted>("POST", `/sides/${s}/upload`, form);
  },
  patchSide: (s: SideLetter, p: Partial<SidePatch>) =>
    request<JobStarted>("PATCH", `/sides/${s}`, {
      dialect: null,
      top: null,
      include_paths: null,
      entry_files: null,
      ignore_includes: null,
      prelude: null,
      ...p,
    }),
  setPrelude: (text: string) => request<PreludeStarted>("PUT", "/prelude", { text }),
  unload: (s: SideLetter) => request<void>("DELETE", `/sides/${s}`),
  swap: () => request<Sides>("POST", "/sides/swap"),
  includes: (s: SideLetter) => request<IncludeTree>("GET", `/sides/${s}/includes`),
  sections: (s: SideLetter) => request<SideSections>("GET", `/sides/${s}/sections`),
  diagnostics: (s: SideLetter) => request<DiagnosticPage>("GET", `/sides/${s}/diagnostics?limit=1000`),

  job: (id: string) => request<Job>("GET", `/jobs/${enc(id)}`),
  cancel: (id: string) => request<void>("DELETE", `/jobs/${enc(id)}`),

  presets: () => request<Preset[]>("GET", "/presets"),
  config: () => request<Settings>("GET", "/config"),
  updateConfig: (p: SettingsPatch) => request<Settings>("PUT", "/config", p),
  saveFilter: (view: string, name: string, body: SavedFilterRequest) =>
    request<Settings>("PUT", `/saved-filters/${enc(view)}/${enc(name)}`, body),
  deleteFilter: (view: string, name: string) =>
    request<Settings>("DELETE", `/saved-filters/${enc(view)}/${enc(name)}`),
  restoreFilters: () => request<Settings>("POST", "/saved-filters/restore"),
  renamePreset: (name: string, to: string) =>
    request<Preset[]>("PATCH", `/presets/${enc(name)}`, { name: to }),
  deletePreset: (name: string) => request<Preset[]>("DELETE", `/presets/${enc(name)}`),
  presetFileUrl: (name: string) => `${apiBase}/presets/${enc(name)}`,
  importPreset: (fileName: string, content: string, overwrite: boolean) =>
    request<Preset[]>("POST", "/presets/import", { file_name: fileName, content, path: "", overwrite }),
  /** Import a preset file that the server reads on the host (REQ-API-002). */
  importPresetPath: (path: string, overwrite: boolean) =>
    request<Preset[]>("POST", "/presets/import", { file_name: "", content: "", path, overwrite }),
  /** Write a preset file on the host (REQ-API-002). */
  exportPresetTo: (name: string, path: string, overwrite: boolean) =>
    request<WrittenFile>("POST", `/presets/${enc(name)}/export`, { path, overwrite }),
  waivers: (run?: string) =>
    request<WaiverList>("GET", "/waivers" + (run ? `?run=${encodeURIComponent(run)}` : "")),
  markExpected: (body: MarkExpectedRequest) => request<WaiverList>("POST", "/waivers", body),
  setWaiverReason: (id: string, reason: string) =>
    request<WaiverList>("PATCH", "/waivers/" + encodeURIComponent(id), { reason }),
  deleteWaiver: (id: string) => request<WaiverList>("DELETE", "/waivers/" + encodeURIComponent(id)),
  setWaiversFile: (path: string) => request<WaiverList>("PUT", "/waivers/file", { path }),
  savePreset: (name: string, body: SavePresetRequest) =>
    request<SavePresetResponse>("PUT", "/presets/" + encodeURIComponent(name), body),
  run: (options: CompareOptions) => request<RunStarted>("POST", "/runs", { options }),
  runSummary: (run: string) => request<RunSummary>("GET", `/runs/${enc(run)}`),
  reclassify: (run: string, p: Partial<ClassificationPatch>) =>
    request<RunSummary>("PATCH", `/runs/${enc(run)}/classification`, {
      tolerance: null,
      ignore_params: null,
      ignore_params_for: null,
      ...p,
    }),
  devices: (run: string, l: DeviceListing, signal?: AbortSignal) => {
    const sort = `${l.sort}:${l.desc ? "desc" : "asc"}`;
    const qs = `q=${enc(l.q)}&sort=${enc(sort)}&offset=${l.offset}&limit=${l.limit}&facets=${l.facets.join(",")}`;
    return request<DevicePage>("GET", `/runs/${enc(run)}/devices?${qs}`, undefined, signal);
  },
  device: (run: string, id: number) => request<DeviceDetail>("GET", `/runs/${enc(run)}/devices/${id}`),
  caps: (run: string, l: Listing, signal?: AbortSignal) =>
    request<CapPage>("GET", `/runs/${enc(run)}/caps?${listingQuery(l)}`, undefined, signal),
  capElements: (
    run: string,
    pair: number,
    side: SideLetter,
    groundMerge: boolean,
    page: { offset?: number; limit?: number; sort?: "value" | "name" } = {},
  ) =>
    request<CapElements>(
      "GET",
      `/runs/${enc(run)}/caps/${pair}/elements?side=${side}&ground_merge=${groundMerge ? "true" : "false"}` +
        `&offset=${page.offset ?? 0}&limit=${page.limit ?? 1000}&sort=${page.sort ?? "value"}`,
    ),
  rescan: (run: string, pair: number, side: SideLetter, groundMerge: boolean) =>
    request<JobStarted>(
      "POST",
      `/runs/${enc(run)}/caps/${pair}/rescan?side=${side}&ground_merge=${groundMerge ? "true" : "false"}`,
    ),
  nets: (run: string, l: Listing, signal?: AbortSignal) =>
    request<NetPage>("GET", `/runs/${enc(run)}/nets?${listingQuery(l)}`, undefined, signal),
  net: (run: string, id: number) => request<NetDetail>("GET", `/runs/${enc(run)}/nets/${id}`),
  subckts: (run: string, l: Listing, signal?: AbortSignal) =>
    request<SubcktPage>("GET", `/runs/${enc(run)}/subckts?${listingQuery(l)}`, undefined, signal),
  settings: (run: string, l: Listing, signal?: AbortSignal) =>
    request<SettingsPage>("GET", `/runs/${enc(run)}/settings?${listingQuery(l)}`, undefined, signal),
  setting: (run: string, row: number) => request<SettingDetail>("GET", `/runs/${enc(run)}/settings/${row}`),
  libraryRows: (
    run: string,
    l: Listing & { group?: "item" | "none"; parent?: number },
    signal?: AbortSignal,
  ) => {
    const qs =
      listingQuery(l) +
      (l.group ? `&group=${l.group}` : "") +
      (l.parent !== undefined ? `&parent=${l.parent}` : "");
    return request<LibraryPage>("GET", `/runs/${enc(run)}/library/rows?${qs}`, undefined, signal);
  },
  libraryRow: (run: string, row: number) =>
    request<LibraryDetail>("GET", `/runs/${enc(run)}/library/rows/${row}`),
  libraryMatrix: (run: string, l: Listing, signal?: AbortSignal) =>
    request<LibraryMatrix>("GET", `/runs/${enc(run)}/library/matrix?${listingQuery(l)}`, undefined, signal),
  /** Download URL of an export (specs/reports/exports.md). */
  exportUrl: (run: string, format: "json" | "html" | "csv" = "json", view = "", q = "") => {
    const p = new URLSearchParams({ format });
    if (view) p.set("view", view);
    if (q) p.set("q", q);
    return `${apiBase}/runs/${enc(run)}/export?${p.toString()}`;
  },
  /** Write an export on the host, at a path chosen in nvn's file browser (REQ-UI-023). */
  exportTo: (
    run: string,
    e: { format: "json" | "html" | "csv"; view?: string; q?: string },
    path: string,
    overwrite: boolean,
  ) =>
    request<WrittenFile>("POST", `/runs/${enc(run)}/export`, {
      format: e.format,
      view: e.view ?? "",
      q: e.q ?? "",
      path,
      overwrite,
    }),

  validate: (view: string, q: string, run: string) =>
    request<QueryValidation>("POST", "/query/validate", { view, q, run }),
  sideDevices: (
    side: SideLetter,
    l: { q: string; sort: string; offset: number; limit: number },
    signal?: AbortSignal,
  ) => {
    const p = new URLSearchParams({ q: l.q, sort: l.sort, offset: String(l.offset), limit: String(l.limit) });
    return request<SideDevicePage>("GET", `/sides/${side}/devices?${p.toString()}`, undefined, signal);
  },
  complete: (view: string, q: string, cursor: number, run: string) =>
    request<QueryCompletion>(
      "GET",
      `/query/complete?view=${enc(view)}&q=${enc(q)}&cursor=${cursor}&run=${enc(run)}`,
    ),

  fsList: (path: string) => request<FsList>("GET", `/fs/list?path=${enc(path)}`),
  fsComplete: (prefix: string) => request<FsComplete>("GET", `/fs/complete?prefix=${enc(prefix)}`),
  source: (s: SideLetter, file: string, from: number, to: number) =>
    request<SourceLines>("GET", `/source/${s}/${enc(file)}?from=${from}&to=${to}`),
  find: (s: SideLetter, file: string, text: string, from: number) =>
    request<SourceFind>("GET", `/source/${s}/${enc(file)}/find?text=${enc(text)}&from=${from}`),
};

/** The message of an error, for display. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiRequestError) return `${e.message} [${e.code}]`;
  return e instanceof Error ? e.message : String(e);
}
