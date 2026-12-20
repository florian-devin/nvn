package session

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/export"
)

// ExportRequest is an export of a run (GET /runs/{run}/export).
type ExportRequest struct {
	// Format is json (default), html or csv.
	Format string
	// View is the table of a CSV export: devices (default), capacitance,
	// nets or subcircuits; in library mode sections, models (default)
	// or model-params.
	View string
	// Q is the query of the Devices view: the device rows of the HTML
	// report and of devices.csv are those the view lists ("" = all rows);
	// in library mode, a query of the Models view.
	Q string
}

// ExportStart is called before an export is written, with its content
// type and default file name.
type ExportStart func(contentType, fileName string)

// Export writes an export of a run (specs/reports/exports.md): the JSON
// result, the HTML report or the CSV table of a view, with the input
// digests, the date and the resources used.
func (s *Session) Export(id string, req ExportRequest, start ExportStart, w io.Writer) error {
	format := req.Format
	if format == "" {
		format = "json"
	}
	view := req.View
	if format == "csv" && view == "" {
		view = "devices"
	}
	if format != "json" && format != "html" && format != "csv" {
		return errorf(400, "API-E-BAD-REQUEST", "unknown export format %q (expected json, html or csv)", format)
	}
	r, err := s.doneRun(id)
	if err != nil {
		return err
	}
	r.mu.RLock()
	isLib := r.lib != nil
	r.mu.RUnlock()
	if isLib && format == "csv" && (req.View == "" || req.View == "devices") {
		view = "models"
	}
	if _, ok := export.LibraryViews[view]; isLib && format == "csv" && !ok && view != "devices" {
		return errorf(400, "API-E-BAD-REQUEST", "unknown view %q (expected sections, models or model-params)", view)
	}
	if _, ok := export.Views[view]; !isLib && format == "csv" && !ok {
		return errorf(400, "API-E-BAD-REQUEST", "unknown view %q (expected devices, capacitance, nets or subcircuits)", view)
	}
	// A snapshot is taken under the lock, which is then released while
	// the export is written: a reclassification replaces r.res and r.st
	// with new values and never changes the old ones.
	r.mu.RLock()
	src, st, nls := r.res, r.st, r.nls
	r.mu.RUnlock()
	var keep func(int) bool
	q := strings.TrimSpace(req.Q)
	if q != "" && format != "json" && isLib {
		if keep, err = LibraryMatcher(src, s.cfg.Pool)(q); err != nil {
			return errorf(400, "FLT-E-QUERY", "%v", err)
		}
	} else if q != "" && format != "json" {
		if keep, err = st.match(q); err != nil {
			return errorf(400, "FLT-E-QUERY", "%v", err)
		}
	}
	// Exports add the digests and run information to a copy that shares
	// the rows: the stored result is not changed.
	res := *src
	res.Inputs = map[string]compare.SideInfo{}
	for k, v := range src.Inputs {
		v.Files = append([]compare.FileInfo{}, v.Files...)
		res.Inputs[k] = v
	}
	res.Run = &compare.RunInfo{Date: s.cfg.Now().UTC().Format(time.RFC3339),
		Resources: &compare.RunResources{Workers: s.Workers(), WorkersSource: s.cfg.WorkersSource,
			MemoryLimit: s.cfg.MemoryLimit, MemorySource: s.cfg.MemorySource}}
	if keep != nil {
		res.Run.View = q
	}
	if format != "csv" { // the CSV tables do not show the inputs
		export.HashInputs(&res, s.cfg.Pool, true, &s.digests)
	}
	now := s.cfg.Now()
	bw := bufio.NewWriterSize(w, 1<<20)
	kind := format
	if isLib && format == "csv" {
		kind = "csv-lib"
	}
	switch kind {
	case "json":
		start("application/json; charset=utf-8", export.FileName(&res, now, "json"))
		enc := json.NewEncoder(bw)
		enc.SetEscapeHTML(false)
		err = enc.Encode(&res)
	case "html":
		start("text/html; charset=utf-8", export.FileName(&res, now, "html"))
		err = export.WriteHTML(bw, &res, export.ReportOptions{Keep: keep, Netlists: nls})
	case "csv-lib":
		start("text/csv; charset=utf-8", strings.TrimSuffix(export.FileName(&res, now, "csv"), ".csv")+"-"+export.LibraryViews[view])
		switch view {
		case "sections":
			err = export.WriteSections(bw, &res)
		case "model-params":
			err = export.WriteModelParams(bw, &res, keep)
		default:
			err = export.WriteModels(bw, &res, keep)
		}
	default:
		start("text/csv; charset=utf-8", strings.TrimSuffix(export.FileName(&res, now, "csv"), ".csv")+"-"+export.Views[view])
		switch view {
		case "devices":
			err = export.WriteDevices(bw, &res, keep, nil)
		case "capacitance":
			err = export.WriteCapacitance(bw, &res, nil)
		case "nets":
			err = export.WriteNets(bw, &res, nil)
		case "settings":
			err = export.WriteSettings(bw, &res)
		default:
			err = export.WriteSubcircuits(bw, &res)
		}
	}
	if err != nil {
		return err
	}
	return bw.Flush()
}

// ExportTo writes an export of a run at a path on the host that the user
// chose (POST /runs/{run}/export, REQ-UI-023): an absolute file path, or
// a folder where the export gets its default file name. It answers the
// absolute path written; 409 API-E-EXISTS when the file exists and
// overwrite is false. Nothing is left at the path when the export fails.
func (s *Session) ExportTo(id string, req ExportRequest, path string, overwrite bool) (string, error) {
	var c *chosenFile
	var startErr error
	w := writerFunc(func(p []byte) (int, error) {
		if startErr != nil {
			return 0, startErr
		}
		return c.Write(p)
	})
	err := s.Export(id, req, func(_, name string) {
		p, err := resolveChosen(path, overwrite, name)
		if err != nil {
			startErr = err
			return
		}
		c = &chosenFile{path: p, overwrite: overwrite}
	}, w)
	if c == nil {
		if err == nil {
			err = startErr
		}
		if err == nil {
			err = errorf(500, "API-E-INTERNAL", "the export wrote nothing")
		}
		return "", err
	}
	if startErr != nil {
		err = startErr
	}
	if err := c.finish(err); err != nil {
		return "", err
	}
	return c.path, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
