package lex

import (
	"bytes"
	"unicode/utf8"
)

// SplitSpectre returns the statements of a chunk under the Spectre
// lexical rules (specs/parsing/lexical-rules.md#spectre): "//" comments,
// comment lines starting with '*', and '\' at the end of a line joining
// the next line. A '+' at the start of a line also continues the previous
// statement, as in the SPICE family (seen in PDK model files). Braces are
// left in the text: blocks are handled by the parser.
func SplitSpectre(data []byte) []Statement {
	s := &spectreLexer{}
	s.out = make([]Statement, 0, bytes.Count(data, []byte("\n"))+1)
	pos := 0
	for pos < len(data) {
		end := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		if end < 0 {
			line = data[pos:]
			pos = len(data)
		} else {
			line = data[pos : pos+end]
			pos += end + 1
		}
		s.physical(bytes.TrimSuffix(line, []byte("\r")))
		s.line++
	}
	s.flush()
	return s.out
}

type spectreLexer struct {
	line  int32
	cur   *Statement
	buf   []byte
	quote byte
	cont  bool // the previous line ended with '\'
	out   []Statement
}

func (s *spectreLexer) physical(line []byte) {
	// The continuation mark is the last non-blank byte of the raw line, as
	// in the chunk alignment rule (source.AlignStart).
	raw := bytes.TrimRight(line, " \t\r\f\v")
	backslash := len(raw) > 0 && raw[len(raw)-1] == '\\'
	if backslash {
		raw = raw[:len(raw)-1]
	}
	if s.cont {
		s.cont = backslash
		if s.cur != nil {
			s.cur.EndLine = s.line
			s.appendText(bytes.TrimLeft(raw, " \t"), true)
		}
		return
	}
	i := 0
	for i < len(raw) && isBlank(raw[i]) {
		i++
	}
	if i == len(raw) {
		if backslash {
			// A lone '\' is a statement start for the chunk alignment
			// rule: it starts a statement continued on the next line.
			s.flush()
			s.start(int32(len(line)))
			s.cont = true
		}
		return
	}
	switch {
	case raw[i] == '*', raw[i] == '/' && i+1 < len(raw) && raw[i+1] == '/':
		return // comment line; a trailing '\' does not continue a comment
	case raw[i] == '+':
		if s.cur == nil {
			s.start(int32(i + 1))
			s.cur.Err = OrphanContinuation
			s.cont = backslash
			return
		}
		s.cur.EndLine = s.line
		s.appendText(bytes.TrimLeft(raw[i+1:], " \t"), true)
		s.cont = backslash
		return
	}
	s.flush()
	s.start(int32(i + 1))
	s.appendText(raw[i:], false)
	s.cont = backslash
}

func (s *spectreLexer) start(col int32) {
	s.cur = &Statement{Line: s.line, EndLine: s.line, Col: col}
	s.buf = s.buf[:0]
	s.quote = 0
}

// appendText adds the content of a physical line, without its "//"
// comment.
func (s *spectreLexer) appendText(text []byte, continuation bool) {
	if s.cur.Err == TooLong {
		return
	}
	n := len(text)
	for i := 0; i < len(text); i++ {
		c := text[i]
		if s.quote != 0 {
			if c == '\\' && i+1 < len(text) {
				i++
				continue
			}
			if c == s.quote {
				s.quote = 0
			}
			continue
		}
		if c == '"' {
			s.quote = c
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			n = i
			break
		}
	}
	text = bytes.TrimRight(text[:n], " \t\r")
	if continuation && len(text) > 0 {
		s.buf = bytes.TrimRight(s.buf, " \t")
		if len(s.buf) > 0 {
			s.buf = append(s.buf, ' ')
		}
	}
	if len(s.buf)+len(text) > MaxStatement {
		s.cur.Err = TooLong
		s.buf = s.buf[:0]
		return
	}
	if utf8.Valid(text) {
		s.buf = append(s.buf, text...)
	} else {
		s.buf = appendLatin1(s.buf, text)
	}
}

func (s *spectreLexer) flush() {
	if s.cur == nil {
		return
	}
	st := *s.cur
	st.Text = string(s.buf)
	if st.Err == NoError && s.quote != 0 {
		st.Err = Unbalanced
	}
	s.out = append(s.out, st)
	s.cur = nil
	s.buf = s.buf[:0]
}
