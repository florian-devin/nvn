// Command winruntime writes and checks the MANIFEST of the embedded
// window's runtime (specs/cli/embedded-window.md#the-window-runtime,
// REQ-CLI-013, REQ-CLI-014). It is a static program, so that the check
// also runs in a bare Rocky Linux 8 container.
//
//	winruntime manifest -dir DIR -version V -arch A -cef X -chromium Y
//	winruntime check -dir DIR [-version V] [-arch A] [-helpers]
//	winruntime elfs -dir DIR     (lists the ELF files, one absolute path per line)
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/florian-devin/nvn/internal/window"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "manifest":
		err = manifestCmd(os.Args[2:])
	case "check":
		err = checkCmd(os.Args[2:])
	case "elfs":
		err = elfsCmd(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "winruntime:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: winruntime manifest|check -dir DIR ...")
	os.Exit(2)
}

func manifestCmd(args []string) error {
	fl := flag.NewFlagSet("manifest", flag.ExitOnError)
	dir := fl.String("dir", "", "runtime directory")
	m := &window.Manifest{}
	fl.StringVar(&m.Version, "version", "", "nvn version")
	fl.StringVar(&m.Arch, "arch", "", "amd64 or arm64")
	fl.StringVar(&m.CEF, "cef", "", "CEF version")
	fl.StringVar(&m.Chromium, "chromium", "", "Chromium version")
	_ = fl.Parse(args)
	if *dir == "" || m.Version == "" || m.Arch == "" || m.CEF == "" || m.Chromium == "" {
		return fmt.Errorf("manifest needs -dir, -version, -arch, -cef and -chromium")
	}
	files, err := window.Scan(os.DirFS(*dir))
	if err != nil {
		return err
	}
	m.Files = files
	f, err := os.Create(filepath.Join(*dir, window.ManifestName))
	if err != nil {
		return err
	}
	if _, err := m.WriteTo(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// elfsCmd lists the ELF files of a runtime for scripts/runtime/check.sh,
// which runs where find is not installed. No ELF file is an error.
func elfsCmd(args []string) error {
	fl := flag.NewFlagSet("elfs", flag.ExitOnError)
	dir := fl.String("dir", "", "runtime directory")
	_ = fl.Parse(args)
	abs, err := filepath.Abs(*dir)
	if *dir == "" || err != nil {
		return fmt.Errorf("elfs needs -dir")
	}
	files, err := window.Scan(os.DirFS(abs))
	if err != nil {
		return err
	}
	n := 0
	for _, f := range files {
		p := filepath.Join(abs, filepath.FromSlash(f.Path))
		if isELF(p) {
			fmt.Println(p)
			n++
		}
	}
	if n == 0 {
		return fmt.Errorf("no ELF file in %s", abs)
	}
	return nil
}

func checkCmd(args []string) error {
	fl := flag.NewFlagSet("check", flag.ExitOnError)
	var o checkOptions
	fl.StringVar(&o.dir, "dir", "", "runtime directory")
	fl.StringVar(&o.version, "version", "", "expected nvn version (empty: any)")
	fl.StringVar(&o.arch, "arch", "", "expected architecture (empty: any)")
	fl.BoolVar(&o.helpers, "helpers", false, "require nvn-window and nvn-window-subprocess")
	_ = fl.Parse(args)
	if o.dir == "" {
		return fmt.Errorf("check needs -dir")
	}
	problems, err := check(o)
	if err != nil {
		return err
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "FAIL", p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d problem(s) in %s", len(problems), o.dir)
	}
	fmt.Println("winruntime: runtime check passed:", o.dir)
	return nil
}
