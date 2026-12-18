package ir

import (
	"fmt"
	"strings"
)

// Severity of a diagnostic.
type Severity string

// Severities.
const (
	SevError   Severity = "error"
	SevWarning Severity = "warning"
	SevInfo    Severity = "info"
)

// MaxDiagsPerCode is the number of diagnostics stored per code and side
// (REQ-PAR-040); the others are counted.
const MaxDiagsPerCode = 1000

// Diagnostic is a message about the input (specs/parsing/diagnostics.md).
type Diagnostic struct {
	Code     string            `json:"code"`
	Severity Severity          `json:"severity"`
	Side     Side              `json:"side"`
	Message  string            `json:"message"`
	Loc      *Loc              `json:"loc,omitempty"`
	Related  []Loc             `json:"related,omitempty"`
	Data     map[string]string `json:"data,omitempty"`
}

// SeverityOf returns the severity encoded in a code (<AREA>-<E|W|I>-<NAME>).
func SeverityOf(code string) Severity {
	switch {
	case strings.Contains(code, "-E-"):
		return SevError
	case strings.Contains(code, "-W-"):
		return SevWarning
	}
	return SevInfo
}

// NewDiag builds a diagnostic; loc may be nil.
// The location is copied.
func NewDiag(code string, loc *Loc, format string, a ...any) Diagnostic {
	d := Diagnostic{Code: code, Severity: SeverityOf(code), Message: fmt.Sprintf(format, a...)}
	if loc != nil {
		l := *loc
		d.Loc = &l
	}
	return d
}

// Diags is an ordered, bounded list of diagnostics: at most
// MaxDiagsPerCode are stored per code, the rest are counted. Appending
// bounded lists in order keeps exactly the first MaxDiagsPerCode of each
// code, so lists built per chunk merge to the same result as one list.
type Diags struct {
	List     []Diagnostic
	perCode  map[string]int
	Overflow map[string]int
}

// Add appends d unless its code is full, and reports whether it was stored.
func (ds *Diags) Add(d Diagnostic) bool {
	if ds.perCode == nil {
		ds.perCode = map[string]int{}
	}
	if ds.perCode[d.Code] >= MaxDiagsPerCode {
		if ds.Overflow == nil {
			ds.Overflow = map[string]int{}
		}
		ds.Overflow[d.Code]++
		return false
	}
	ds.perCode[d.Code]++
	ds.List = append(ds.List, d)
	return true
}

// Addf builds and adds a diagnostic. It returns the stored diagnostic, so
// that the caller can add data, or nil when the code is full.
func (ds *Diags) Addf(code string, loc *Loc, format string, a ...any) *Diagnostic {
	if ds.perCode[code] >= MaxDiagsPerCode {
		ds.Add(Diagnostic{Code: code}) // counted, not formatted
		return nil
	}
	if ds.Add(NewDiag(code, loc, format, a...)) {
		return &ds.List[len(ds.List)-1]
	}
	return nil
}

// Append adds every diagnostic of o, in order, and its overflow counts.
func (ds *Diags) Append(o *Diags) {
	if o == nil {
		return
	}
	for _, d := range o.List {
		ds.Add(d)
	}
	for c, n := range o.Overflow {
		if ds.Overflow == nil {
			ds.Overflow = map[string]int{}
		}
		ds.Overflow[c] += n
	}
}

// Len is the number of stored diagnostics.
func (ds *Diags) Len() int { return len(ds.List) }

// Counts returns the number of diagnostics per severity, overflow included.
func (n *Netlist) Counts() map[Severity]int {
	c := map[Severity]int{}
	for _, d := range n.Diags {
		c[d.Severity]++
	}
	for code, k := range n.DiagOverflow {
		c[SeverityOf(code)] += k
	}
	return c
}

// CodeDoc is a code of the catalogue with its meaning.
type CodeDoc struct {
	Code    string
	Meaning string
}
