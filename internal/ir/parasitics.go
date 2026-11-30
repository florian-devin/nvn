package ir

import (
	"encoding/json"
	"math"
	"math/big"
	"math/bits"
)

// CapUnit is the resolution of capacitance sums: 10⁻²⁴ F (REQ-CMP-062).
const CapUnit = 1e-24

// CapSum is an exact sum of capacitances: a signed 128-bit integer number
// of CapUnit. Integer addition is associative, so a sum does not depend on
// chunking, merge order or the number of workers (REQ-CMP-062).
type CapSum struct {
	Hi int64
	Lo uint64
}

// capScale is 10²⁴, exact.
var capScale, _ = new(big.Float).SetPrec(128).SetString("1e24")

// CapUnits rounds a capacitance to an integer number of CapUnit, once.
func CapUnits(c float64) CapSum {
	x := math.Round(c / CapUnit)
	if math.Abs(x) < 1<<62 {
		v := int64(x)
		return CapSum{Hi: v >> 63, Lo: uint64(v)}
	}
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return CapSum{}
	}
	// Rare: |c| ≥ about 4.6 µF. x is an integer; convert exactly.
	bi, _ := new(big.Float).SetFloat64(x).Int(nil)
	return fromBig(bi)
}

// Add adds c, rounded to CapUnit.
func (s *CapSum) Add(c float64) { s.AddSum(CapUnits(c)) }

// AddSum adds another sum.
func (s *CapSum) AddSum(o CapSum) {
	lo, carry := bits.Add64(s.Lo, o.Lo, 0)
	s.Lo = lo
	s.Hi = s.Hi + o.Hi + int64(carry)
}

// Less orders sums by value.
func (s CapSum) Less(o CapSum) bool {
	if s.Hi != o.Hi {
		return s.Hi < o.Hi
	}
	return s.Lo < o.Lo
}

// IsZero reports whether the sum is zero.
func (s CapSum) IsZero() bool { return s.Hi == 0 && s.Lo == 0 }

func (s CapSum) big() *big.Int {
	hi := big.NewInt(s.Hi)
	hi.Lsh(hi, 64)
	return hi.Add(hi, new(big.Int).SetUint64(s.Lo))
}

func fromBig(b *big.Int) CapSum {
	lo := new(big.Int).And(b, new(big.Int).SetUint64(math.MaxUint64)).Uint64()
	hi := new(big.Int).Rsh(b, 64).Int64()
	return CapSum{Hi: hi, Lo: lo}
}

// Units returns the exact sum in CapUnit as a decimal string.
func (s CapSum) Units() string { return s.big().String() }

// Float64 converts the sum to farads, for comparison and display only.
func (s CapSum) Float64() float64 {
	f := new(big.Float).SetPrec(128).SetInt(s.big())
	v, _ := f.Quo(f, capScale).Float64()
	return v
}

// MarshalJSON writes the sum in farads and the exact integer number of
// 10⁻²⁴ F.
func (s CapSum) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		F     float64 `json:"f"`
		Units string  `json:"units_1e-24"`
	}{s.Float64(), s.Units()})
}

// Contributor is one of the largest capacitors of a net pair: its name,
// value (c × m) and location. The full list is never kept (REQ-CMP-061).
type Contributor struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Loc   Loc     `json:"loc"`
}

// CapPair is the aggregate of the capacitors between an unordered pair of
// nets (REQ-CMP-060). Nets are ordered by key.
type CapPair struct {
	Nets  [2]string     `json:"nets"`
	Sum   CapSum        `json:"sum"`
	Count int64         `json:"count"`
	Top   []Contributor `json:"top"`
}

// FoldCounts counts how parasitic element endpoints were resolved to their
// nets (REQ-CMP-030).
type FoldCounts struct {
	Section int64 `json:"section"`
	Naming  int64 `json:"naming"`
	Network int64 `json:"network"`
}

// Parasitics are the aggregates of the parasitic elements of one
// subcircuit body: they replace the elements, which are never stored
// (REQ-CMP-033, ADR-0007).
type Parasitics struct {
	// Resistors and Inductors count the parasitic R and L read; with
	// parasitic_resistors = fold they are removed, except Unfolded.
	Resistors int64 `json:"resistors"`
	Inductors int64 `json:"inductors,omitempty"`
	// SameNet counts the resistors and inductors whose two ends had the
	// same candidate name in their chunk (BL:1–BL:2): folded there,
	// without being recorded.
	SameNet int64 `json:"same_net"`
	// Capacitors counts the parasitic C read; Aggregated of them are in
	// CapPairs, IntraNet joined a net to itself, BelowMinCap were dropped by
	// min_cap.
	Capacitors  int64 `json:"capacitors"`
	Aggregated  int64 `json:"aggregated"`
	IntraNet    int64 `json:"intra_net"`
	BelowMinCap int64 `json:"below_min_cap,omitempty"`
	// Unfolded counts the parasitic resistors kept as devices because they
	// join two distinct named nets (REQ-CMP-031).
	Unfolded int `json:"unfolded,omitempty"`
	// Endpoints counts element ends resolved by each strategy; ends that
	// are a named net themselves are not counted.
	Endpoints FoldCounts `json:"endpoints"`
	// NetworkNodes is the number of distinct nodes resolved by network
	// folding (CMP-I-FOLD-NETWORK).
	NetworkNodes int64     `json:"network_nodes,omitempty"`
	CapPairs     []CapPair `json:"cap_pairs"`
	// Members and Collected are the results of the two passes of a
	// capacitance re-scan (para.Rules.Probe and Collect): candidate keys
	// of the probed nets, and every kept capacitor per net pair.
	Members   []string  `json:"-"`
	Collected []CapPair `json:"-"`
}

// DSPFNode is a port (*|P) or instance pin (*|I) of a DSPF net.
type DSPFNode struct {
	Node string `json:"node"`
	Kind string `json:"kind"` // "P" or "I"
	Inst string `json:"inst,omitempty"`
	Pin  string `json:"pin,omitempty"`
	Loc  Loc    `json:"loc"`
}

// DSPFNet is a *|NET section. Sub-nodes (*|S) are counted, not listed:
// their number grows with the parasitic density.
type DSPFNet struct {
	Name     string     `json:"name"`
	TotalCap Value      `json:"total_cap"`
	Nodes    []DSPFNode `json:"nodes"`
	SubNodes int        `json:"sub_nodes"`
	Loc      Loc        `json:"loc"`
}

// DSPFInfo is what the DSPF files of a side declare
// (specs/parsing/dialects/dspf.md#ir-extension).
type DSPFInfo struct {
	Header    map[string]string `json:"header"`
	Divider   string            `json:"divider"`
	Delimiter string            `json:"delimiter"`
	BusBit    string            `json:"busbit,omitempty"`
	GroundNet string            `json:"ground_net,omitempty"`
	Nets      []DSPFNet         `json:"nets"`
}

// FolderFile is a file found in a folder entry path, with its role.
type FolderFile struct {
	Path   string `json:"path"`
	Role   string `json:"role"`             // entry, included, ignored
	Reason string `json:"reason,omitempty"` // why a file was ignored
}

// Folder is the discovery result of a folder entry path (REQ-IN-004).
type Folder struct {
	Path  string       `json:"path"`
	Files []FolderFile `json:"files"`
}
