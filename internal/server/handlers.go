package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/session"
)

// maxJSONBody limits JSON request bodies (pasted netlists included).
const maxJSONBody = 256 << 20

func (s *Server) appRoutes(mux *http.ServeMux) {
	p := api.Prefix
	mux.HandleFunc(p+"/sides/swap", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		if err := a.Swap(); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, a.Sides())
		return nil
	})))
	mux.HandleFunc(p+"/prelude", method(http.MethodPut, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.PreludeRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		started, err := a.SetPrelude(req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, started)
		return nil
	})))
	mux.HandleFunc(p+"/sides/{side}", s.app(s.handleSide))
	mux.HandleFunc(p+"/sides/{side}/{what}", s.app(s.handleSideSub))
	mux.HandleFunc(p+"/jobs/{id}", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		switch r.Method {
		case http.MethodGet:
			j, err := a.Job(r.PathValue("id"))
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, j)
		case http.MethodDelete:
			if err := a.Cancel(r.PathValue("id")); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			return methodErr(r, "GET, DELETE")
		}
		return nil
	}))
	mux.HandleFunc(p+"/presets", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		writeJSON(w, http.StatusOK, a.Presets())
		return nil
	})))
	mux.HandleFunc(p+"/waivers", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var res api.WaiverList
		var err error
		switch r.Method {
		case http.MethodGet:
			res, err = a.Waivers(r.URL.Query().Get("run"))
		case http.MethodPost:
			var req api.MarkExpectedRequest
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err = a.MarkExpected(req)
		default:
			return methodErr(r, "GET, POST")
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	}))
	mux.HandleFunc(p+"/waivers/file", method(http.MethodPut, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.WaiverFileRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		res, err := a.SetWaiversFile(req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})))
	mux.HandleFunc(p+"/waivers/{id}", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var res api.WaiverList
		var err error
		switch r.Method {
		case http.MethodPatch:
			var req api.WaiverPatch
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err = a.SetWaiverReason(r.PathValue("id"), req)
		case http.MethodDelete:
			res, err = a.DeleteWaiver(r.PathValue("id"))
		default:
			return methodErr(r, "PATCH, DELETE")
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	}))
	mux.HandleFunc(p+"/config", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, a.Settings())
			return nil
		case http.MethodPut:
			var req api.SettingsPatch
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err := a.UpdateSettings(req)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, res)
			return nil
		}
		return methodErr(r, "GET, PUT")
	}))
	mux.HandleFunc(p+"/saved-filters", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		writeJSON(w, http.StatusOK, a.Settings().Filters)
		return nil
	})))
	mux.HandleFunc(p+"/saved-filters/restore", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		res, err := a.RestoreFilters()
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})))
	mux.HandleFunc(p+"/saved-filters/{view}/{name}", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var res api.Settings
		var err error
		switch r.Method {
		case http.MethodPut:
			var req api.SavedFilterRequest
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err = a.SaveFilter(r.PathValue("view"), r.PathValue("name"), req)
		case http.MethodDelete:
			res, err = a.DeleteFilter(r.PathValue("view"), r.PathValue("name"))
		default:
			return methodErr(r, "PUT, DELETE")
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	}))
	mux.HandleFunc(p+"/presets/import", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.PresetImport
		if err := readJSON(r, &req); err != nil {
			return err
		}
		res, err := a.ImportPreset(req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})))
	mux.HandleFunc(p+"/presets/{name}/export", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.PresetExportRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		res, err := a.ExportPresetTo(r.PathValue("name"), req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})))
	mux.HandleFunc(p+"/presets/{name}", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		name := r.PathValue("name")
		switch r.Method {
		case http.MethodGet:
			file, data, err := a.ExportPreset(name)
			if err != nil {
				return err
			}
			w.Header().Set("Content-Type", "application/toml; charset=utf-8")
			w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(file, `"`, "_")+"\"")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, err = w.Write(data)
			return err
		case http.MethodPut:
			var req api.SavePresetRequest
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err := a.SavePreset(name, req)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, res)
		case http.MethodPatch:
			var req api.PresetPatch
			if err := readJSON(r, &req); err != nil {
				return err
			}
			res, err := a.RenamePreset(name, req)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, res)
		case http.MethodDelete:
			res, err := a.DeletePreset(name)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, res)
		default:
			return methodErr(r, "GET, PUT, PATCH, DELETE")
		}
		return nil
	}))
	mux.HandleFunc(p+"/runs", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.RunRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		started, err := a.Run(req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, started)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		sum, err := a.RunSummary(r.PathValue("run"))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, sum)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/classification", method(http.MethodPatch, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.ClassificationPatch
		if err := readJSON(r, &req); err != nil {
			return err
		}
		sum, err := a.Reclassify(r.PathValue("run"), req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, sum)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/devices", method(http.MethodGet, s.app(s.handleDevices)))
	mux.HandleFunc(p+"/runs/{run}/devices/{id}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no device row " + r.PathValue("id")}
		}
		d, err := a.DeviceDetail(r.PathValue("run"), id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, d)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/export", s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		switch r.Method {
		case http.MethodGet:
			return s.handleExport(w, r, a)
		case http.MethodPost:
			var req api.ExportToPath
			if err := readJSON(r, &req); err != nil {
				return err
			}
			path, err := a.ExportTo(r.PathValue("run"), session.ExportRequest{Format: req.Format, View: req.View, Q: req.Q}, req.Path, req.Overwrite)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, api.WrittenFile{Path: path})
			return nil
		default:
			return methodErr(r, "GET, POST")
		}
	}))
	mux.HandleFunc(p+"/runs/{run}/caps", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		lq := listQuery(q)
		page, err := a.Caps(r.PathValue("run"), session.CapQuery{Q: lq.q, Sort: lq.sort, Desc: lq.desc, Offset: lq.offset,
			Limit: lq.limit, Facets: lq.facets, GroundMerge: flag(q.Get("ground_merge")), OutsideOnly: flag(q.Get("outside_only"))})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/caps/{pair}/elements", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		pair, err := strconv.Atoi(r.PathValue("pair"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no capacitance pair " + r.PathValue("pair")}
		}
		q := r.URL.Query()
		eq := session.ElementQuery{Sort: q.Get("sort")}
		eq.Offset, _ = strconv.Atoi(q.Get("offset"))
		eq.Limit, _ = strconv.Atoi(q.Get("limit"))
		el, err := a.CapElements(r.PathValue("run"), pair, q.Get("side"), flag(q.Get("ground_merge")), eq)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, el)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/caps/{pair}/rescan", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		pair, err := strconv.Atoi(r.PathValue("pair"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no capacitance pair " + r.PathValue("pair")}
		}
		q := r.URL.Query()
		started, err := a.Rescan(r.PathValue("run"), pair, q.Get("side"), flag(q.Get("ground_merge")))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, started)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/nets", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		lq := listQuery(q)
		page, err := a.Nets(r.PathValue("run"), session.NetQuery{Q: lq.q, Sort: lq.sort, Desc: lq.desc, Offset: lq.offset,
			Limit: lq.limit, Facets: lq.facets, PortsOnly: flag(q.Get("ports_only"))})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/nets/{id}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no net row " + r.PathValue("id")}
		}
		d, err := a.NetDetail(r.PathValue("run"), id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, d)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/settings", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		lq := listQuery(q)
		page, err := a.RunSettings(r.PathValue("run"), session.SettingsQuery{Q: lq.q, Sort: lq.sort, Desc: lq.desc, Offset: lq.offset,
			Limit: lq.limit, ShowAll: flag(q.Get("identical"))})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/settings/{row}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		row, err := strconv.Atoi(r.PathValue("row"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no settings row " + r.PathValue("row")}
		}
		d, err := a.SettingDetail(r.PathValue("run"), row)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, d)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/subckts", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		lq := listQuery(q)
		page, err := a.Subckts(r.PathValue("run"), session.SubcktQuery{Q: lq.q, Offset: lq.offset, Limit: lq.limit,
			Facets: lq.facets, ShowAll: flag(q.Get("show_all")), Toggled: q["toggle"]})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/library/rows", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		lq := listQuery(q)
		parent := -1
		if v := q.Get("parent"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "parent: expected an item number"}
			}
			parent = n
		}
		page, err := a.LibraryRows(r.PathValue("run"), session.LibraryQuery{Q: lq.q, Group: q.Get("group"), Parent: parent, Sort: lq.sort,
			Desc: lq.desc, Offset: lq.offset, Limit: lq.limit, Facets: lq.facets})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/library/rows/{row}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		row, err := strconv.Atoi(r.PathValue("row"))
		if err != nil {
			return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no library row " + r.PathValue("row")}
		}
		d, err := a.LibraryDetail(r.PathValue("run"), row)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, d)
		return nil
	})))
	mux.HandleFunc(p+"/runs/{run}/library/matrix", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		lq := listQuery(r.URL.Query())
		m, err := a.LibraryMatrix(r.PathValue("run"), lq.q, lq.offset, lq.limit)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, m)
		return nil
	})))
	mux.HandleFunc(p+"/query/validate", method(http.MethodPost, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		var req api.QueryRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, a.Validate(req))
		return nil
	})))
	mux.HandleFunc(p+"/query/complete", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		cursor, err := strconv.Atoi(q.Get("cursor"))
		if err != nil {
			cursor = len([]rune(q.Get("q")))
		}
		writeJSON(w, http.StatusOK, a.Complete(q.Get("view"), q.Get("run"), q.Get("q"), cursor))
		return nil
	})))
	mux.HandleFunc(p+"/fs/list", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		l, err := a.List(r.URL.Query().Get("path"))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, l)
		return nil
	})))
	mux.HandleFunc(p+"/fs/complete", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		writeJSON(w, http.StatusOK, a.CompletePath(r.URL.Query().Get("prefix")))
		return nil
	})))
	mux.HandleFunc(p+"/source/{side}/{file}", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		from, _ := strconv.Atoi(q.Get("from"))
		to, _ := strconv.Atoi(q.Get("to"))
		lines, err := a.Source(r.PathValue("side"), r.PathValue("file"), from, to)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, lines)
		return nil
	})))
	mux.HandleFunc(p+"/source/{side}/{file}/find", method(http.MethodGet, s.app(func(w http.ResponseWriter, r *http.Request, a *session.Session) error {
		q := r.URL.Query()
		from, _ := strconv.Atoi(q.Get("from"))
		res, err := a.Find(r.PathValue("side"), r.PathValue("file"), q.Get("text"), from)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})))
}

