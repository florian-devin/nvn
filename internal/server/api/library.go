package api

// Library comparison (specs/comparison/model-libraries.md,
// specs/ui/screens/models.md).

// SideSections answers GET /sides/{a|b}/sections: the library sections
// of the side's entry files and whether the side is a library
// (REQ-CMP-080).
type SideSections struct {
	Library bool `json:"library"`
	// Reason says why the side is, or is not, a library.
	Reason   string        `json:"reason"`
	Sections []SideSection `json:"sections"`
	// Models, Params and Subckts are the largest counts of one section.
	Models  int `json:"models"`
	Params  int `json:"params"`
	Subckts int `json:"subckts"`
	// Files counts the files read in library mode.
	Files int `json:"files"`
}

// SideSection is one section of a side read in library mode.
type SideSection struct {
	Name string `json:"name"`
	// Implicit is set for "(file)", the entry files without sections.
	Implicit bool `json:"implicit"`
	// Defined is path:line of the section statement.
	Defined   string `json:"defined"`
	Params    int    `json:"params"`
	Models    int    `json:"models"`
	Bins      int    `json:"bins"`
	Families  int    `json:"families"`
	Subckts   int    `json:"subckts"`
	Encrypted int    `json:"encrypted"`
	AHDL      int    `json:"ahdl"`
}

// LibraryCounts counts library rows by status.
type LibraryCounts struct {
	Identical int `json:"identical"`
	Mismatch  int `json:"mismatch"`
	AOnly     int `json:"a_only"`
	BOnly     int `json:"b_only"`
	Waived    int `json:"waived"`
}

// LibraryColumn is a section pair: a column of the Sections matrix.
type LibraryColumn struct {
	// Row is the index of the pair's section row.
	Row      int    `json:"row"`
	SectionA string `json:"section_a"`
	SectionB string `json:"section_b"`
	// Label is "tt", "tt ↔ typical" or "ss (A)".
	Label  string `json:"label"`
	Status string `json:"status"`
	// Differences counts the items of the pair that differ (waived ones
	// aside); ParamsChanged the section parameters among them.
	Differences   int `json:"differences"`
	ParamsChanged int `json:"params_changed"`
}

// LibrarySummary is the library part of a run summary.
type LibrarySummary struct {
	SectionsA []string        `json:"sections_a"`
	SectionsB []string        `json:"sections_b"`
	Columns   []LibraryColumn `json:"columns"`
	Sections  LibraryCounts   `json:"sections"`
	Params    LibraryCounts   `json:"params"`
	Models    LibraryCounts   `json:"models"`
	Families  LibraryCounts   `json:"families"`
	Subckts   LibraryCounts   `json:"subckts"`
	Encrypted LibraryCounts   `json:"encrypted"`
	AHDL      LibraryCounts   `json:"ahdl"`
	// Structural counts the model pairs whose type, level or version
	// differs; ReBinned and Coverage the families re-binned and with a
	// coverage change.
	Structural int `json:"structural"`
	ReBinned   int `json:"rebinned"`
	Coverage   int `json:"coverage"`
	// Differences counts the per-section item rows that differ, waived
	// ones aside; Items the grouped items that do.
	Differences int `json:"differences"`
	Items       int `json:"items"`
	// SectionsDiffering counts the section pairs with differences.
	SectionsDiffering int `json:"sections_differing"`
	// Params are the card and section parameter names of the rows.
	ParamNames []string `json:"param_names"`
	// Kinds counts the per-section rows by kind.
	Kinds map[string]int `json:"kinds"`
}

// LibraryRow is a row of the Models tab: a per-section library row, or
// an item grouped across sections (Group >= 0).
type LibraryRow struct {
	// Index is the per-section row (-1 for a grouped row); Group the
	// grouped item (-1 for a per-section row).
	Index int    `json:"index"`
	Group int    `json:"group"`
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	// Name is the model, parameter, family, cell or file name; Label
	// the name as shown (a bin with its family and range).
	Name     string `json:"name"`
	Label    string `json:"label"`
	Family   string `json:"family"`
	Range    string `json:"range"`
	SectionA string `json:"section_a"`
	SectionB string `json:"section_b"`
	// Sections are the sections where a grouped item differs, Rows the
	// number of its per-section rows.
	Sections         []string `json:"sections"`
	Rows             int      `json:"rows"`
	Status           string   `json:"status"`
	UnderlyingStatus string   `json:"underlying_status"`
	// Type is the device kind, MType the raw model types ("nmos",
	// "bsim4 → psp103").
	Type        string   `json:"type"`
	MType       string   `json:"mtype"`
	Summary     string   `json:"summary"`
	Changed     []string `json:"changed"`
	DeltaMax    float64  `json:"delta_max"`
	Structural  bool     `json:"structural"`
	ExprChanged bool     `json:"expr_changed"`
	Waived      bool     `json:"waived"`
	// Detail is the per-section row the detail panel opens: the row
	// itself, or the worst row of a grouped item.
	Detail int `json:"detail"`
}

// LibraryPage answers GET /runs/{run}/library/rows.
type LibraryPage struct {
	Version int                     `json:"version"`
	Total   int                     `json:"total"`
	Offset  int                     `json:"offset"`
	Rows    []LibraryRow            `json:"rows"`
	Facets  map[string][]FacetValue `json:"facets"`
	// DefaultStatus is set when the query has no status clause and only
	// unwaived differences are shown.
	DefaultStatus bool        `json:"default_status"`
	Error         *QueryError `json:"error"`
	// Sections counts the sections of the listed rows.
	Sections      int   `json:"sections"`
	ElapsedMicros int64 `json:"elapsed_us"`
}

