package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/session"
)

func newAppServer(t *testing.T) (*Server, *session.Session) {
	o := compare.Defaults()
	_ = o.ApplyPreset(compare.DefaultPreset)
	app := session.New(session.Config{Version: "test", Pool: parallel.New(2), TmpDir: t.TempDir(), Options: o})
	t.Cleanup(app.Close)
	return newTestServer(t, func(c *Config) { c.App = app }), app
}

func call(t *testing.T, s *Server, method, target, body string, out any) int {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if out != nil && w.Code < 300 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, target, err, w.Body.String())
		}
	}
	if w.Code >= 400 && out != nil {
		if e, ok := out.(*api.Error); ok {
			_ = json.Unmarshal(w.Body.Bytes(), e)
		}
	}
	return w.Code
}

func TestLoadCompareOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	fx, _ := filepath.Abs("../../testdata/compare/param-tolerance")
	for _, side := range []string{"a", "b"} {
		var js api.JobStarted
		body := `{"paths":["` + filepath.Join(fx, side, "top.cir") + `"]}`
		if code := call(t, s, "PUT", "/api/v1/sides/"+side, body, &js); code != 202 || js.Job == "" {
			t.Fatalf("PUT side %s: %d", side, code)
		}
		app.Wait(js.Job)
	}
	var sd api.Side
	if call(t, s, "GET", "/api/v1/sides/a", "", &sd); sd.State != api.SideLoaded {
		t.Fatalf("side a = %+v", sd)
	}
	var presets []api.Preset
	if call(t, s, "GET", "/api/v1/presets", "", &presets); len(presets) != 4 {
		t.Fatalf("presets = %d", len(presets))
	}
	opts, _ := json.Marshal(api.RunRequest{Options: presets[0].Options})
	var rs api.RunStarted
	if code := call(t, s, "POST", "/api/v1/runs", string(opts), &rs); code != 202 {
		t.Fatalf("POST runs: %d", code)
	}
	if j := app.Wait(rs.Job); j.State != "done" {
		t.Fatalf("job = %+v", j)
	}
	var job api.Job
	if call(t, s, "GET", "/api/v1/jobs/"+rs.Job, "", &job); job.State != "done" || job.Run != rs.Run {
		t.Errorf("job = %+v", job)
	}
	var page api.DevicePage
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/devices?q=type:nmos&sort=instance:desc&facets=status,type&limit=10", "", &page); code != 200 {
		t.Fatalf("devices: %d", code)
	}
	if len(page.Facets["status"]) == 0 || page.Error != nil {
		t.Errorf("page = %+v", page)
	}
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/devices?sort=size", "", nil); code != 400 {
		t.Errorf("bad sort: %d", code)
	}
	var sum api.RunSummary
	if code := call(t, s, "PATCH", "/api/v1/runs/"+rs.Run+"/classification", `{"tolerance":0.2}`, &sum); code != 200 || sum.Version != 1 {
		t.Errorf("PATCH classification: %d %+v", code, sum)
	}
	var det api.DeviceDetail
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/devices/1", "", &det); code != 200 || det.Row.ID != 1 {
		t.Errorf("detail: %d", code)
	}
	var v api.QueryValidation
	call(t, s, "POST", "/api/v1/query/validate", `{"view":"devices","q":"modle:x","run":"`+rs.Run+`"}`, &v)
	if v.OK || len(v.Errors) != 1 || v.Errors[0].Suggestion != "model" {
		t.Errorf("validate = %+v", v)
	}
	var c api.QueryCompletion
	call(t, s, "GET", "/api/v1/query/complete?view=devices&q=stat&cursor=4&run="+rs.Run, "", &c)
	if len(c.Candidates) != 1 || c.Candidates[0].Text != "status" {
		t.Errorf("complete = %+v", c)
	}
	var caps api.CapPage
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/caps?ground_merge=true&outside_only=false&sort=pair:asc&facets=outside,net", "", &caps); code != 200 || caps.Error != nil {
		t.Errorf("caps: %d %+v", code, caps)
	}
	var started api.JobStarted
	if code := call(t, s, "POST", "/api/v1/runs/"+rs.Run+"/caps/0/rescan?side=b&ground_merge=true", "", &started); code != 202 || started.Job == "" {
		t.Errorf("rescan: %d %+v", code, started)
	}
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/caps/0/rescan?side=b", "", nil); code != 405 {
		t.Errorf("GET rescan: %d", code)
	}
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/caps/999999/elements?side=a", "", nil); code != 404 {
		t.Errorf("unknown cap pair: %d", code)
	}
	var nets api.NetPage
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/nets?facets=method,kind", "", &nets); code != 200 || nets.Total == 0 {
		t.Errorf("nets: %d %+v", code, nets)
	}
	var nd api.NetDetail
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/nets/0", "", &nd); code != 200 || nd.Row.ID != 0 {
		t.Errorf("net detail: %d", code)
	}
	var sub api.SubcktPage
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/subckts?show_all=true&toggle=X1", "", &sub); code != 200 || sub.Total == 0 {
		t.Errorf("subckts: %d %+v", code, sub)
	}
	call(t, s, "POST", "/api/v1/query/validate", `{"view":"capacitance","q":"pair:a","run":"`+rs.Run+`"}`, &v)
	if v.OK {
		t.Errorf("pair with one value accepted: %+v", v)
	}
	r := httptest.NewRequest("GET", "/api/v1/runs/"+rs.Run+"/export?format=json", nil)
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") || !json.Valid(w.Body.Bytes()) {
		t.Errorf("export: %d", w.Code)
	}
	get := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		r.Host = "127.0.0.1:43127"
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	base := "/api/v1/runs/" + rs.Run + "/export"
	if w := get(base + "?format=html&q=type:nmos"); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `filename="nvn-top-vs-top-`) || !strings.Contains(w.Body.String(), "type:nmos") {
		t.Errorf("html export: %d %v", w.Code, w.Header())
	}
	if w := get(base + "?format=csv&view=devices&q=" + url.QueryEscape("status:identical,mismatch")); w.Code != 200 ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "-devices.csv") || strings.Count(w.Body.String(), "\n") != 5 {
		t.Errorf("csv export: %d %q", w.Code, w.Body.String())
	}
	if w := get(base + "?format=csv&view=nets"); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "net_a,net_b,") {
		t.Errorf("nets csv: %d", w.Code)
	}
	for _, bad := range []string{"?format=pdf", "?format=csv&view=source", "?format=csv&q=modle:x"} {
		if w := get(base + bad); w.Code != 400 || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	// Covers: REQ-UI-023 (exports written at a path chosen on the host)
	dir := t.TempDir()
	var wf api.WrittenFile
	if code := call(t, s, "POST", base, `{"format":"html","q":"type:nmos","path":"`+dir+`"}`, &wf); code != 200 ||
		filepath.Dir(wf.Path) != dir || !strings.HasPrefix(filepath.Base(wf.Path), "nvn-top-vs-top-") || !strings.HasSuffix(wf.Path, ".html") {
		t.Fatalf("export to a folder: %d %+v", code, wf)
	}
	if b, err := os.ReadFile(wf.Path); err != nil || !strings.Contains(string(b), "type:nmos") {
		t.Errorf("written report: %v", err)
	}
	named := filepath.Join(dir, "devices.csv")
	body := `{"format":"csv","view":"devices","path":"` + named + `"}`
	if code := call(t, s, "POST", base, body, &wf); code != 200 || wf.Path != named {
		t.Errorf("export to a file: %d %+v", code, wf)
	}
	var e api.Error
	if code := call(t, s, "POST", base, body, &e); code != 409 || e.Error.Code != "API-E-EXISTS" || e.Error.Details["path"] != named {
		t.Errorf("existing file: %d %+v", code, e)
	}
	if code := call(t, s, "POST", base, `{"format":"json","overwrite":true,"path":"`+named+`"}`, &wf); code != 200 {
		t.Errorf("overwrite: %d", code)
	}
	if b, _ := os.ReadFile(named); !json.Valid(b) {
		t.Errorf("overwritten file is not the JSON export")
	}
	for _, bad := range []string{`{"format":"pdf","path":"` + filepath.Join(dir, "x.pdf") + `"}`, `{"path":"rel.json"}`,
		`{"path":"` + filepath.Join(dir, "no", "x.json") + `"}`, `{"format":"csv","q":"modle:x","path":"` + filepath.Join(dir, "y.csv") + `"}`} {
		if code := call(t, s, "POST", base, bad, nil); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("files written: %d, want 2", len(ents))
	}
	if code := call(t, s, "PUT", base, `{}`, nil); code != 405 {
		t.Errorf("PUT export: %d", code)
	}
	if code := call(t, s, "GET", "/api/v1/runs/r99", "", nil); code != 404 {
		t.Errorf("unknown run: %d", code)
	}
	if code := call(t, s, "POST", "/api/v1/sides/swap", "", nil); code != 200 {
		t.Errorf("swap: %d", code)
	}
	if code := call(t, s, "DELETE", "/api/v1/sides/b", "", nil); code != 204 {
		t.Errorf("unload: %d", code)
	}
	if code := call(t, s, "POST", "/api/v1/sides/a", "", nil); code != 405 {
		t.Errorf("POST side: %d", code)
	}
	if code := call(t, s, "PUT", "/api/v1/sides/c", `{"paths":["x"]}`, nil); code != 404 {
		t.Errorf("side c: %d", code)
	}
}