// listParams are the common parameters of a paged listing.
type listParams struct {
	q      string
	sort   string
	desc   bool
	offset int
	limit  int
	facets []string
}

func listQuery(q url.Values) listParams {
	l := listParams{q: q.Get("q")}
	l.offset, _ = strconv.Atoi(q.Get("offset"))
	l.limit, _ = strconv.Atoi(q.Get("limit"))
	if sortSpec := q.Get("sort"); sortSpec != "" {
		k, dir, _ := strings.Cut(strings.Split(sortSpec, ",")[0], ":")
		l.sort, l.desc = k, dir == "desc"
	}
	if f := q.Get("facets"); f != "" {
		l.facets = strings.Split(f, ",")
	}
	return l
}

// flag reads a boolean query parameter.
func flag(v string) bool { return v == "true" || v == "1" || v == "yes" }

type appHandler func(http.ResponseWriter, *http.Request, *session.Session) error

// app adapts a handler that needs the session and answers its errors.
func (s *Server) app(h appHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.App == nil {
			writeError(w, http.StatusServiceUnavailable, "API-E-UNAVAILABLE", "no session")
			return
		}
		if err := h(w, r, s.cfg.App); err != nil {
			var e *session.Error
			if errors.As(err, &e) {
				if e.Status == http.StatusMethodNotAllowed {
					w.Header().Set("Allow", e.Message)
					writeError(w, e.Status, e.Code, "method "+r.Method+" is not allowed here")
					return
				}
				writeJSON(w, e.Status, api.Error{Error: api.ErrorDetail{Code: e.Code, Message: e.Message, Details: e.Details}})
				return
			}
			writeError(w, http.StatusInternalServerError, "API-E-INTERNAL", err.Error())
		}
	}
}

