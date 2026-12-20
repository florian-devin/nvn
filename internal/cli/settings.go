package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// settingsQuery is what nvn parse --settings lists (REQ-CLI-031).
func (o *options) settingsQuery() ir.SettingsQuery {
	return ir.SettingsQuery{Kind: o.settings, Max: o.maxSettings, Library: o.library}
}

// writeSettings writes the nvn.parse-settings/1 document as compact JSON.
func writeSettings(w io.Writer, doc *ir.SettingsDoc) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}

// shortPath writes a path relative to dir when it is below it.
func shortPath(p, dir string) string {
	if dir == "" {
		return p
	}
	if r, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

// settingWhere writes the location of a definition as file:line, or its
// origin.
func settingWhere(nl *ir.Netlist, e ir.SettingEntry, cwd string) string {
	switch {
	case e.Origin == "define":
		return "-D"
	case e.Origin == "config":
		return "--set netlist." + strings.ToLower(e.Name)
	case !e.Loc.Valid():
		return "-"
	}
	return fmt.Sprintf("%s:%d", shortPath(nl.FilePath(e.Loc.File), cwd), e.Loc.Line)
}

func settingValue(e ir.SettingEntry) string {
	if e.Flag || e.Value == nil {
		return "flag"
	}
	return e.Value.Raw
}

// printSettings prints the settings document of nvn parse --settings.
func printSettings(t term, nl *ir.Netlist, doc *ir.SettingsDoc, kind, cwd string) {
	if cwd == "" {
		cwd, _ = filepath.Abs(".")
	}
	om := doc.Omitted
	if om == nil {
		om = &ir.SettingsOmitted{}
	}
	list := func(title string, es []ir.SettingEntry, more, lib int, kind string) {
		t.line(t.style("1", fmt.Sprintf("%s (%d)", title, len(es)+more)))
		nw, vw := 0, 0
		for _, e := range es {
			nw = max0(nw, len(e.Name))
			vw = max0(vw, len(settingValue(e)))
		}
		vw = min(vw, 40)
		for _, e := range es {
			extra := ""
			if e.Statement != "" {
				extra += " (" + e.Statement + ")"
			}
			if e.Subckt != "" {
				extra += " (in " + e.Subckt + ")"
			}
			if e.Library {
				extra += " (library"
				if e.Section != "" {
					extra += " section " + e.Section
				}
				extra += ")"
			}
			t.line(fmt.Sprintf("  %-*s  %-*s  %s%s", nw, e.Name, vw, settingValue(e), settingWhere(nl, e, cwd), extra))
			for _, o := range e.Overridden {
				t.line(fmt.Sprintf("  %-*s  overridden: %s at %s", nw, "", settingValue(o), settingWhere(nl, o, cwd)))
			}
		}
		if more > 0 {
			t.line(fmt.Sprintf("  … %d more (--max-settings 0 lists them all)", more))
		}
		if lib > 0 {
			t.line(fmt.Sprintf("  + %d library %s (--library lists them)", lib, kind))
		}
	}
	if kind != "params" {
		list("Options", doc.Options, om.Options, 0, "")
	}
	if kind != "options" {
		list("Parameters", doc.Params, om.Params, om.LibraryParams, "parameters")
	}
}

func max0(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// topCandidates returns the top level when it has elements, else the
// subcircuits that no element instantiates, by name.
func topCandidates(nl *ir.Netlist) []string {
	if nl.Top != nil && len(nl.Top.Elements) > 0 {
		return []string{"(top level)"}
	}
	used := map[string]bool{}
	var walk func(s *ir.Subckt)
	walk = func(s *ir.Subckt) {
		for _, e := range s.Elements {
			if e.Master != "" {
				used[strings.ToLower(e.Master)] = true
			}
		}
		for _, c := range s.Subckts {
			walk(c)
		}
	}
	for _, s := range nl.Subckts {
		walk(s)
	}
	var out []string
	for _, s := range nl.Subckts {
		if !used[strings.ToLower(s.Name)] {
			out = append(out, s.Name)
		}
	}
	sort.Strings(out)
	return out
}

// printBrief prints the short report of nvn parse --brief, whose size
// does not grow with the inputs: at most maxDiags entry files and
// diagnostics (0: all), at most 5 top cell candidates.
func printBrief(t term, nl *ir.Netlist, maxDiags int) {
	dialects := map[ir.Dialect]bool{}
	var entries []string
	omitted := 0
	for _, f := range nl.Files {
		dialects[f.Dialect] = true
		if f.IncludedAt != nil {
			continue
		}
		if maxDiags > 0 && len(entries) == maxDiags {
			omitted++
			continue
		}
		entries = append(entries, fmt.Sprintf("%s (%s)", f.Path, f.Dialect))
	}
	var ds []string
	for d := range dialects {
		ds = append(ds, string(d))
	}
	sort.Strings(ds)
	t.line("Entry files: " + strings.Join(entries, ", "))
	if omitted > 0 {
		t.line(fmt.Sprintf("  … %d more entry files", omitted))
	}
	unresolved := 0
	for _, inc := range nl.Includes {
		if inc.Status != ir.IncOK && inc.Status != ir.IncDuplicate && inc.Status != ir.IncSkipped {
			unresolved++
		}
	}
	t.line(fmt.Sprintf("Files read: %d (%s), unresolved includes: %d", len(nl.Files), strings.Join(ds, ", "), unresolved))
	tops := topCandidates(nl)
	more := ""
	if len(tops) > 5 {
		more = fmt.Sprintf(" … %d more", len(tops)-5)
		tops = tops[:5]
	}
	if len(tops) == 0 {
		tops = []string{"none"}
	}
	t.line("Top cell candidates: " + strings.Join(tops, ", ") + more)
	subs, kinds, nets := netlistCounts(nl)
	var ks []string
	for k := range kinds {
		ks = append(ks, string(k))
	}
	sort.Strings(ks)
	var kc []string
	for _, k := range ks {
		kc = append(kc, fmt.Sprintf("%s %d", k, kinds[ir.DeviceKind(k)]))
	}
	t.line(fmt.Sprintf("Subcircuits: %d, nets: %d, models: %d", len(subs), nets, len(nl.Models)))
	t.line("Elements: " + strings.Join(kc, ", "))
	sc := nl.CountSettings()
	t.line(fmt.Sprintf("Options: %d, global parameters: %d, library parameters: %d", sc.Options, sc.Params, sc.LibraryParams))
	c := nl.Counts()
	t.line(fmt.Sprintf("Diagnostics: %d errors, %d warnings, %d info", c[ir.SevError], c[ir.SevWarning], c[ir.SevInfo]))
	shown := 0
	for _, d := range nl.Diags {
		if maxDiags > 0 && shown == maxDiags {
			t.line(fmt.Sprintf("  … %d more (--max-diagnostics 0 lists them all)", len(nl.Diags)-shown))
			break
		}
		where := "-"
		if d.Loc != nil {
			where = fmt.Sprintf("%s:%d:%d", nl.FilePath(d.Loc.File), d.Loc.Line, d.Loc.Col)
		}
		msg := d.Message
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		t.line(fmt.Sprintf("  %s: %s: %s [%s]", where, d.Severity, msg, d.Code))
		shown++
	}
	t.line("Settings: nvn parse --settings")
}
