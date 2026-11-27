package lex

import (
	"fmt"
	"strings"
	"testing"
)

var spice = Flags{Dollar: true, Semicolon: true}

func texts(st []Statement) string {
	var b strings.Builder
	for _, s := range st {
		fmt.Fprintf(&b, "%d-%d:%d %q", s.Line, s.EndLine, s.Col, s.Text)
		if s.Directive {
			b.WriteString(" dir")
		}
		if s.Err != NoError {
			fmt.Fprintf(&b, " err%d", s.Err)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestContinuationAndComments(t *testing.T) {
	in := "M1 d g s b nch\r\n* comment between\n\n+ w=1u $ trailing\n  +l=40n ; semi\nR1 vdd! net$1 1k $comment\n"
	want := "0-4:1 \"M1 d g s b nch w=1u l=40n\"\n5-5:1 \"R1 vdd! net$1 1k\"\n"
	if got := texts(Split([]byte(in), spice)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func TestDialectComments(t *testing.T) {
	in := "R1 a b 1k ; x ! y $ z\n"
	cases := []struct {
		f    Flags
		want string
	}{
		{Flags{Dollar: true, Semicolon: true}, "R1 a b 1k"},
		{Flags{Dollar: true}, "R1 a b 1k ; x ! y"},            // hspice
		{Flags{Bang: true}, "R1 a b 1k ; x"},                  // eldo
		{Flags{Dollar: true, CDL: true}, "R1 a b 1k ; x ! y"}, // cdl
	}
	for _, c := range cases {
		st := Split([]byte(in), c.f)
		if len(st) != 1 || st[0].Text != c.want {
			t.Errorf("%+v: %q", c.f, texts(st))
		}
	}
	// Comment characters inside quotes and braces are kept.
	st := Split([]byte("X1 a b c w='a $ b' l={c ; d} $ end\n"), spice)
	if st[0].Text != "X1 a b c w='a $ b' l={c ; d}" {
		t.Errorf("quoted: %q", st[0].Text)
	}
	// Eldo: names ending in '!' are not comments.
	st = Split([]byte("MP1 bl pre vdd! vdd! pch w=wp ! precharge\n"), Flags{Bang: true})
	if st[0].Text != "MP1 bl pre vdd! vdd! pch w=wp" {
		t.Errorf("bang: %q", st[0].Text)
	}
}

func TestCDL(t *testing.T) {
	cdl := Flags{Dollar: true, CDL: true}
	in := "*.PININFO a:I y:O\n* plain comment\nR0 a b 120 $[rppoly] $W=0.4u $L=1u $SUB=vss $ comment\n"
	st := Split([]byte(in), cdl)
	if len(st) != 2 || !st[0].Directive || st[0].Text != ".PININFO a:I y:O" ||
		st[1].Text != "R0 a b 120 $[rppoly] $W=0.4u $L=1u $SUB=vss" {
		t.Errorf("%s", texts(st))
	}
}

func TestErrors(t *testing.T) {
	st := Split([]byte("+ orphan\nR1 a b 'unclosed\nR2 a b {x\n+ }\n"), spice)
	if len(st) != 3 || st[0].Err != OrphanContinuation || st[1].Err != Unbalanced || st[2].Err != NoError {
		t.Errorf("%s", texts(st))
	}
	long := "R1 a b " + strings.Repeat("x", MaxStatement) + "\nR2 a b 1\n"
	st = Split([]byte(long), spice)
	if len(st) != 2 || st[0].Err != TooLong || st[1].Text != "R2 a b 1" {
		t.Errorf("too long: %d statements", len(st))
	}
}

func TestBackslashBeforePlus(t *testing.T) {
	st := Split([]byte("XM0 out A VDD \\\n+ AD=1\n"), spice)
	if st[0].Text != "XM0 out A VDD AD=1" {
		t.Errorf("%q", st[0].Text)
	}
}

func TestLatin1(t *testing.T) {
	st := Split([]byte("R1 a b 1k\xb5\n"), spice)
	if st[0].Text != "R1 a b 1kµ" {
		t.Errorf("%q", st[0].Text)
	}
}

func TestTokenize(t *testing.T) {
	toks, ok := Tokenize(`X1 (a, b) inv w = 'x*2' l={y} p="s" c==d e<=f g=1`)
	if !ok {
		t.Fatal("not ok")
	}
	var got []string
	for _, tk := range toks {
		got = append(got, fmt.Sprintf("%d:%s", tk.Kind, tk.Text))
	}
	want := "0:X1 5:( 0:a 7:, 0:b 6:) 0:inv 0:w 4:= 1:x*2 0:l 4:= 3:y 0:p 4:= 2:s 0:c==d 0:e<=f 0:g 4:= 0:1"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	if _, ok := Tokenize("a 'b"); ok {
		t.Error("unclosed quote accepted")
	}
}

func FuzzSplit(f *testing.F) {
	f.Add([]byte("M1 a b c d nch w=1u\n+ l=1u $ c\n*.PININFO a:I\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, fl := range []Flags{spice, {Bang: true}, {Dollar: true, CDL: true}} {
			for _, s := range Split(data, fl) {
				Tokenize(s.Text)
			}
		}
	})
}

func TestDSPFRecords(t *testing.T) {
	in := "*|DSPF 1.3\n*|NET BL 21.06PF $ not a comment\n* plain comment\nR1 BL BL:1 0.82 $ c\n* Instance Section\n*  instance section  *\nM1 d g s b n\n"
	want := "0-0:1 \"|DSPF 1.3\" dir\n1-1:1 \"|NET BL 21.06PF $ not a comment\" dir\n3-3:1 \"R1 BL BL:1 0.82\"\n" +
		"4-4:1 \"|INSTANCE SECTION\" dir\n5-5:1 \"|INSTANCE SECTION\" dir\n6-6:1 \"M1 d g s b n\"\n"
	if got := texts(Split([]byte(in), Flags{Dollar: true, DSPF: true})); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// Without the flag, records are comments.
	if got := texts(Split([]byte(in), Flags{Dollar: true})); strings.Contains(got, "dir") {
		t.Errorf("records without the DSPF flag: %s", got)
	}
}

func TestSpectreStatements(t *testing.T) {
	in := "// header\nsimulator lang=spectre\nsubckt inv (a y \\\n  vdd vss)  // ports\n" +
		"* star comment\nparameters a=1\n+ b=2\n\nM1 (y a vss vss) nch w=1u \\\n\n" +
		"R1 (a b) resistor r=1 // c\nsave \"x // y\" z\n+ orphan\nnet\\<0\\> n\n"
	want := "1-1:1 \"simulator lang=spectre\"\n2-3:1 \"subckt inv (a y vdd vss)\"\n" +
		"5-6:1 \"parameters a=1 b=2\"\n8-9:1 \"M1 (y a vss vss) nch w=1u\"\n" +
		"10-10:1 \"R1 (a b) resistor r=1\"\n11-12:1 \"save \\\"x // y\\\" z orphan\"\n13-13:1 \"net\\\\<0\\\\> n\"\n"
	if got := texts(SplitSpectre([]byte(in))); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	st := SplitSpectre([]byte("+ x\nsave \"open\n"))
	if len(st) != 2 || st[0].Err != OrphanContinuation || st[1].Err != Unbalanced {
		t.Errorf("errors: %s", texts(st))
	}
}
