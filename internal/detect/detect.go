// Package detect chooses the dialect of a file from its first 64 KiB
// (specs/input/format-detection.md).
package detect

import (
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/florian-devin/nvn/internal/ir"
)

// HeadSize is the number of leading (decompressed) bytes examined.
const HeadSize = 64 << 10

// Threshold is the score a dialect needs, with a margin over the second
// best, to be "detected" rather than "assumed".
const Threshold = 3

// Score is the score of one dialect.
type Score struct {
	Dialect ir.Dialect
	Score   int
}

// Result of a detection.
type Result struct {
	Dialect    ir.Dialect
	Confidence ir.Confidence
	Scores     []Score // best first
}

var (
	reSpectreSubckt   = regexp.MustCompile(`(?m)^[ \t]*(inline[ \t]+)?subckt[ \t]+\S+`)
	reSpectreEnds     = regexp.MustCompile(`(?m)^\s*ends\b`)
	reSpectreInstance = regexp.MustCompile(`(?m)^\s*[A-Za-z_]\w*\s+\([^)]*\)\s+\w+`)
	reSpectreParams   = regexp.MustCompile(`(?m)^\s*parameters\s+\w+\s*=`)
	reSpectreInclude  = regexp.MustCompile(`(?m)^\s*(ahdl_)?include\s+"`)
	reSpectreComment  = regexp.MustCompile(`(?m)^\s*//`)
	reSpectreMisc     = regexp.MustCompile(`(?m)^\s*(global\s+0|simulatorOptions|library\s+\w+|section\s+\w+)`)
	reCDLDirective    = regexp.MustCompile(`(?mi)^\*\.(pininfo|connect|global|scale|equation)\b`)
	reCDLDollar       = regexp.MustCompile(`(?i)\$\[\w+\]|\$(?:SUB|\.MODEL)[ \t]*=`)
	reCDLSize         = regexp.MustCompile(`(?i)\$[WL][ \t]*=`) // or a remark of HSPICE
	reCDLSlash        = regexp.MustCompile(`(?mi)^x\S*(\s+\S+)+\s+/\s+\S+`)
	reEldoCmd         = regexp.MustCompile(`(?mi)^\s*\.(connect|addlib|extract|defmac|setbus|sigbus|chrent)\b`)
	reEldoParam       = regexp.MustCompile(`(?mi)^\s*\.subckt\b.*\bparam:`)
	reHspiceDollar    = regexp.MustCompile(`(?m)\s\$\s`)
	reHspiceOption    = regexp.MustCompile(`(?mi)^\s*\.options?\b.*\b(post|probe|ingold|search)\b`)
	reHspiceCmd       = regexp.MustCompile(`(?mi)^\s*\.(alter|prot|protect|unprot|unprotect|hdl)\b`)
	reHspiceLib       = regexp.MustCompile(`(?mi)^\s*\.lib\s+'[^']+'\s+\w+`)
	reHspiceQuoted    = regexp.MustCompile(`=\s*'[^']*'`)
	reSpiceBraces     = regexp.MustCompile(`=\s*\{[^}]*\}`)
	reSpiceCmd        = regexp.MustCompile(`(?mi)^\s*\.(control|endc|func)\b`)
	reSpiceParams     = regexp.MustCompile(`(?i)\bparams:`)
	reSpiceDot        = regexp.MustCompile(`(?mi)^[ \t]*\.(subckt|ends|model|param|include|inc|lib|global|end)\b`)
	reBanner          = regexp.MustCompile(`(?mi)^\*.*\b(hspice|eldo|spectre|cdl|calibre|star-rc|starrc|quantus|ngspice|format:)`)
)

