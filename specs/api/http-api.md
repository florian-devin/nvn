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
| `GET /session` | Version, side states, current options, latest run ID, config paths, and `client`: `window` for nvn's embedded window, else `browser` ([REQ-UI-023](../cli/embedded-window.md#files-no-upload-or-download-in-the-window)). |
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
| `GET /sides/{a\|b}/sections` | Library sections of the entry files with their counts, and whether the side is a library ([REQ-CMP-080](../comparison/model-libraries.md#choosing-the-mode)). |

### Jobs

| Method and path | Purpose |
| --- | --- |
| `GET /jobs/{id}` | State, stage, progress. |
| `DELETE /jobs/{id}` | Cancel. |

### Runs (comparison results)

| Method and path | Purpose |
| --- | --- |
| `POST /runs` | Start a comparison with `{options}` → `{job, run}`; the summary says which `mode` ran (`netlists` or `libraries`). |
| `GET /runs/{run}` | Summary ([pipeline](../comparison/pipeline.md#result-summary)). |
| `PATCH /runs/{run}/classification` | Change `tolerance`, `ignore_params`, `compare_params`, `ignore_params_for`, `model_cards`, `ignore_options`, `ignore_global_params`; synchronous re-evaluation; returns the new summary. |
| `GET /runs/{run}/devices` | Paged device pairs with facets. |
| `GET /runs/{run}/devices/{pair}` | Full detail: terminals, parameters, origins, source references, explanation, closest candidate. |
| `GET /runs/{run}/caps` | Paged net pairs; view parameters `unit`, `ground_merge`, `outside_only`. |
| `GET /runs/{run}/caps/{pair}/elements?side=` | Kept contributors, with `complete: false` and a re-scan job ID when the pair has more ([REQ-CMP-061](../comparison/capacitance.md#aggregation-per-side)). |
| `GET /runs/{run}/nets` / `GET /runs/{run}/nets/{pair}` | Net pairs and detail. |
| `GET /runs/{run}/subckts` | Subcircuit rows (tree in flatten mode via `parent=`). |
| `GET /runs/{run}/settings` | Settings rows ([options and parameters](../comparison/options-and-parameters.md#settings-row)), with `q` and `identical=true\|false` (default `false`). |
| `GET /runs/{run}/settings/{row}` | Detail: every definition of each side in reading order (value, location, statement, dialect), the effective one marked. |
| `GET /sides/{a\|b}/settings` | The settings of one loaded side, as `nvn parse --settings --json` (`nvn.parse-settings/1`), with `kind` (`options`, `params`, `all`), `library=true` and `max` (default 50 per list as `--max-settings`, `0` lists them all). |
| `GET /runs/{run}/library/rows` | Library mode: paged library rows with facets; `group=item` (default) or `group=none`; `parent=` lists the per-section rows of a grouped item ([model libraries](../comparison/model-libraries.md#rows-statuses-and-summary)). |
| `GET /runs/{run}/library/rows/{row}` | Detail: structural fields, parameters (expression and value per side, Δ, `expr_changed`), bin ranges and paired bins, family coverage, moved model parameters of a section parameter, source references. |
| `GET /runs/{run}/library/matrix` | Items × section pairs status matrix, paged by item; same `q` as the rows. |
| `GET /runs/{run}/export?format=html\|csv\|json&view=&q=` | Download an export. |
| `POST /runs/{run}/export` | Write an export (`format`, `view`, `q` as for `GET`) at a server-side `path` the user chose (a file, or a folder for the default name), with `overwrite`; returns `{ "path" }`, the absolute path ([REQ-UI-023](../cli/embedded-window.md#files-no-upload-or-download-in-the-window)). |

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
| `POST /presets/import` | Add a user preset from a file: `{file_name, content, overwrite}`, or `{path, overwrite}` for a file the server reads on the host ([REQ-API-002](../cli/embedded-window.md#files-no-upload-or-download-in-the-window)). |
| `POST /presets/{name}/export` | Write the file of a user preset at a server-side `path` (a file, or a folder for `<name>.toml`), with `overwrite`; returns `{ "path" }` (REQ-API-002). |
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

## Implementation notes (M5)

`internal/session` holds the session state; `internal/server` maps the
endpoints onto it. Implemented in M5: sessions and events (`side.changed`,
`job.progress` every 250 ms while a job runs, `job.done`, `job.failed`,
`run.updated` after a run ends and after every reclassification); file
system listing and completion; every side endpoint (`ignore_includes` in
the `PATCH` body marks missing includes as ignored without re-reading);
jobs; `GET /presets` (built-in, then user presets with `user` and
`description`) and `PUT /presets/{name}` (M7: body `description`,
`options` as for `POST /runs`, `overwrite`; answers the saved preset, its
`path` and the new list; `400 CFG-E-PRESET-NAME` for an empty or
built-in name, `409 CFG-E-PRESET-EXISTS` when the preset exists and
`overwrite` is false, `409 CFG-E-PRESET-SAVE` when the session has no
config directory); runs with
`classification`, `devices` (`facets=status,type,model,hierarchy,method`)
and `devices/{id}`; `export?format=json|html|csv` (M7: `view=devices|capacitance|nets|subcircuits|settings`
for CSV, `q` the Devices query; errors are JSON, never downloads); query
validation and completion; `GET /source/{a|b}/{file}` where `{file}` is a
file path of the side as listed in its summary (other paths answer 404).
Waivers (M7): `GET /waivers?run=ID` (the waiver file of the run, else
of the latest run, else the file in use: `file`, `default`, `exists`,
`error`, `warnings`, and every waiver with `status`, `message` and
`rows`); `POST /waivers` (*Mark as expected*: `run`, `row`, `reason`, and
`setting: true` when `row` is a settings row id;
`409 CMP-E-WAIVED` for an identical or already waived row,
`409 CMP-E-WAIVER-FILE` without a usable file); `PATCH /waivers/{id}`
(`reason`) and `DELETE /waivers/{id}` on the file in use; `PUT
/waivers/file` (`path`: an absolute path, `""` for the default file).
Each answers the new list; the kept runs are re-classified and
announced with `run.updated`. Run summaries count the waivers by state
(`waivers`) and device details list `waived_by`.
Settings (M7): `GET /config` (`config_file`, `editable`,
`default_preset`, `page_size`, `idle_timeout`, `filters`, `error`) and
`PUT /config` with the fields to change; `GET /saved-filters`, `PUT
/saved-filters/{view}/{name}` (`query`, `rename` to replace another
filter, `overwrite`; `409 FLT-E-FILTER-EXISTS`, `400 FLT-E-QUERY`),
`DELETE /saved-filters/{view}/{name}` and `POST /saved-filters/restore`,
each answering the settings; `PATCH /presets/{name}` (`name`: rename)
and `DELETE /presets/{name}` for user presets, answering the presets;
`GET /presets/{name}` downloads the file of a user preset and `POST
/presets/import` (`file_name`, `content`, `overwrite`, or `path` read on
the host, 1.4) adds one (`400 CFG-E-PRESET-FILE`, `409
CFG-E-PRESET-EXISTS`); `POST /presets/{name}/export` (1.4) writes it on
the host;
`409 CFG-E-NO-CONFIG` without a config directory.
`PUT /prelude` with `{ "text": … }` sets the *Parameters* text for both
sides and reads the loaded sides again (`202`, `{ "jobs": [...] }`);
`PATCH /sides/{a|b}` takes `prelude`, the side's own text
([sources](../input/sources.md#parameters)). `GET /session` returns the
text for both sides as `prelude`, each side its own as `prelude`.

`GET /sides/{a|b}/devices?q=&sort=instance|type|model[:desc]&offset=&limit=`
(M7) lists the devices of a loaded side (`409` for a side that is not
loaded; an invalid query answers `error` with every device).


- Uploads: each multipart part is one file whose file name is its path
  relative to the dropped folder; parts are written below a new directory
  of the private temporary directory (`..` and absolute names are
  refused) and the side is loaded from the common root folder. Pasted
  text is written there too.
- Query error ranges and completion ranges count UTF-16 code units, as
  JavaScript strings do.
- A device listing whose query has an error answers `200` with `error`
  set and the rows of the empty query; the UI keeps showing the rows of
  the last valid query.
- Additional error codes: `API-E-BAD-REQUEST` (400), `API-E-CONFLICT`
  (409: side not loaded, run without a result), `API-E-EXISTS` (409: a
  server-side write would replace a file, `details.path` names it),
  `API-E-PATH` (400: unusable path for a server-side write),
  `API-E-GONE` (410),
  `API-E-UNAVAILABLE` (503), `CFG-E-OPTION` (400: invalid option),
  `FLT-E-QUERY` (400: invalid scope query).
- A request that is refused (400, 409) changes nothing: sides are
  validated before they change, and a refused run creates no job.
- A compare job re-reads a side first when the options that act while
  reading (`parasitic_resistors`, `min_cap`, `top_contributors`) changed
  since it was read, or when one of its files changed on disk. When the
  side is swapped, unloaded or loaded again meanwhile, the run keeps the
  netlist it read but the side keeps its new state, and the result shows
  as stale.

## Implementation notes (M6)

- `GET /runs/{run}/caps`: `q`, `sort` (`delta`, `ca`, `cb`, `pair`;
  default `delta:desc`), `offset`, `limit`, `facets=outside,ground,net`,
  `ground_merge`, `outside_only`. The page carries the summary cards for
  the ground-merge setting. Pair IDs are row indexes of that setting;
  `elements` takes the same `ground_merge`, plus `offset`, `limit` (≤ 1,000)
  and `sort` (`value`, the default, or `name`); it answers `total`,
  `complete`, and `job`, `rescanned` and `rescan_error` for the pair's
  re-scan. `POST /runs/{run}/caps/{pair}/rescan?side=&ground_merge=`
  starts the re-scan job (REQ-CMP-061) and answers `202` with the job ID;
  it returns the running or finished job of the pair when there is one.
  Re-scan jobs have the kind `rescan` and the stages `locating`, `probing`,
  `scanning`.
- `GET /runs/{run}/nets`: sort keys `a`, `b`, `method`, `pins`, `ctotal`,
  `delta`, `rtotal`, `rdelta`; the page carries the resistance summary; `facets=method,kind` (`port`, `global`, `internal`);
  `ports_only`. `GET /runs/{run}/nets/{id}`: explanation, aliases (first
  20), connected device pairs (first 50) with their row IDs, ten largest
  capacitance pairs.
- `GET /runs/{run}/subckts`: `q`, `facets=status`, `show_all`, repeated
  `toggle=<path>`; rows in tree pre-order with depth, child count,
  expansion state and the Devices query of the row. `mode` is `flatten`.
- `GET /source/{a|b}/{file}/find?text=&from=` answers `{line, wrapped}`.
- `GET /runs/{run}` lists the files of each side (`a.files`, `b.files`)
  for the source tab.
- Rows are filtered, sorted and counted on the server in parallel over
  fixed shards of 16,384 rows (REQ-GEN-023).

## Implementation notes (1.3)

- The run options take `device_map`, a list of `{a, b}` device paths
  ([manual device pairs](../comparison/matching.md#manual-device-pairs));
  absent (or `null`) keeps the value of the preset and option files. `GET /session`
  and run summaries return it. Pairing by hand is a new `POST /runs` with
  the changed list: there is no endpoint of its own.
- Device rows and details have the method `manual`; the `method` facet
  counts it. A manual row has `device_map`, the entry that made it as
  written.