func TestRequestBodies(t *testing.T) {
	s, _ := newAppServer(t)
	r := httptest.NewRequest("PUT", "/api/v1/sides/a", strings.NewReader(`{"paths":[]}`))
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain body: %d", w.Code)
	}
	var e api.Error
	if code := call(t, s, "PUT", "/api/v1/sides/a", `{"paths":`, &e); code != 400 {
		t.Errorf("bad JSON: %d", code)
	}
}

// Covers: REQ-IN-001
func TestUploadFolder(t *testing.T) {
	s, app := newAppServer(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for name, text := range map[string]string{
		"design/top.sp":        "* top\n.include 'cells/inv.inc'\nX1 a b inv\n.end\n",
		"design/cells/inv.inc": ".subckt inv a b\nR1 a b 1k\n.ends\n",
	} {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(text))
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/api/v1/sides/a/upload", &body)
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var js api.JobStarted
	_ = json.Unmarshal(w.Body.Bytes(), &js)
	app.Wait(js.Job)
	sd, _ := app.Side("a")
	if sd.State != api.SideLoaded || sd.Summary.EntryName != "top.sp" || sd.Summary.Files != 2 || sd.Summary.MissingIncludes != 0 {
		t.Errorf("uploaded side = %+v %+v", sd, sd.Summary)
	}
	// Paths escaping the upload directory are refused.
	body.Reset()
	mw = multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "../evil.sp")
	_, _ = fw.Write([]byte("x"))
	_ = mw.Close()
	r = httptest.NewRequest("POST", "/api/v1/sides/b/upload", &body)
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Errorf("../ upload: %d", w.Code)
	}
}

