package parse

import (
	"bytes"

	"github.com/florian-devin/nvn/internal/ir"
)

// langSwitch is a "simulator lang=…" statement in a chunk: the language of
// the lines after it.
type langSwitch struct {
	at   int   // offset of the statement's line
	off  int   // offset of the line after the statement
	line int32 // 0-based line of that line within the chunk
	lang ir.Dialect
}

var simulatorWord = []byte("simulator")

// langSwitches finds the "simulator lang=spectre|spice" statements of a
// chunk (specs/parsing/lexical-rules.md#spectre). Like the chunk alignment
// rule, it looks at lines only: a statement is a line whose first word is
// "simulator" and that does not follow a line ending with '\'. spiceDialect
// is the SPICE family dialect that "lang=spice" selects.
func langSwitches(data []byte, spiceDialect ir.Dialect) []langSwitch {
	if !bytes.Contains(data, simulatorWord) {
		return nil
	}
	var out []langSwitch
	prevBackslash := false
	line := int32(0)
	for pos := 0; pos < len(data); line++ {
		end := bytes.IndexByte(data[pos:], '\n')
		next := len(data)
		if end >= 0 {
			next = pos + end + 1
		} else {
			end = len(data) - pos
		}
		l := bytes.TrimRight(data[pos:pos+end], " \t\r")
		t := bytes.TrimLeft(l, " \t")
		if !prevBackslash && bytes.HasPrefix(t, simulatorWord) && len(t) > len(simulatorWord) &&
			(t[len(simulatorWord)] == ' ' || t[len(simulatorWord)] == '\t') {
			if lang, ok := switchLang(t[len(simulatorWord):], spiceDialect); ok {
				out = append(out, langSwitch{at: pos, off: next, line: line + 1, lang: lang})
			}
		}
		prevBackslash = len(l) > 0 && l[len(l)-1] == '\\'
		pos = next
	}
	return out
}

// switchLang reads "lang = spectre|spice" among the options of a
// simulator statement.
func switchLang(s []byte, spiceDialect ir.Dialect) (ir.Dialect, bool) {
	i := bytes.Index(s, []byte("lang"))
	if i < 0 {
		return "", false
	}
	s = bytes.TrimLeft(s[i+4:], " \t")
	if len(s) == 0 || s[0] != '=' {
		return "", false
	}
	s = bytes.TrimLeft(s[1:], " \t")
	j := 0
	for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != '\\' {
		j++
	}
	switch string(s[:j]) {
	case "spectre":
		return ir.Spectre, true
	case "spice":
		return spiceDialect, true
	}
	return "", false
}

// spiceDialectOf is the SPICE family dialect used by the SPICE parts of a
// file: its own dialect when it is a SPICE family file, spice otherwise.
func spiceDialectOf(d ir.Dialect) ir.Dialect {
	if d.SpiceFamily() {
		return d
	}
	return ir.Spice
}
