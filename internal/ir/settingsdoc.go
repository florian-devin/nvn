package ir

import "encoding/json"

// ParseSettingsSchema names the document of nvn parse --settings --json
// (REQ-CLI-031, specs/comparison/options-and-parameters.md).
const ParseSettingsSchema = "nvn.parse-settings/1"

// SettingEntry is one setting of a side in the settings document: its
// effective definition and, under Overridden, the earlier ones.
type SettingEntry struct {
	Name      string  `json:"name"`
	Value     *Value  `json:"value,omitempty"`
	Flag      bool    `json:"flag,omitempty"`
	Dialect   Dialect `json:"dialect,omitempty"`
	Statement string  `json:"statement,omitempty"`
	Subckt    string  `json:"subckt,omitempty"`
	Library   bool    `json:"library,omitempty"`
	Section   string  `json:"section,omitempty"`
	Loc       Loc     `json:"loc"`
	Origin    string  `json:"origin,omitempty"`
	// Cumulative marks one definition of an option whose definitions are
	// all in effect (REQ-PAR-063): each has its own entry, in reading
	// order.
	Cumulative bool           `json:"cumulative,omitempty"`
	Overridden []SettingEntry `json:"overridden,omitempty"`
	// OverriddenMore counts the earlier definitions left out of
	// Overridden by SettingsQuery.Max (the most recent ones are kept).
	OverriddenMore int `json:"overridden_more,omitempty"`
}

// SettingsOmitted counts what a settings document leaves out.
type SettingsOmitted struct {
	Options       int `json:"options,omitempty"`
	Params        int `json:"params,omitempty"`
	LibraryParams int `json:"library_params,omitempty"`
}

// SettingsDoc is the nvn.parse-settings/1 document.
type SettingsDoc struct {
	Schema  string           `json:"schema"`
	Side    Side             `json:"side"`
	Files   []string         `json:"files"`
	Options []SettingEntry   `json:"options"`
	Params  []SettingEntry   `json:"params"`
	Omitted *SettingsOmitted `json:"omitted,omitempty"`
}

// SettingsQuery says which settings a document lists.
type SettingsQuery struct {
	// Kind is "options", "params" or "all" ("" is all).
	Kind string
	// Max bounds each list (0: no limit); it also bounds the overridden
	// definitions of each setting to MaxOverridden.
	Max int
	// Library adds the parameters whose effective definition is in a
	// model library file.
	Library bool
}

// SettingsCounts counts the settings of a side.
type SettingsCounts struct {
	Options       int `json:"options"`
	Params        int `json:"params"`
	LibraryParams int `json:"library_params"`
}

// CountSettings counts options, global parameters and library parameters
// (parameters whose effective definition is in a model library file).
func (nl *Netlist) CountSettings() SettingsCounts {
	c := SettingsCounts{Options: len(nl.OptionSettings())}
	for _, s := range nl.ParamSettings() {
		if s.Def.Library {
			c.LibraryParams++
		} else {
			c.Params++
		}
	}
	return c
}

func optionEntry(d OptionDef) SettingEntry {
	e := SettingEntry{Name: d.Name, Flag: d.Flag, Dialect: d.Dialect, Statement: d.Statement, Subckt: d.Subckt, Loc: d.Loc, Origin: d.Origin,
		Cumulative: CumulativeOption(SettingKey(d.Name))}
	if !d.Flag {
		v := d.Value
		e.Value = &v
	}
	return e
}

func paramEntry(d ParamDef) SettingEntry {
	v := d.Default
	return SettingEntry{Name: d.Name, Value: &v, Library: d.Library, Section: d.Section, Loc: d.Loc, Origin: d.Origin}
}

// MaxOverridden is the number of overridden definitions listed per
// setting by a bounded settings document: the last ones before the
// effective definition.
const MaxOverridden = 3

// bound keeps the last MaxOverridden overridden definitions of e when
// the document is bounded.
func (q SettingsQuery) bound(e *SettingEntry) {
	if q.Max > 0 && len(e.Overridden) > MaxOverridden {
		e.OverriddenMore = len(e.Overridden) - MaxOverridden
		e.Overridden = e.Overridden[e.OverriddenMore:]
	}
}

// Settings builds the settings document of a side. Files holds the path
// of each file that a listed location cites, "" for the others, so that
// locations keep their file indexes.
func (nl *Netlist) Settings(q SettingsQuery) *SettingsDoc {
	doc := &SettingsDoc{Schema: ParseSettingsSchema, Side: nl.Side, Files: make([]string, len(nl.Files)),
		Options: []SettingEntry{}, Params: []SettingEntry{}}
	defer func() {
		cite := func(l Loc) {
			if l.Valid() && int(l.File) < len(nl.Files) {
				doc.Files[l.File] = nl.Files[l.File].Path
			}
		}
		for _, list := range [][]SettingEntry{doc.Options, doc.Params} {
			for _, e := range list {
				cite(e.Loc)
				for _, o := range e.Overridden {
					cite(o.Loc)
				}
			}
		}
	}()
	var om SettingsOmitted
	full := func(n int) bool { return q.Max > 0 && n >= q.Max }
	if q.Kind != "params" {
		for _, s := range nl.OptionSettings() {
			if full(len(doc.Options)) {
				om.Options++
				continue
			}
			e := optionEntry(s.Def)
			for _, o := range s.Overridden {
				e.Overridden = append(e.Overridden, optionEntry(o))
			}
			q.bound(&e)
			doc.Options = append(doc.Options, e)
		}
	}
	if q.Kind != "options" {
		for _, s := range nl.ParamSettings() {
			if s.Def.Library && !q.Library {
				om.LibraryParams++
				continue
			}
			if full(len(doc.Params)) {
				om.Params++
				continue
			}
			e := paramEntry(s.Def)
			for _, o := range s.Overridden {
				e.Overridden = append(e.Overridden, paramEntry(o))
			}
			q.bound(&e)
			doc.Params = append(doc.Params, e)
		}
	}
	if om != (SettingsOmitted{}) {
		doc.Omitted = &om
	}
	return doc
}

// optionDefJSON omits the value of a flag.
type optionDefJSON struct {
	Name      string  `json:"name"`
	Value     *Value  `json:"value,omitempty"`
	Flag      bool    `json:"flag,omitempty"`
	Dialect   Dialect `json:"dialect,omitempty"`
	Statement string  `json:"statement,omitempty"`
	Subckt    string  `json:"subckt,omitempty"`
	Origin    string  `json:"origin,omitempty"`
	Loc       Loc     `json:"loc"`
}

// MarshalJSON writes an option definition, without a value for a flag.
func (d OptionDef) MarshalJSON() ([]byte, error) {
	j := optionDefJSON{Name: d.Name, Flag: d.Flag, Dialect: d.Dialect, Statement: d.Statement, Subckt: d.Subckt, Origin: d.Origin, Loc: d.Loc}
	if !d.Flag {
		v := d.Value
		j.Value = &v
	}
	return json.Marshal(j)
}
