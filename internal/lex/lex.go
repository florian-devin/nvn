// Package lex turns the bytes of a SPICE family chunk into statements and
// tokens (specs/parsing/lexical-rules.md).
package lex

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// MaxStatement is the longest statement accepted (LEX-E-LINE-TOO-LONG).
const MaxStatement = 1 << 20

// Flags are the lexical differences between SPICE family dialects.
type Flags struct {
	Dollar    bool // '$' starts an inline comment (spice, hspice, cdl)
	Semicolon bool // ';' starts an inline comment (spice)
	Bang      bool // '!' starts an inline comment (eldo)
	CDL       bool // '*.' directives and '$' extensions
	// DSPF hands '*|' records and the "* Instance Section" comment to the
	// parser as directives (specs/parsing/dialects/dspf.md).
	DSPF bool
}

// InstanceSection is the directive text of a DSPF comment line that
// introduces the instance section ("* Instance Section").
const InstanceSection = "|INSTANCE SECTION"

// Error kinds of a statement.
type Error uint8

// Statement errors.
const (
	NoError Error = iota
	TooLong
	Unbalanced
	OrphanContinuation
)

// Statement is a logical line: a first line and its continuation lines,
// comments removed.
type Statement struct {
	Text    string
	Line    int32 // first physical line, 0-based within the chunk
	EndLine int32 // last physical line, 0-based within the chunk
	Col     int32 // 1-based column of the first character
	// Directive is set for a CDL "*." record or a DSPF "*|" record; Text
	// starts after "*".
	Directive bool
	Err       Error
}

// Lexer splits a chunk into statements. A chunk always starts on a
// statement start (or at the start of a file).
type Lexer struct {
	data  []byte
	pos   int
	line  int32
	flags Flags
	cur   *Statement // &st while a statement is open, nil otherwise
	st    Statement
	buf   []byte
	state quoteState
	out   []Statement
}

// Split returns the statements of a chunk.
func Split(data []byte, f Flags) []Statement {
	return SplitInto(nil, data, f)
}

// SplitInto is Split appending to dst[:0], so that a caller can reuse one
// buffer for every chunk.
func SplitInto(dst []Statement, data []byte, f Flags) []Statement {
	l := &Lexer{data: data, flags: f}
	if n := bytes.Count(data, []byte("\n")) + 1; cap(dst) < n {
		dst = make([]Statement, 0, n)
	}
	l.out = dst[:0]
	return l.run()
}

type quoteState struct {
	quote byte // '\'' or '"' when inside quotes
	brace int  // depth of {…}
}