func methodErr(r *http.Request, allow string) error {
	return &session.Error{Status: http.StatusMethodNotAllowed, Code: "API-E-METHOD", Message: allow}
}

func readJSON(r *http.Request, v any) error {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "application/json" {
		return &session.Error{Status: http.StatusUnsupportedMediaType, Code: "API-E-BAD-REQUEST", Message: "expected a JSON body (Content-Type: application/json)"}
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	if err := dec.Decode(v); err != nil {
		return &session.Error{Status: http.StatusBadRequest, Code: "API-E-BAD-REQUEST", Message: "invalid JSON body: " + err.Error()}
	}
	return nil
}

func (s *Server) handleSide(w http.ResponseWriter, r *http.Request, a *session.Session) error {
	side := r.PathValue("side")
	switch r.Method {
	case http.MethodGet:
		st, err := a.Side(side)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, st)
	case http.MethodPut:
		var req api.LoadRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		job, err := a.Load(side, req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, api.JobStarted{Job: job})
	case http.MethodPatch:
		var req api.SidePatch
		if err := readJSON(r, &req); err != nil {
			return err
		}
		job, err := a.Patch(side, req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, api.JobStarted{Job: job})
	case http.MethodDelete:
		if err := a.Unload(side); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		return methodErr(r, "GET, PUT, PATCH, DELETE")
	}
	return nil
}