func TestEventsCarrySessionEvents(t *testing.T) {
	s, app := newAppServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
	req.Host = "127.0.0.1:43127"
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf) // heartbeat
	if !strings.Contains(string(buf[:n]), "heartbeat") {
		t.Fatalf("first event: %q", buf[:n])
	}
	time.Sleep(20 * time.Millisecond)
	fx, _ := filepath.Abs("../../testdata/compare/param-tolerance/a/top.cir")
	if _, err := app.Load("a", api.LoadRequest{Paths: []string{fx}}); err != nil {
		t.Fatal(err)
	}
	got := ""
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(got, "event: job.done") && time.Now().Before(deadline) {
		n, err := resp.Body.Read(buf)
		got += string(buf[:n])
		if err != nil {
			break
		}
	}
	if !strings.Contains(got, "event: side.changed") || !strings.Contains(got, "event: job.done") {
		t.Errorf("events: %q", got)
	}
}

// Review of PR 6, point 6: an export of a missing run is a JSON error, not a download.
func TestExportOfMissingRun(t *testing.T) {
	s, _ := newAppServer(t)
	r := httptest.NewRequest("GET", "/api/v1/runs/r7/export?format=json", nil)
	r.Host = "127.0.0.1:43127"
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 404 || w.Header().Get("Content-Disposition") != "" || !strings.Contains(w.Body.String(), "API-E-NOT-FOUND") {
		t.Errorf("export of a missing run: %d %q %s", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
}

// Covers: PUT /presets/{name} (specs/api/http-api.md)
func TestSavePresetErrors(t *testing.T) {
	s, _ := newAppServer(t)
	var presets []api.Preset
	call(t, s, "GET", "/api/v1/presets", "", &presets)
	body, _ := json.Marshal(api.SavePresetRequest{Options: presets[0].Options})
	var e api.Error
	if code := call(t, s, "PUT", "/api/v1/presets/Cross-simulator", string(body), &e); code != 400 || e.Error.Code != "CFG-E-PRESET-NAME" {
		t.Errorf("built-in name: %d %+v", code, e)
	}
	// The test session has no config directory.
	if code := call(t, s, "PUT", "/api/v1/presets/Mine", string(body), &e); code != 409 || e.Error.Code != "CFG-E-PRESET-SAVE" {
		t.Errorf("no store: %d %+v", code, e)
	}
	if code := call(t, s, "POST", "/api/v1/presets/Mine", string(body), nil); code != 405 {
		t.Errorf("POST: %d", code)
	}
}

// Covers: the waiver routes of specs/api/http-api.md
func TestWaiversOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	fx, _ := filepath.Abs("../../testdata/compare/param-tolerance")
	for _, side := range []string{"a", "b"} {
		var js api.JobStarted
		call(t, s, "PUT", "/api/v1/sides/"+side, `{"paths":["`+filepath.Join(fx, side, "top.cir")+`"]}`, &js)
		app.Wait(js.Job)
	}
	var presets []api.Preset
	call(t, s, "GET", "/api/v1/presets", "", &presets)
	opts, _ := json.Marshal(api.RunRequest{Options: presets[0].Options})
	var rs api.RunStarted
	call(t, s, "POST", "/api/v1/runs", string(opts), &rs)
	app.Wait(rs.Job)

	var e api.Error
	if code := call(t, s, "POST", "/api/v1/waivers", `{"run":"`+rs.Run+`","row":0}`, &e); code != 409 || e.Error.Code != "CMP-E-WAIVER-FILE" {
		t.Errorf("no waiver file: %d %+v", code, e)
	}
	path := filepath.Join(t.TempDir(), "w.toml")
	var list api.WaiverList
	if code := call(t, s, "PUT", "/api/v1/waivers/file", `{"path":"`+path+`"}`, &list); code != 200 || list.File != path || list.Exists {
		t.Fatalf("PUT file: %d %+v", code, list)
	}
	if code := call(t, s, "POST", "/api/v1/waivers", `{"run":"`+rs.Run+`","row":0,"reason":"r"}`, &list); code != 200 || len(list.Waivers) != 1 {
		t.Fatalf("POST: %d %+v", code, list)
	}
	id := list.Waivers[0].ID
	if code := call(t, s, "PATCH", "/api/v1/waivers/"+id, `{"reason":"new"}`, &list); code != 200 || list.Waivers[0].Reason != "new" {
		t.Errorf("PATCH: %d %+v", code, list)
	}
	if code := call(t, s, "GET", "/api/v1/waivers?run="+rs.Run, "", &list); code != 200 || list.Run != rs.Run || list.Waivers[0].Status != "applied" {
		t.Errorf("GET: %d %+v", code, list)
	}
	if code := call(t, s, "DELETE", "/api/v1/waivers/"+id, "", &list); code != 200 || len(list.Waivers) != 0 {
		t.Errorf("DELETE: %d %+v", code, list)
	}
	if code := call(t, s, "DELETE", "/api/v1/waivers/"+id, "", &e); code != 404 {
		t.Errorf("DELETE again: %d", code)
	}
	if code := call(t, s, "PUT", "/api/v1/waivers", "{}", nil); code != 405 {
		t.Errorf("PUT /waivers: %d", code)
	}
}

func TestSideDevicesOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	fx, _ := filepath.Abs("../../testdata/compare/param-tolerance/a/top.cir")
	var js api.JobStarted
	call(t, s, "PUT", "/api/v1/sides/a", `{"paths":["`+fx+`"]}`, &js)
	app.Wait(js.Job)
	var page api.SideDevicePage
	if code := call(t, s, "GET", "/api/v1/sides/a/devices?q=type:mos&sort=instance:desc&limit=1", "", &page); code != 200 ||
		page.Total != 2 || len(page.Rows) != 1 || page.Rows[0].Path != "M2" {
		t.Errorf("devices: %d %+v", code, page)
	}
	if code := call(t, s, "GET", "/api/v1/sides/b/devices", "", nil); code != 409 {
		t.Errorf("empty side: %d", code)
	}
	if code := call(t, s, "POST", "/api/v1/sides/a/devices", "{}", nil); code != 405 {
		t.Errorf("POST: %d", code)
	}
}

