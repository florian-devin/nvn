# Local HTTP API

> Status: Draft
> Related: [architecture](../architecture/overview.md), [security](../architecture/security.md),
> [query language](../filtering/query-language.md)

The web UI talks to the engine only through this JSON API. It is also usable
from scripts on the same machine with the session token
(`Authorization: Bearer <token>`).

## Conventions

- Base path `/api/v1`. JSON in UTF-8. Times in RFC 3339. Numbers in SI units.
- Errors: HTTP status + body
  `{"error": {"code": "INC-E-NOT-FOUND", "message": "…", "details": {…}}}`.
  Codes of the API itself:

  | Code | Status | Meaning |
  | --- | --- | --- |
  | `API-E-UNAUTHORIZED` | 401 | Missing or wrong session token. |
  | `API-E-HOST` | 403 | `Host` header is not a loopback name (DNS rebinding). |
  | `API-E-ORIGIN` | 403 | Cookie-authenticated state-changing request from another origin. |
  | `API-E-NOT-FOUND` | 404 | No such endpoint. |
  | `API-E-METHOD` | 405 | Method not allowed on this endpoint. |
- Long operations return `202 Accepted` with a job ID; progress arrives on the
  event stream.
- Lists are paged: `offset`, `limit` (≤ 1,000), `sort=field:asc,other:desc`,
  `q=<query>`; responses carry `total`, `rows` and, when requested with
  `facets=status,kind`, a `facets` object with value counts.
- Results are addressed by **run ID**. Only the latest run and the previous
  one are kept; older run IDs answer `410 Gone`, so the UI never mixes runs.
- **REQ-API-001** API types are declared once in Go
  (`internal/server/api`) and TypeScript types are generated from them into
  `web/src/api/types.gen.ts`; CI fails if the generated file is out of date.
- UI and engine ship in the same binary, so the API has no compatibility
  promise across versions; the `v1` prefix exists for scripts.

## Endpoints

### Session and events

| Method and path | Purpose |
| --- | --- |
| `GET /session` | Version, side states, current options, latest run ID, config paths. |
| `GET /events` | Server-Sent Events: `job.progress`, `job.done`, `job.failed`, `side.changed`, `run.updated`, `heartbeat` (once on connection, then every 15 s, data `{"session_id"}`). Each open stream counts as a connected tab for the idle timeout. |
| `POST /quit` | Stop the server; answers `{"stopping": true}` first. |

Implemented in M1: `GET /session` (version, session ID, resources, the
paths given for each side, latest run, config directory), `GET /events`
with heartbeats, and `POST /quit`.

### File system (file picker)

| Method and path | Purpose |
| --- | --- |
| `GET /fs/list?path=` | Directory entries: name, type, size, modification time, netlist hint (dialect guess by extension). |
| `GET /fs/complete?prefix=` | Path completions for the path field. |

### Sides

| Method and path | Purpose |
| --- | --- |
| `PUT /sides/{a\|b}` | Load from paths: `{paths, dialect?, top?, include_paths?, recursive?, defines?}` → job. |
| `POST /sides/{a\|b}/upload` | Multipart upload preserving relative paths → job. |
| `POST /sides/{a\|b}/paste` | `{text, dialect?}` → job. |
| `PATCH /sides/{a\|b}` | Change `dialect`, `top`, `entry_files`, `include_paths` → job when re-parsing is needed. |
| `DELETE /sides/{a\|b}` | Unload. |
| `POST /sides/swap` | Swap A and B. |
| `GET /sides/{a\|b}` | Summary: files, dialect and confidence, counts, top-cell candidates, diagnostics counts. |
| `GET /sides/{a\|b}/includes` | Include tree. |
| `GET /sides/{a\|b}/diagnostics` | Paged diagnostics; filters `code`, `severity`. |
| `GET /sides/{a\|b}/devices` | Paged single-side device list (*Browse devices*). |

### Jobs

| Method and path | Purpose |
| --- | --- |
| `GET /jobs/{id}` | State, stage, progress. |
| `DELETE /jobs/{id}` | Cancel. |

### Runs (comparison results)

| Method and path | Purpose |
| --- | --- |
| `POST /runs` | Start a comparison with `{options}` → `{job, run}`. |
| `GET /runs/{run}` | Summary ([pipeline](../comparison/pipeline.md#result-summary)). |
| `PATCH /runs/{run}/classification` | Change `tolerance`, `ignore_params`, `compare_params`, `ignore_params_for`; synchronous re-evaluation; returns the new summary. |
| `GET /runs/{run}/devices` | Paged device pairs with facets. |
| `GET /runs/{run}/devices/{pair}` | Full detail: terminals, parameters, origins, source references, explanation, closest candidate. |
| `GET /runs/{run}/caps` | Paged net pairs; view parameters `unit`, `ground_merge`, `outside_only`. |
| `GET /runs/{run}/caps/{pair}/elements?side=` | Kept contributors, with `complete: false` and a re-scan job ID when the pair has more ([REQ-CMP-061](../comparison/capacitance.md#aggregation-per-side)). |
| `GET /runs/{run}/nets` / `GET /runs/{run}/nets/{pair}` | Net pairs and detail. |
| `GET /runs/{run}/subckts` | Subcircuit rows (tree in flatten mode via `parent=`). |
| `GET /runs/{run}/export?format=html\|csv\|json&view=&q=` | Download an export. |
| `POST /runs/{run}/export` | Write an export to a server-side `path` the user chose; returns the absolute path. |

### Query assistance

| Method and path | Purpose |
| --- | --- |
| `POST /query/validate` | `{view, q}` → `{ok, errors: [{start, end, message, suggestion}]}`. |
| `GET /query/complete?view=&q=&cursor=` | Completion candidates. |

### Source

| Method and path | Purpose |
| --- | --- |
| `GET /source/{a\|b}/{file}?from=&to=` | Lines `from..to` (≤ 2,000 per request). |
| `GET /source/{a\|b}/{file}/find?text=&from=` | Next occurrence. |

### Configuration

| Method and path | Purpose |
| --- | --- |
| `GET`/`PUT /config` | User configuration. |
| `GET /presets`, `GET`/`PUT`/`DELETE /presets/{name}` | Presets. |
| `GET`/`PUT`/`DELETE /saved-filters/{view}/{name}` | Saved filters. |
| `GET /waivers`, `POST /waivers`, `PATCH`/`DELETE /waivers/{id}`, `PUT /waivers/file` | Waivers and the waiver file in use. |

## Row shapes (abridged)

```json
{
  "id": "d-000123",
  "status": "mismatch",
  "underlying_status": "mismatch",
  "kind": "nmos",
  "model": {"a": "nch_svt", "b": "nch_svt"},
  "a": {"path": "MN12", "nets": ["BL", "WL", "n_14", "VSS"]},
  "b": {"path": "XI3.M0", "nets": ["BL", "WL", "net014", "VSS"]},
  "summary": "w 420n → 450n",
  "delta_max": 0.0714,
  "changed": ["w"],
  "merged": {"a": 1, "b": 1},
  "method": "topology",
  "waived": false
}
```