// Detect scores the dialects of a file from its first bytes and its path.
func Detect(head []byte, path string) Result {
	if len(head) > HeadSize {
		head = head[:HeadSize]
	}
	d, ok, spiceFirst := decisive(head)
	if ok {
		return Result{Dialect: d, Confidence: ir.Detected, Scores: []Score{{d, 100}}}
	}
	s := map[ir.Dialect]int{}
	count := func(re *regexp.Regexp, d ir.Dialect, w, maxHits int) {
		n := len(re.FindAllIndex(head, maxHits))
		s[d] += n * w
	}
	count(reSpectreSubckt, ir.Spectre, 3, 3)
	count(reSpectreEnds, ir.Spectre, 2, 3)
	count(reSpectreInstance, ir.Spectre, 1, 5)
	count(reSpectreParams, ir.Spectre, 3, 2)
	count(reSpectreInclude, ir.Spectre, 3, 2)
	count(reSpectreComment, ir.Spectre, 1, 3)
	count(reSpectreMisc, ir.Spectre, 3, 2)
	count(reCDLDirective, ir.CDL, 4, 3)
	count(reCDLDollar, ir.CDL, 5, 3)
	count(reCDLSize, ir.CDL, 3, 3)
	count(reCDLSlash, ir.CDL, 3, 3)
	if n := bangRemarks(head, 5); n > 0 {
		// No other SPICE dialect reads a "!" remark. Without any mark of
		// Spectre, where "!" is an operator, one settles the dialect.
		s[ir.Eldo] += n
		if s[ir.Spectre] == 0 {
			s[ir.Eldo] += 7
		}
	}
	count(reEldoCmd, ir.Eldo, 3, 3)
	count(reEldoParam, ir.Eldo, 4, 2)
	if !reCDLDollar.Match(head) {
		// CDL has "$ remarks" and quotes too: they say nothing in a file
		// with $[model] or $SUB=, which HSPICE would take for remarks.
		count(reHspiceDollar, ir.HSpice, 1, 5)
		count(reHspiceQuoted, ir.HSpice, 1, 3)
	}
	count(reHspiceOption, ir.HSpice, 3, 2)
	count(reHspiceCmd, ir.HSpice, 3, 2)
	count(reHspiceLib, ir.HSpice, 3, 2)
	count(reSpiceBraces, ir.Spice, 1, 3)
	count(reSpiceCmd, ir.Spice, 3, 2)
	count(reSpiceParams, ir.Spice, 3, 1)
	// Dot statements: SPICE family. They weigh little; they keep a plain
	// SPICE file from being taken for Spectre.
	count(reSpiceDot, ir.Spice, 1, 3)
	for _, m := range reBanner.FindAllSubmatch(leadingComments(head), 5) {
		switch strings.ToLower(string(m[1])) {
		case "hspice", "calibre", "star-rc", "starrc":
			s[ir.HSpice] += 3
		case "eldo":
			s[ir.Eldo] += 3
		case "spectre", "quantus":
			s[ir.Spectre] += 3
		case "cdl":
			s[ir.CDL] += 3
		case "ngspice":
			s[ir.Spice] += 3
		}
	}
	extensionHint(path, s)
	if spiceFirst {
		// "simulator lang=spice" as the first statement: a SPICE family
		// file, even if it switches to Spectre later.
		s[ir.Spectre] = 0
	}

	var scores []Score
	for _, d := range ir.Dialects {
		scores = append(scores, Score{d, s[d]})
	}
	sort.SliceStable(scores, func(i, j int) bool { return scores[i].Score > scores[j].Score })
	best := scores[0]
	if best.Score >= Threshold && best.Score-scores[1].Score >= 2 {
		return Result{Dialect: best.Dialect, Confidence: ir.Detected, Scores: scores}
	}
	if spiceFirst {
		return Result{Dialect: ir.Spice, Confidence: ir.Detected, Scores: scores}
	}
	return Result{Dialect: ir.Spice, Confidence: ir.Assumed, Scores: scores}
}

// bangRemarks counts, up to limit, the lines with an Eldo "!" remark: at
// the start of the line or after white space, outside comments of other
// kinds, quotes, braces and parentheses (where "!" is an operator).
func bangRemarks(head []byte, limit int) int {
	n := 0
	for first := true; len(head) > 0 && n < limit; first = false {
		line := head
		if i := bytes.IndexByte(head, '\n'); i >= 0 {
			line, head = head[:i], head[i+1:]
		} else {
			head = nil
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '*' || first && line[0] != '.' {
			continue // the first line may be a title
		}
		var quote byte
		depth := 0
	scan:
		for i, c := range line {
			start := i == 0 || line[i-1] == ' ' || line[i-1] == '\t'
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '\'' || c == '"':
				quote = c
			case c == '(' || c == '{':
				depth++
			case c == ')' || c == '}':
				depth--
			case depth > 0 || !start:
			case c == '$' || c == ';' || c == '/' && i+1 < len(line) && line[i+1] == '/':
				break scan
			case c == '!' && (i+1 == len(line) || line[i+1] != '='):
				n++
				break scan
			}
		}
	}
	return n
}