func (s *Server) handleSideSub(w http.ResponseWriter, r *http.Request, a *session.Session) error {
	side, what := r.PathValue("side"), r.PathValue("what")
	q := r.URL.Query()
	switch what {
	case "paste":
		if r.Method != http.MethodPost {
			return methodErr(r, "POST")
		}
		var req api.PasteRequest
		if err := readJSON(r, &req); err != nil {
			return err
		}
		job, err := a.Paste(side, req)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusAccepted, api.JobStarted{Job: job})
	case "upload":
		if r.Method != http.MethodPost {
			return methodErr(r, "POST")
		}
		return s.handleUpload(w, r, a, side)
	case "devices":
		if r.Method != http.MethodGet {
			return methodErr(r, "GET")
		}
		sq := session.SideDeviceQuery{Q: q.Get("q")}
		sq.Offset, _ = strconv.Atoi(q.Get("offset"))
		sq.Limit, _ = strconv.Atoi(q.Get("limit"))
		if sortSpec := q.Get("sort"); sortSpec != "" {
			k, dir, _ := strings.Cut(sortSpec, ":")
			sq.Sort, sq.Desc = k, dir == "desc"
		}
		page, err := a.SideDevices(side, sq)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
		return nil
	case "sections":
		if r.Method != http.MethodGet {
			return methodErr(r, "GET")
		}
		secs, err := a.Sections(side)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, secs)
	case "settings":
		if r.Method != http.MethodGet {
			return methodErr(r, "GET")
		}
		sq := ir.SettingsQuery{Kind: q.Get("kind"), Library: q.Get("library") == "true"}
		switch sq.Kind {
		case "", "all", "options", "params":
		default:
			return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "kind must be options, params or all"}
		}
		// At most 50 settings per list by default, as nvn parse
		// --settings; max=0 lists them all.
		sq.Max = 50
		if v := q.Get("max"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "max must be a number, 0 or more"}
			}
			sq.Max = n
		}
		doc, err := a.SideSettings(side, sq)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, doc)
	case "includes":
		if r.Method != http.MethodGet {
			return methodErr(r, "GET")
		}
		t, err := a.Includes(side)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, t)
	case "diagnostics":
		if r.Method != http.MethodGet {
			return methodErr(r, "GET")
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit <= 0 || limit > 1000 {
			limit = 1000
		}
		page, err := a.Diagnostics(side, offset, limit, q.Get("severity"))
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, page)
	default:
		return &session.Error{Status: 404, Code: "API-E-NOT-FOUND", Message: "no such API endpoint"}
	}
	return nil
}