// LibraryParam is one parameter of a library row; values are display
// strings, numbers also in SI units.
type LibraryParam struct {
	Name        string   `json:"name"`
	A           string   `json:"a"`
	B           string   `json:"b"`
	ANum        *float64 `json:"a_num"`
	BNum        *float64 `json:"b_num"`
	ExprA       string   `json:"expr_a"`
	ExprB       string   `json:"expr_b"`
	Equal       bool     `json:"equal"`
	Ignored     bool     `json:"ignored"`
	Default     bool     `json:"default"`
	ExprChanged bool     `json:"expr_changed"`
	// Structural marks type, level and version.
	Structural bool     `json:"structural"`
	Delta      *float64 `json:"delta"`
	New        bool     `json:"new"`
}

// LibraryBox is a box of a family's first two dimensions; an unbounded
// upper bound is HiOpen.
type LibraryBox struct {
	Lo     []float64 `json:"lo"`
	Hi     []float64 `json:"hi"`
	HiOpen []bool    `json:"hi_open"`
}

// LibraryBin is a bin of a family pair: its box and the row of the bin.
type LibraryBin struct {
	Box    LibraryBox `json:"box"`
	NameA  string     `json:"name_a"`
	NameB  string     `json:"name_b"`
	Status string     `json:"status"`
	Row    int        `json:"row"`
}

// LibraryCoverage is the coverage of a family pair.
type LibraryCoverage struct {
	Dims        []string `json:"dims"`
	BinsA       int      `json:"bins_a"`
	BinsB       int      `json:"bins_b"`
	OnlyA       []string `json:"only_a"`
	OnlyB       []string `json:"only_b"`
	ReBinned    bool     `json:"rebinned"`
	NotComputed bool     `json:"not_computed"`
	// Bins are the bins of both sides; OnlyABoxes and OnlyBBoxes the
	// areas covered by one side only, in the plane of the first two
	// dimensions (CoverageSketch).
	Bins       []LibraryBin `json:"bins"`
	OnlyABoxes []LibraryBox `json:"only_a_boxes"`
	OnlyBBoxes []LibraryBox `json:"only_b_boxes"`
}

// LibraryMove is a model parameter that a section parameter moves.
type LibraryMove struct {
	Row int `json:"row"`
	// Model is the model as shown (a bin with its range); Name its own
	// name, as the name field of the Models view matches it.
	Model string `json:"model"`
	Name  string `json:"name"`
	Param string `json:"param"`
	A     string `json:"a"`
	B     string `json:"b"`
}

// LibraryRowRef is a per-section row of an item.
type LibraryRowRef struct {
	Row      int     `json:"row"`
	Section  string  `json:"section"`
	Status   string  `json:"status"`
	DeltaMax float64 `json:"delta_max"`
}

// LibraryCell describes a macro-model subcircuit pair.
type LibraryCell struct {
	PortsA      []string `json:"ports_a"`
	PortsB      []string `json:"ports_b"`
	DevicesA    int      `json:"devices_a"`
	DevicesB    int      `json:"devices_b"`
	Differences int      `json:"differences"`
	Topology    bool     `json:"topology"`
}

// LibraryDetail answers GET /runs/{run}/library/rows/{row}.
type LibraryDetail struct {
	Row LibraryRow `json:"row"`
	// NameA and NameB are the names on each side (the paired bins);
	// RangeA and RangeB the ranges each side writes.
	NameA  string         `json:"name_a"`
	NameB  string         `json:"name_b"`
	RangeA string         `json:"range_a"`
	RangeB string         `json:"range_b"`
	Params []LibraryParam `json:"params"`
	// Items are the per-section rows of the same item.
	Items    []LibraryRowRef  `json:"items"`
	Coverage *LibraryCoverage `json:"coverage"`
	Moves    []LibraryMove    `json:"moves"`
	Cell     *LibraryCell     `json:"cell"`
	SHA256A  string           `json:"sha256_a"`
	SHA256B  string           `json:"sha256_b"`
	// SourceA and SourceB are path:line.
	SourceA  string   `json:"source_a"`
	SourceB  string   `json:"source_b"`
	WaivedBy []string `json:"waived_by"`
}

// LibraryMatrixCell is one item in one section pair; Row is -1 when the
// item is not in that pair.
type LibraryMatrixCell struct {
	Row      int     `json:"row"`
	Status   string  `json:"status"`
	DeltaMax float64 `json:"delta_max"`
}

// LibraryMatrixRow is an item that differs in at least one section.
type LibraryMatrixRow struct {
	Group  int                 `json:"group"`
	Kind   string              `json:"kind"`
	Label  string              `json:"label"`
	Status string              `json:"status"`
	Cells  []LibraryMatrixCell `json:"cells"`
}

// LibraryParamChange is a section parameter that changed.
type LibraryParamChange struct {
	Row     int    `json:"row"`
	Section string `json:"section"`
	Name    string `json:"name"`
	A       string `json:"a"`
	B       string `json:"b"`
	Status  string `json:"status"`
}

// LibraryMatrix answers GET /runs/{run}/library/matrix.
type LibraryMatrix struct {
	Version int                  `json:"version"`
	Columns []LibraryColumn      `json:"columns"`
	Total   int                  `json:"total"`
	Offset  int                  `json:"offset"`
	Rows    []LibraryMatrixRow   `json:"rows"`
	Params  []LibraryParamChange `json:"params"`
	Error   *QueryError          `json:"error"`
}