func (l *Lexer) run() []Statement {
	for l.pos < len(l.data) {
		end := bytes.IndexByte(l.data[l.pos:], '\n')
		var line []byte
		if end < 0 {
			line = l.data[l.pos:]
			l.pos = len(l.data)
		} else {
			line = l.data[l.pos : l.pos+end]
			l.pos += end + 1
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		l.physical(line)
		l.line++
	}
	l.flush()
	return l.out
}

// blank marks ' ', '\t', '\r', '\f' and '\v'.
var blank = [256]bool{' ': true, '\t': true, '\r': true, '\f': true, '\v': true}

func isBlank(c byte) bool { return blank[c] }

// trimBlanksRight removes trailing ' ', '\t' and '\r' (bytes.TrimRight
// without building a character set for every line).
func trimBlanksRight(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

func (l *Lexer) physical(line []byte) {
	i := 0
	for i < len(line) && isBlank(line[i]) {
		i++
	}
	if i == len(line) {
		return // blank line
	}
	switch line[i] {
	case '*':
		if l.flags.CDL && i+1 < len(line) && line[i+1] == '.' {
			l.flush()
			l.start(int32(i+1), true)
			l.appendText(line[i+1:], false)
			return
		}
		if l.flags.DSPF {
			if i+1 < len(line) && line[i+1] == '|' {
				// Records are one line; they never take '$' comments.
				l.flush()
				l.start(int32(i+1), true)
				l.cur.Text = string(trimBlanksRight(line[i+1:]))
				l.out = append(l.out, *l.cur)
				l.cur = nil
				return
			}
			if IsInstanceSection(line[i+1:]) {
				l.flush()
				l.out = append(l.out, Statement{Text: InstanceSection, Line: l.line, EndLine: l.line, Col: int32(i + 1), Directive: true})
				return
			}
		}
		return // comment line
	case '+':
		if l.cur == nil {
			l.start(int32(i+1), false)
			l.cur.Err = OrphanContinuation
			return
		}
		l.cur.EndLine = l.line
		// A Spectre-style '\' before a '+' continuation is tolerated.
		if n := len(l.buf); n > 0 && l.buf[n-1] == '\\' && (n == 1 || isBlank(l.buf[n-2])) {
			l.buf = l.buf[:n-1]
		}
		l.appendText(bytes.TrimLeft(line[i+1:], " \t"), true)
		return
	}
	l.flush()
	l.start(int32(i+1), false)
	l.appendText(line[i:], false)
}

// IsInstanceSection reports whether the text of a comment line (after
// '*') announces the DSPF instance section: "Instance Section" in any
// case, alone on the line apart from blanks and '*'.
func IsInstanceSection(text []byte) bool {
	t := bytes.Trim(text, " \t\r*")
	return len(t) == len("instance section") && bytes.EqualFold(t, []byte("instance section"))
}

func (l *Lexer) start(col int32, directive bool) {
	l.st = Statement{Line: l.line, EndLine: l.line, Col: col, Directive: directive}
	l.cur = &l.st
	l.buf = l.buf[:0]
	l.state = quoteState{}
}

// appendText adds a physical line's content, removing inline comments.
func (l *Lexer) appendText(text []byte, continuation bool) {
	if l.cur.Err == TooLong {
		return
	}
	if continuation {
		for len(l.buf) > 0 && (l.buf[len(l.buf)-1] == ' ' || l.buf[len(l.buf)-1] == '\t') {
			l.buf = l.buf[:len(l.buf)-1]
		}
		l.buf = append(l.buf, ' ')
	}
	n := l.commentStart(text)
	text = trimBlanksRight(text[:n])
	if len(l.buf)+len(text) > MaxStatement {
		l.cur.Err = TooLong
		l.buf = l.buf[:0]
		return
	}
	if utf8.Valid(text) {
		l.buf = append(l.buf, text...)
	} else {
		l.buf = appendLatin1(l.buf, text)
	}
}

// appendLatin1 appends text, reading bytes that are not valid UTF-8 as
// Latin-1.
func appendLatin1(dst, text []byte) []byte {
	for len(text) > 0 {
		r, size := utf8.DecodeRune(text)
		if r == utf8.RuneError && size <= 1 {
			dst = utf8.AppendRune(dst, rune(text[0]))
			text = text[1:]
			continue
		}
		dst = append(dst, text[:size]...)
		text = text[size:]
	}
	return dst
}

// commentStart returns the length of text before an inline comment. The
// quote and brace state carries over continuation lines.
func (l *Lexer) commentStart(text []byte) int {
	st := &l.state
	for i := 0; i < len(text); i++ {
		c := text[i]
		if st.quote != 0 {
			if c == st.quote {
				st.quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			st.quote = c
			continue
		case '{':
			st.brace++
			continue
		case '}':
			if st.brace > 0 {
				st.brace--
			}
			continue
		}
		if st.brace > 0 {
			continue
		}
		if i > 0 && !isBlank(text[i-1]) {
			continue
		}
		switch {
		case c == '$' && l.flags.Dollar:
			if l.flags.CDL && isCDLExtension(text[i:]) {
				continue
			}
			return i
		case c == ';' && l.flags.Semicolon:
			return i
		case c == '!' && l.flags.Bang:
			if i+1 < len(text) && text[i+1] == '=' {
				continue // the != operator, not a comment
			}
			return i
		}
	}
	return len(text)
}

// cdlExtensions are the CDL '$' keywords recognised before the comment rule.
var cdlExtensions = []string{".model", "sub", "w", "l", "x", "y", "d", "t"}

func isCDLExtension(s []byte) bool {
	if len(s) > 1 && s[1] == '[' {
		return true
	}
	rest := s[1:]
	n := 0
	for n < len(rest) && rest[n] != '=' && !isBlank(rest[n]) {
		n++
	}
	name := rest[:n]
	for n < len(rest) && isBlank(rest[n]) {
		n++
	}
	if n >= len(rest) || rest[n] != '=' {
		return false
	}
	for _, k := range cdlExtensions {
		if strings.EqualFold(string(name), k) {
			return true
		}
	}
	return false
}

func (l *Lexer) flush() {
	if l.cur == nil {
		return
	}
	s := *l.cur
	s.Text = string(l.buf)
	if s.Err == NoError && (l.state.quote != 0 || l.state.brace != 0) {
		s.Err = Unbalanced
	}
	l.out = append(l.out, s)
	l.cur = nil
	l.buf = l.buf[:0]
}
