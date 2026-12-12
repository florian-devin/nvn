package gen

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Library files written by WriteLibrary.
const (
	LibraryEntry  = "models.lib" // the sections
	LibraryModels = "models.mdl" // the model cards every section includes
)

// LibrarySpec describes a synthetic SPICE model library
// (specs/quality/testing.md#scaling-tests): Sections corner sections,
// each setting the corner parameters and including one shared model file
// of Families binned MOS families. The model file is the same whatever
// the number of sections, so a library with more sections has more
// sections reaching the same cards, not more cards.
type LibrarySpec struct {
	Sections int
	// Families is the number of model families, NMOS and PMOS in turn;
	// each has Bins bins cut in length.
	Families int
	Bins     int
	// Params is the number of extra parameters per card, with values
	// that do not depend on the section.
	Params int
}

// WriteLibrary writes the library of a spec into dir: LibraryEntry and
// LibraryModels.
func WriteLibrary(dir string, s LibrarySpec) error {
	if s.Sections < 1 || s.Families < 1 || s.Bins < 1 {
		return fmt.Errorf("a library needs at least one section, one family and one bin")
	}
	if err := writeFile(filepath.Join(dir, LibraryEntry), func(w io.Writer) error { return writeSections(w, s) }); err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, LibraryModels), func(w io.Writer) error { return writeCards(w, s) })
}

func writeFile(path string, fn func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// SectionName is the name of section i of a generated library.
func SectionName(i int) string { return fmt.Sprintf("c%03d", i) }

func writeSections(out io.Writer, s LibrarySpec) error {
	w := bufio.NewWriterSize(out, 1<<16)
	_, _ = w.WriteString("* Synthetic model library (nvn gennetlist -library)\n")
	for i := 0; i < s.Sections; i++ {
		n := SectionName(i)
		// Corner shifts of a few millivolts, distinct per section.
		fmt.Fprintf(w, "\n.lib %s\n.param dvth_n=%dm dvth_p=%dm\n.include '%s'\n.endl %s\n",
			n, i%41-20, 20-i%37, LibraryModels, n)
	}
	return w.Flush()
}

func writeCards(out io.Writer, s LibrarySpec) error {
	w := bufio.NewWriterSize(out, 1<<20)
	_, _ = w.WriteString("* Synthetic model cards (nvn gennetlist -library)\n")
	for f := 0; f < s.Families; f++ {
		typ, name, shift, sign := "nmos", fmt.Sprintf("nch%d", f), "dvth_n", ""
		if f%2 == 1 {
			typ, name, shift, sign = "pmos", fmt.Sprintf("pch%d", f), "dvth_p", "-"
		}
		lo := 20e-9
		for b := 1; b <= s.Bins; b++ {
			hi := lo * 2
			if b == s.Bins {
				hi = 1e-3
			}
			fmt.Fprintf(w, ".model %s.%d %s level=54 version=4.5 lmin=%g lmax=%g wmin=1e-07 wmax=1e-05\n+ vth0='%s%dm+%s' toxe=1.8e-09\n",
				name, b, typ, lo, hi, sign, 400+b, shift)
			for p := 0; p < s.Params; p++ {
				fmt.Fprintf(w, "+ p%d=%du\n", p, f*1000+b*10+p)
			}
			lo = hi
		}
	}
	return w.Flush()
}

// LibrarySize returns the total size in bytes of the library of a spec,
// without writing it.
func LibrarySize(s LibrarySpec) int64 {
	var c counter
	_ = writeSections(&c, s)
	_ = writeCards(&c, s)
	return c.n
}

// LibraryForSize returns the spec with the given sections, bins and
// parameters whose size is about target bytes, by choosing the number of
// families.
func LibraryForSize(sections, bins, params int, target int64) LibrarySpec {
	s := LibrarySpec{Sections: sections, Families: 1, Bins: bins, Params: params}
	one := LibrarySize(s)
	per := LibrarySize(LibrarySpec{Sections: sections, Families: 2, Bins: bins, Params: params}) - one
	if per > 0 && target > one {
		s.Families = 1 + int((target-one)/per)
	}
	return s
}