func TestPresetFilesOverHTTP(t *testing.T) {
	s, _ := newAppServer(t)
	var e api.Error
	// The test session has no preset store.
	if code := call(t, s, "GET", "/api/v1/presets/Mine", "", &e); code != 409 || e.Error.Code != "CFG-E-PRESET-SAVE" {
		t.Errorf("export without a store: %d %+v", code, e)
	}
	if code := call(t, s, "POST", "/api/v1/presets/import", `{"file_name":"x.toml","content":"version = 1\n"}`, &e); code != 409 {
		t.Errorf("import without a store: %d %+v", code, e)
	}
	// Covers: REQ-API-002 (routes; the session tests cover the files)
	if code := call(t, s, "POST", "/api/v1/presets/Mine/export", `{"path":"/tmp"}`, &e); code != 409 || e.Error.Code != "CFG-E-PRESET-SAVE" {
		t.Errorf("export to a path without a store: %d %+v", code, e)
	}
	if code := call(t, s, "GET", "/api/v1/presets/Mine/export", "", nil); code != 405 {
		t.Errorf("GET preset export: %d", code)
	}
}

// Covers: REQ-CLI-031
func TestSideSettingsOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	fx, _ := filepath.Abs("../../testdata/parse/spectre/options-override/top.scs")
	var js api.JobStarted
	call(t, s, "PUT", "/api/v1/sides/a", `{"paths":["`+fx+`"]}`, &js)
	app.Wait(js.Job)
	var doc struct {
		Schema  string           `json:"schema"`
		Options []map[string]any `json:"options"`
		Params  []map[string]any `json:"params"`
		Omitted map[string]int   `json:"omitted"`
	}
	if code := call(t, s, "GET", "/api/v1/sides/a/settings", "", &doc); code != 200 || doc.Schema != "nvn.parse-settings/1" ||
		len(doc.Options) != 4 || len(doc.Params) != 1 || doc.Omitted["library_params"] != 2 {
		t.Errorf("settings: %d %+v", code, doc)
	}
	doc.Options, doc.Params = nil, nil
	if code := call(t, s, "GET", "/api/v1/sides/a/settings?kind=params&library=true&max=2", "", &doc); code != 200 ||
		len(doc.Options) != 0 || len(doc.Params) != 2 || doc.Omitted["params"] != 1 {
		t.Errorf("params: %d %+v", code, doc)
	}
	if code := call(t, s, "GET", "/api/v1/sides/a/settings?kind=nope", "", nil); code != 400 {
		t.Errorf("bad kind: %d", code)
	}
	if code := call(t, s, "GET", "/api/v1/sides/b/settings", "", nil); code != 409 {
		t.Errorf("empty side: %d", code)
	}
}

