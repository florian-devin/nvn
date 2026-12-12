package library

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
)

// Row kinds of macro-model subcircuits, encrypted blocks and Verilog-A
// includes (REQ-CMP-087, REQ-CMP-088), after the families in row order.
const (
	KindSubckt    = "subckt"
	KindEncrypted = "encrypted"
	KindAHDL      = "ahdl"
)

// Cell is a pair of subcircuit definitions of a section pair, or a
// definition of one side, compared as the cell pairs of all-cells mode
// (REQ-CMP-087). Package compare compares them and hands them to
// Classify.
type Cell struct {
	// A and B are the cell names; "" on the side without the cell.
	A, B           string
	PortsA, PortsB []string
	// Differences counts the device rows of the pair that are not
	// identical; Topology is set when the topology inside the cell
	// differs (a one-sided or conn device, an unpaired net).
	Differences        int
	Topology           bool
	DevicesA, DevicesB int
	// SourceA and SourceB are path:line of each definition.
	SourceA, SourceB string
}

// CellCounts are the details of a subckt row.
type CellCounts struct {
	DevicesA    int `json:"devices_a"`
	DevicesB    int `json:"devices_b"`
	Differences int `json:"differences"`
	// PortsA and PortsB are the ports of each definition.
	PortsA []string `json:"ports_a"`
	PortsB []string `json:"ports_b"`
	// Topology is set when the topology of the pair differs: its ports,
	// or one-sided or conn devices or unpaired nets inside the cell.
	Topology bool `json:"topology,omitempty"`
}

// encBlock is an encrypted block reached by a section.
type encBlock struct {
	libPath string
	ordinal int
	sum     string
	src     string
}

func (e *encBlock) key() string { return e.libPath + "#" + strconv.Itoa(e.ordinal) }

// ahdlFile is a Verilog-A include reached by a section.
type ahdlFile struct {
	libPath string
	found   bool
	sum     string
	src     string
}

type encPair struct{ a, b *encBlock }

type ahdlPair struct{ a, b *ahdlFile }

// encrypted lists the encrypted blocks a section reaches, once each, by
// library path and ordinal.
func (s *section) encrypted() []*encBlock {
	nl := s.s.Netlist
	seen := map[string]bool{}
	var out []*encBlock
	for _, e := range nl.Encrypted {
		b := &encBlock{libPath: libPath(nl, e.Loc.File), ordinal: e.Ordinal, sum: e.SHA256, src: srcText(nl, e.Loc)}
		if seen[b.key()] {
			continue
		}
		seen[b.key()] = true
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].libPath != out[j].libPath {
			return out[i].libPath < out[j].libPath
		}
		return out[i].ordinal < out[j].ordinal
	})
	return out
}

// ahdl lists the Verilog-A includes a section reaches, once each, by
// library path.
func (s *section) ahdl() []*ahdlFile {
	nl := s.s.Netlist
	by := map[string]*ahdlFile{}
	var out []*ahdlFile
	for _, inc := range nl.Includes {
		if inc.Status != ir.IncAHDL {
			continue
		}
		p := inc.LibPath
		if p == "" {
			p = filepath.ToSlash(inc.Path)
		}
		if f := by[p]; f != nil {
			if !f.found && inc.Target != "" {
				f.found, f.sum = true, inc.SHA256
			}
			continue
		}
		f := &ahdlFile{libPath: p, found: inc.Target != "", sum: inc.SHA256, src: srcText(nl, inc.At)}
		by[p] = f
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].libPath < out[j].libPath })
	return out
}

// libPath is the library path of a file of a section's netlist.
func libPath(nl *ir.Netlist, id ir.FileID) string {
	if id < 0 || int(id) >= len(nl.Files) {
		return ""
	}
	if p := nl.Files[id].LibPath; p != "" {
		return p
	}
	return filepath.Base(nl.Files[id].Path)
}

// pairDigests pairs the encrypted blocks and Verilog-A includes of a
// section pair by key.
func (p *pair) pairDigests() {
	ea, eb := p.a.encrypted(), p.b.encrypted()
	byB := map[string]*encBlock{}
	for _, e := range eb {
		byB[e.key()] = e
	}
	taken := map[string]bool{}
	for _, e := range ea {
		x := encPair{a: e}
		if b := byB[e.key()]; b != nil {
			x.b = b
			taken[e.key()] = true
		}
		p.enc = append(p.enc, x)
	}
	for _, e := range eb {
		if !taken[e.key()] {
			p.enc = append(p.enc, encPair{b: e})
		}
	}
	sort.SliceStable(p.enc, func(i, j int) bool { return p.enc[i].less(p.enc[j]) })
	ha, hb := p.a.ahdl(), p.b.ahdl()
	byH := map[string]*ahdlFile{}
	for _, h := range hb {
		byH[h.libPath] = h
	}
	takenH := map[string]bool{}
	for _, h := range ha {
		x := ahdlPair{a: h}
		if b := byH[h.libPath]; b != nil {
			x.b = b
			takenH[h.libPath] = true
		}
		p.ahdl = append(p.ahdl, x)
	}
	for _, h := range hb {
		if !takenH[h.libPath] {
			p.ahdl = append(p.ahdl, ahdlPair{b: h})
		}
	}
	sort.SliceStable(p.ahdl, func(i, j int) bool { return p.ahdl[i].name() < p.ahdl[j].name() })
}