// decisive looks for markers that settle the dialect: "*SPEF" as the
// first statement, a "*|DSPF" (or "*|RSPF") line anywhere in the head, or
// "simulator lang=spectre" as the first statement. spiceFirst is set when the first statement is "simulator
// lang=spice".
func decisive(head []byte) (d ir.Dialect, ok, spiceFirst bool) {
	if IsSPEF(head) {
		return ir.SPEF, true, false
	}
	if bytes.Contains(head, []byte("*|DSPF")) || bytes.Contains(head, []byte("*|RSPF")) {
		for _, line := range bytes.Split(head, []byte("\n")) {
			t := bytes.TrimSpace(line)
			// Reduced SPF is read as DSPF, which reports it unsupported.
			if bytes.HasPrefix(t, []byte("*|DSPF")) || bytes.HasPrefix(t, []byte("*|RSPF")) {
				return ir.DSPF, true, false
			}
		}
	}
	first := true
	for _, line := range bytes.Split(head, []byte("\n")) {
		t := bytes.TrimSpace(line)
		if len(t) == 0 || t[0] == '*' || bytes.HasPrefix(t, []byte("//")) {
			continue
		}
		if !first {
			break
		}
		first = false
		if bytes.HasPrefix(t, []byte("simulator")) && bytes.Contains(t, []byte("lang")) {
			if bytes.Contains(t, []byte("spectre")) {
				return ir.Spectre, true, false
			}
			return "", false, bytes.Contains(t, []byte("spice"))
		}
	}
	return "", false, false
}

// IsSPEF reports whether the first statement of a head is "*SPEF" (blank
// lines and "//" comments skipped).
func IsSPEF(head []byte) bool {
	for len(head) > 0 {
		line := head
		if i := bytes.IndexByte(head, '\n'); i >= 0 {
			line, head = head[:i], head[i+1:]
		} else {
			head = nil
		}
		t := bytes.TrimSpace(line)
		if len(t) == 0 || bytes.HasPrefix(t, []byte("//")) {
			continue
		}
		if len(t) < 5 || !bytes.EqualFold(t[:5], []byte("*SPEF")) {
			return false
		}
		return len(t) == 5 || t[5] == ' ' || t[5] == '\t' || t[5] == '"'
	}
	return false
}

// extensionHint adds the small weight of the file extension.
func extensionHint(path string, s map[ir.Dialect]int) {
	name := strings.ToLower(filepath.Base(path))
	name = strings.TrimSuffix(name, ".gz")
	switch filepath.Ext(name) {
	case ".scs", ".spectre":
		s[ir.Spectre] += 2
	case ".dspf", ".spf":
		s[ir.DSPF] += 2
	case ".spef":
		s[ir.SPEF] += 2
	case ".cdl":
		s[ir.CDL] += 2
	case ".spi":
		s[ir.CDL]++
	case ".sp", ".hsp":
		s[ir.HSpice]++
	case ".spice", ".cir", ".ckt":
		s[ir.Spice]++
	}
}

// Extension returns the hint of a file name for folder discovery
// (specs/input/format-detection.md#extensions): known reports whether it
// is a netlist extension. Calibre PEX names (cell.pex.netlist,
// cell.pex.netlist.pex, cell.pex.netlist.CELL.pxi) are netlists.
func Extension(path string) (known bool) {
	name := strings.ToLower(filepath.Base(path))
	name = strings.TrimSuffix(name, ".gz")
	if strings.Contains(name, ".pex.netlist") {
		return true
	}
	switch filepath.Ext(name) {
	case ".scs", ".spectre", ".dspf", ".spf", ".spef", ".cdl", ".spi", ".sp", ".hsp", ".spice",
		".cir", ".ckt", ".net", ".netlist", ".inc", ".lib", ".mod", ".l", ".pex", ".pxi":
		return true
	}
	return false
}

// Sniff reports whether the head of a file without a known extension looks
// like a netlist: it has a decisive marker or a clear score.
func Sniff(head []byte) bool {
	r := Detect(head, "")
	return r.Confidence == ir.Detected && r.Scores[0].Score >= Threshold
}

// leadingComments returns the comment lines before the first statement,
// at most the first 12 lines, where tool banners are written.
func leadingComments(head []byte) []byte {
	off := 0
	for n := 0; off < len(head) && n < 12; n++ {
		end := bytes.IndexByte(head[off:], '\n')
		if end < 0 {
			end = len(head) - off
		}
		t := bytes.TrimSpace(head[off : off+end])
		if len(t) > 0 && t[0] != '*' && !bytes.HasPrefix(t, []byte("//")) {
			break
		}
		off += end + 1
	}
	return head[:min(off, len(head))]
}

// reExtraction matches the extraction tools named in leading comments
// (REQ-PAR-035): their R, C and L elements without a model are parasitic.
var reExtraction = regexp.MustCompile(`(?i)\b(calibre|star-?rc\w*|quantus|ngspice file created from)\b`)

var reMagic = regexp.MustCompile(`(?i)\bngspice file created from\b`)

// MagicBanner reports whether the leading comments of a file are those of
// Magic.
func MagicBanner(head []byte) bool { return reMagic.Match(leadingComments(head)) }

// ExtractionBanner reports whether the leading comments of a file name an
// extraction tool (Calibre, StarRC, Quantus, Magic's "NGSPICE file created
// from <cell>.ext").
func ExtractionBanner(head []byte) bool {
	return reExtraction.Match(leadingComments(head))
}