// Covers: REQ-UI-024, the settings routes of specs/api/http-api.md
func TestRunSettingsOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	fx, _ := filepath.Abs("../../testdata/compare/settings-cross-dialect")
	for side, f := range map[string]string{"a": "a/top.sp", "b": "b/top.scs"} {
		var js api.JobStarted
		call(t, s, "PUT", "/api/v1/sides/"+side, `{"paths":["`+filepath.Join(fx, f)+`"]}`, &js)
		app.Wait(js.Job)
	}
	var presets []api.Preset
	call(t, s, "GET", "/api/v1/presets", "", &presets)
	o := presets[0].Options
	o.Extra = append(o.Extra, "ignore_options=prob*")
	opts, _ := json.Marshal(api.RunRequest{Options: o})
	var rs api.RunStarted
	call(t, s, "POST", "/api/v1/runs", string(opts), &rs)
	app.Wait(rs.Job)
	var sum api.RunSummary
	if call(t, s, "GET", "/api/v1/runs/"+rs.Run, "", &sum); !sum.SettingsCompared || sum.SettingsDiffer != 6 {
		t.Fatalf("summary: compared %v, %d differ", sum.SettingsCompared, sum.SettingsDiffer)
	}
	var page api.SettingsPage
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings", "", &page); code != 200 || page.Total != 7 || page.Rows != 12 {
		t.Fatalf("settings: %d %+v", code, page)
	}
	call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings?identical=true&q=kind:param", "", &page)
	if page.Total != 4 || page.Items[0].Kind != "param" {
		t.Errorf("identical params: %+v", page)
	}
	var dvt api.SettingRow
	for _, r := range page.Items {
		if r.NameA == "dvt" {
			dvt = r
		}
	}
	if !dvt.Library || dvt.SourceA.Location != "models.lib:3" || dvt.SourceB.Line != 4 {
		t.Errorf("dvt row %+v", dvt)
	}
	var probe api.SettingsPage
	call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings?q=name:probe", "", &probe)
	if len(probe.Items) != 1 || probe.Items[0].IgnoredBy != "ignore_options" {
		t.Errorf("probe row: %+v", probe.Items)
	}
	var d api.SettingDetail
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings/0", "", &d); code != 200 || d.Row.NameA != "abstol" ||
		len(d.DefsA) != 2 || !d.DefsA[1].Effective || len(d.DefsB) != 1 {
		t.Errorf("detail: %d %+v", code, d)
	}
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings/99", "", nil); code != 404 {
		t.Errorf("missing row: %d", code)
	}
	// Mark as expected on the vdd row, then re-classify with ignore_global_params.
	path := filepath.Join(t.TempDir(), "w.toml")
	var list api.WaiverList
	call(t, s, "PUT", "/api/v1/waivers/file", `{"path":"`+path+`"}`, &list)
	vdd := -1
	for _, r := range page.Items {
		if r.NameA == "vdd" {
			vdd = r.ID
		}
	}
	if code := call(t, s, "POST", "/api/v1/waivers", fmt.Sprintf(`{"run":%q,"row":%d,"setting":true}`, rs.Run, vdd), &list); code != 200 ||
		len(list.Waivers) != 1 || list.Waivers[0].Target.Kind != "param" || list.Waivers[0].Expect.B != "900m" {
		t.Fatalf("mark: %d %+v", code, list)
	}
	if call(t, s, "GET", "/api/v1/runs/"+rs.Run, "", &sum); sum.SettingsDiffer != 5 {
		t.Errorf("after the waiver: %d differ", sum.SettingsDiffer)
	}
	if code := call(t, s, "PATCH", "/api/v1/runs/"+rs.Run+"/classification", `{"ignore_global_params":["*"]}`, &sum); code != 200 || sum.SettingsDiffer != 3 {
		t.Errorf("ignore_global_params: %d, %d differ", code, sum.SettingsDiffer)
	}
}