func (x encPair) block() *encBlock {
	if x.a != nil {
		return x.a
	}
	return x.b
}

func (x encPair) less(y encPair) bool {
	a, b := x.block(), y.block()
	if a.libPath != b.libPath {
		return a.libPath < b.libPath
	}
	return a.ordinal < b.ordinal
}

func (x ahdlPair) name() string {
	if x.a != nil {
		return x.a.libPath
	}
	return x.b.libPath
}

// encryptedNote says what nvn knows of an encrypted block.
const encryptedNote = "models defined inside are unknown to nvn"

func (c *Compare) encryptedRow(p *pair, x encPair) Row {
	e := x.block()
	row := Row{Kind: KindEncrypted, Name: e.libPath, Ordinal: e.ordinal, ID: c.id(p, KindEncrypted, e.key())}
	if x.a != nil {
		row.NameA, row.SHA256A, row.SourceA = x.a.libPath, x.a.sum, x.a.src
	}
	if x.b != nil {
		row.NameB, row.SHA256B, row.SourceB = x.b.libPath, x.b.sum, x.b.src
	}
	switch {
	case x.b == nil:
		row.Status, row.Summary = diff.AOnly, "Not found in B; "+encryptedNote
	case x.a == nil:
		row.Status, row.Summary = diff.BOnly, "Not found in A; "+encryptedNote
	case x.a.sum == "" || x.b.sum == "":
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "digest not computed (file not readable); "+encryptedNote
	case x.a.sum != x.b.sum:
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "content differs; "+encryptedNote
	default:
		row.Status, row.Summary = diff.Identical, "same content; "+encryptedNote
	}
	return row
}

func (c *Compare) ahdlRow(p *pair, x ahdlPair) Row {
	row := Row{Kind: KindAHDL, Name: x.name(), ID: c.id(p, KindAHDL, x.name())}
	if x.a != nil {
		row.NameA, row.SHA256A, row.SourceA = x.a.libPath, x.a.sum, x.a.src
	}
	if x.b != nil {
		row.NameB, row.SHA256B, row.SourceB = x.b.libPath, x.b.sum, x.b.src
	}
	switch {
	case x.b == nil:
		row.Status, row.Summary = diff.AOnly, "Not found in B"
	case x.a == nil:
		row.Status, row.Summary = diff.BOnly, "Not found in A"
	case !x.a.found && !x.b.found:
		row.Status, row.Summary = diff.Identical, "file not found on either side"
	case !x.b.found:
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "file found in A only"
	case !x.a.found:
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "file found in B only"
	case x.a.sum == "" || x.b.sum == "":
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "digest not computed (file not readable)"
	case x.a.sum != x.b.sum:
		row.Status, row.Changed, row.Summary = diff.Mismatch, []string{"sha256"}, "content differs"
	default:
		row.Status = diff.Identical
	}
	return row
}

// samePorts compares the ports of a cell pair by order and name.
func samePorts(a, b []string, fold bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if nameKey(a[i], fold) != nameKey(b[i], fold) {
			return false
		}
	}
	return true
}

func (c *Compare) subcktRow(p *pair, x *Cell) Row {
	name := x.A
	if name == "" {
		name = x.B
	}
	row := Row{Kind: KindSubckt, Name: name, NameA: x.A, NameB: x.B, ID: c.id(p, KindSubckt, nameKey(name, c.fold)),
		SourceA: x.SourceA, SourceB: x.SourceB,
		Cell: &CellCounts{DevicesA: x.DevicesA, DevicesB: x.DevicesB, Differences: x.Differences,
			PortsA: orEmpty(x.PortsA), PortsB: orEmpty(x.PortsB), Topology: x.Topology}}
	switch {
	case x.B == "":
		row.Status, row.Summary = diff.AOnly, fmt.Sprintf("Not found in B (%s)", plural(x.DevicesA, "device"))
		return row
	case x.A == "":
		row.Status, row.Summary = diff.BOnly, fmt.Sprintf("Not found in A (%s)", plural(x.DevicesB, "device"))
		return row
	}
	var parts []string
	if !samePorts(x.PortsA, x.PortsB, c.fold) {
		row.Changed = append(row.Changed, "ports")
		row.Cell.Topology = true
		parts = append(parts, fmt.Sprintf("ports (%s) → (%s)", strings.Join(x.PortsA, " "), strings.Join(x.PortsB, " ")))
	}
	if x.Differences > 0 {
		row.Changed = append(row.Changed, "devices")
		parts = append(parts, plural(x.Differences, "device difference"))
	}
	row.Status = diff.Identical
	if len(row.Changed) > 0 {
		row.Status = diff.Mismatch
		row.Summary = strings.Join(parts, ", ")
	}
	return row
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// SectionPair is a section pair as package compare sees it, to compare
// its subcircuit definitions: the netlist each side's section defines
// (nil on a side without the section).
type SectionPair struct {
	A, B *ir.Netlist
	// Name is the section name: A's, else B's.
	Name string
}

// SectionPairs lists the section pairs in row order.
func (c *Compare) SectionPairs() []SectionPair {
	out := make([]SectionPair, len(c.pairs))
	for i, p := range c.pairs {
		if p.a != nil {
			out[i].A, out[i].Name = p.a.s.Netlist, p.a.name
		}
		if p.b != nil {
			out[i].B = p.b.s.Netlist
			if out[i].Name == "" {
				out[i].Name = p.b.name
			}
		}
	}
	return out
}
