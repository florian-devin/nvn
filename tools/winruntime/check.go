package main

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/window"
)

type checkOptions struct {
	dir, version, arch string
	helpers            bool
}

// hostLibs are the libraries that the host provides (REQ-CLI-013): glibc's
// own, by soname. Everything else must be found in the runtime.
var hostLibs = map[string]bool{
	"libc.so.6": true, "libm.so.6": true, "libdl.so.2": true, "libpthread.so.0": true,
	"librt.so.1": true, "libresolv.so.2": true,
	"ld-linux-x86-64.so.2": true, "ld-linux-aarch64.so.1": true,
}

// required lists files that every runtime has; the libraries opened at
// run time with dlopen are among them, since ldd does not show them.
var required = []string{
	"libcef.so", "libvk_swiftshader.so", "vk_swiftshader_icd.json",
	"icudtl.dat", "v8_context_snapshot.bin", "resources.pak", "chrome_100_percent.pak",
	"locales/en-US.pak", "fonts/fonts.conf", "THIRD_PARTY_NOTICES.md",
	"lib/libsoftokn3.so", "lib/libfreebl3.so", "lib/libfreeblpriv3.so", "lib/libnssckbi.so",
}

// requiredAnywhere are found at the top level or in lib/. The helper
// opens libxcb with dlopen to set the window's dark variant.
var requiredAnywhere = []string{"libvulkan.so.1", "libxcb.so.1"}

var helpers = []string{"nvn-window", "nvn-window-subprocess"}

// maxGlibc is the newest glibc symbol version a runtime file may need.
var maxGlibc = [2]int{2, 28}

const (
	topRunpath = "$ORIGIN:$ORIGIN/lib"
	libRunpath = "$ORIGIN"
)

func check(o checkOptions) ([]string, error) {
	var problems []string
	fail := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	fsys := os.DirFS(o.dir)

	// MANIFEST: complete, nothing unlisted, the expected version.
	mf, err := os.Open(filepath.Join(o.dir, window.ManifestName))
	if err != nil {
		return nil, err
	}
	m, err := window.ParseManifest(mf)
	mf.Close()
	if err != nil {
		return nil, fmt.Errorf("MANIFEST: %v", err)
	}
	if err := m.Verify(fsys); err != nil {
		fail("%v", err)
	}
	if extra, err := m.Extra(fsys); err != nil {
		fail("%v", err)
	} else {
		for _, e := range extra {
			fail("%s: not listed in MANIFEST", e)
		}
	}
	if o.version != "" && m.Version != o.version {
		fail("MANIFEST version %s, want %s", m.Version, o.version)
	}
	if o.arch != "" && m.Arch != o.arch {
		fail("MANIFEST arch %s, want %s", m.Arch, o.arch)
	}

	exists := func(p string) bool {
		info, err := fs.Stat(fsys, p)
		return err == nil && info.Mode().IsRegular()
	}
	need := append([]string(nil), required...)
	if o.helpers {
		need = append(need, helpers...)
	}
	for _, p := range need {
		if !exists(p) {
			fail("%s: missing", p)
		}
	}
	for _, p := range requiredAnywhere {
		if !exists(p) && !exists("lib/"+p) {
			fail("%s: missing (top level or lib/)", p)
		}
	}
	if info, err := fs.Stat(fsys, "gio-modules"); err != nil || !info.IsDir() {
		fail("gio-modules/: missing")
	} else if ents, _ := fs.ReadDir(fsys, "gio-modules"); len(ents) != 0 {
		fail("gio-modules/ is not empty")
	}
	// The setuid sandbox helper is never shipped (REQ-CLI-019).
	if _, err := fs.Stat(fsys, "chrome-sandbox"); err == nil {
		fail("chrome-sandbox: must not be shipped")
	}

	// ELF files: RUNPATH, dependencies found in the runtime or on the
	// host's glibc, no glibc symbol version above 2.28.
	files, err := window.Scan(fsys)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		p := filepath.Join(o.dir, filepath.FromSlash(f.Path))
		if !isELF(p) {
			continue
		}
		problems = append(problems, checkELF(o.dir, f.Path, p)...)
	}
	return problems, nil
}

func isELF(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [4]byte
	n, _ := f.Read(b[:])
	return n == 4 && bytes.Equal(b[:], []byte(elf.ELFMAG))
}

func checkELF(root, rel, p string) []string {
	var problems []string
	fail := func(format string, a ...any) { problems = append(problems, rel+": "+fmt.Sprintf(format, a...)) }
	f, err := elf.Open(p)
	if err != nil {
		return []string{rel + ": " + err.Error()}
	}
	defer func() { _ = f.Close() }()
	dir := filepath.Dir(rel)
	want := topRunpath
	switch dir {
	case ".":
	case "lib":
		want = libRunpath
	default:
		fail("ELF file outside the top level and lib/")
	}
	if rp, _ := f.DynString(elf.DT_RPATH); len(rp) > 0 {
		fail("has DT_RPATH %q; use RUNPATH", strings.Join(rp, ":"))
	}
	rp, _ := f.DynString(elf.DT_RUNPATH)
	if strings.Join(rp, ":") != want {
		fail("RUNPATH %q, want %q", strings.Join(rp, ":"), want)
	}
	// Dependencies, searched like the dynamic loader with this RUNPATH.
	needed, _ := f.DynString(elf.DT_NEEDED)
	origin := filepath.Join(root, dir)
	for _, n := range needed {
		if hostLibs[n] {
			continue
		}
		found := false
		for _, d := range strings.Split(want, ":") {
			d = strings.ReplaceAll(d, "$ORIGIN", origin)
			if info, err := os.Stat(filepath.Join(d, n)); err == nil && info.Mode().IsRegular() {
				found = true
				break
			}
		}
		if !found {
			fail("needs %s, which is neither in the runtime nor a host library", n)
		}
	}
	// glibc symbol versions.
	vn, err := f.DynamicVersionNeeds()
	if err != nil {
		return problems
	}
	var newer []string
	for _, v := range vn {
		for _, need := range v.Needs {
			if tooNew(need.Dep) {
				newer = append(newer, v.Name+" "+need.Dep)
			}
		}
	}
	sort.Strings(newer)
	for _, n := range newer {
		fail("needs %s (above GLIBC_%d.%d)", n, maxGlibc[0], maxGlibc[1])
	}
	return problems
}

// tooNew reports a GLIBC_x.y version above maxGlibc, and GLIBC_PRIVATE,
// which ties a file to one build of glibc.
func tooNew(v string) bool {
	if v == "GLIBC_PRIVATE" {
		return true
	}
	rest, ok := strings.CutPrefix(v, "GLIBC_")
	if !ok {
		return false
	}
	parts := strings.Split(rest, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > maxGlibc[0] || (major == maxGlibc[0] && minor > maxGlibc[1])
}