// Covers: REQ-PAR-063, REQ-CMP-104
//
// The detail of a command of a cumulative option gives its own
// definition, also when one statement holds several commands.
func TestCumulativeSettingOverHTTP(t *testing.T) {
	s, app := newAppServer(t)
	dir := t.TempDir()
	for side, opts := range map[string]string{
		"a": ".option xa_cmd=\"dc 1\" xa_cmd=\"core 2\"\n.option xa_cmd=\"speed 0\"\n",
		"b": ".option xa_cmd=\"dc 1\"\n.option xa_cmd=\"core 4\"\n.option xa_cmd=\"speed 0\"\n",
	} {
		f := filepath.Join(dir, side+".sp")
		if err := os.WriteFile(f, []byte("* "+side+"\n"+opts+".subckt top a b\nR1 a b 1k\n.ends\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var js api.JobStarted
		call(t, s, "PUT", "/api/v1/sides/"+side, `{"paths":["`+f+`"]}`, &js)
		app.Wait(js.Job)
	}
	var presets []api.Preset
	call(t, s, "GET", "/api/v1/presets", "", &presets)
	opts, _ := json.Marshal(api.RunRequest{Options: presets[0].Options})
	var rs api.RunStarted
	call(t, s, "POST", "/api/v1/runs", string(opts), &rs)
	app.Wait(rs.Job)
	var d api.SettingDetail
	if code := call(t, s, "GET", "/api/v1/runs/"+rs.Run+"/settings/1", "", &d); code != 200 || d.Row.Status != "mismatch" ||
		len(d.DefsA) != 1 || d.DefsA[0].Value.Raw != `"core 2"` || d.DefsA[0].Source.Line != 2 ||
		len(d.DefsB) != 1 || d.DefsB[0].Value.Raw != `"core 4"` || d.DefsB[0].Source.Line != 3 {
		t.Errorf("detail: %d %+v", code, d)
	}
}