// handleUpload writes the files of a multipart upload into a new private
// directory, preserving their relative paths, and loads the side from it.
// Each part's file name is its relative path (a dropped folder).
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request, a *session.Session, side string) error {
	mr, err := r.MultipartReader()
	if err != nil {
		return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "expected a multipart upload"}
	}
	dir, err := a.NewUploadDir(side)
	if err != nil {
		return err
	}
	var files []string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "upload: " + err.Error()}
		}
		// The file name is the relative path of the file; FileName()
		// would keep only its last element.
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		if name == "" {
			continue
		}
		rel, ok := cleanRelative(name)
		if !ok {
			return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: fmt.Sprintf("invalid file name %q", name)}
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: fmt.Sprintf("upload %s: %v", rel, err)}
		}
		_, cerr := io.Copy(f, part)
		if err := f.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: fmt.Sprintf("upload %s: %v", rel, cerr)}
		}
		files = append(files, dst)
	}
	if len(files) == 0 {
		return &session.Error{Status: 400, Code: "API-E-BAD-REQUEST", Message: "the upload holds no file"}
	}
	single := ""
	if len(files) == 1 {
		single = files[0]
	} else if root := commonRoot(dir, files); root != dir {
		dir = root
	}
	job, err := a.LoadUpload(side, dir, single)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, api.JobStarted{Job: job})
	return nil
}

// cleanRelative accepts a relative path without "..", hidden-free or not.
func cleanRelative(name string) (string, bool) {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) {
		return "", false
	}
	c := path.Clean(name)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	return c, true
}

// commonRoot is the deepest directory under dir that holds every file
// (a dropped folder "x" gives files "x/…": its root is dir/x).
func commonRoot(dir string, files []string) string {
	root := filepath.Dir(files[0])
	for _, f := range files[1:] {
		for !strings.HasPrefix(f, root+string(filepath.Separator)) && len(root) > len(dir) {
			root = filepath.Dir(root)
		}
	}
	if len(root) < len(dir) {
		return dir
	}
	return root
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request, a *session.Session) error {
	q := r.URL.Query()
	dq := session.DeviceQuery{Q: q.Get("q")}
	dq.Offset, _ = strconv.Atoi(q.Get("offset"))
	dq.Limit, _ = strconv.Atoi(q.Get("limit"))
	if sortSpec := q.Get("sort"); sortSpec != "" {
		k, dir, _ := strings.Cut(strings.Split(sortSpec, ",")[0], ":")
		dq.Sort, dq.Desc = k, dir == "desc"
	}
	if f := q.Get("facets"); f != "" {
		dq.Facets = strings.Split(f, ",")
	}
	page, err := a.Devices(r.PathValue("run"), dq)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, page)
	return nil
}

// handleExport downloads an export of a run: format=json (default),
// html or csv&view=devices|capacitance|nets|subcircuits; q is the query
// of the Devices view (specs/reports/exports.md).
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request, a *session.Session) error {
	q := r.URL.Query()
	req := session.ExportRequest{Format: q.Get("format"), View: q.Get("view"), Q: q.Get("q")}
	// Errors found before the first byte are answered as JSON, not
	// downloaded as a file.
	return a.Export(r.PathValue("run"), req, func(contentType, name string) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(name, `"`, "_")+"\"; filename*=UTF-8''"+url.PathEscape(name))
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}, w)
}

// writeEvent writes one server-sent event.
func writeEvent(w io.Writer, name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	return err
}
