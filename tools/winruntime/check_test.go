package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTooNew(t *testing.T) {
	for v, want := range map[string]bool{
		"GLIBC_2.2.5": false, "GLIBC_2.17": false, "GLIBC_2.28": false, "GLIBC_2.29": true,
		"GLIBC_2.34": true, "GLIBC_3.0": true, "GLIBC_PRIVATE": true, "GLIBCXX_3.4.30": false, "NSS_3.2": false,
	} {
		if got := tooNew(v); got != want {
			t.Errorf("tooNew(%s) = %v", v, got)
		}
	}
}

// fakeRuntime writes every required file, with text content.
func fakeRuntime(t *testing.T) string {
	dir := t.TempDir()
	for _, p := range append(append([]string{}, required...), requiredAnywhere...) {
		write(t, dir, p, "x")
	}
	if err := os.MkdirAll(filepath.Join(dir, "gio-modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, dir, p, content string) {
	t.Helper()
	full := filepath.Join(dir, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func manifest(t *testing.T, dir string) {
	t.Helper()
	if err := manifestCmd([]string{"-dir", dir, "-version", "1.4.0", "-arch", "amd64", "-cef", "c", "-chromium", "143"}); err != nil {
		t.Fatal(err)
	}
}

// Covers: REQ-CLI-013, REQ-CLI-014 (runtime check)
func TestCheck(t *testing.T) {
	dir := fakeRuntime(t)
	manifest(t, dir)
	if p, err := check(checkOptions{dir: dir, version: "1.4.0", arch: "amd64"}); err != nil || len(p) != 0 {
		t.Fatalf("clean runtime: %v %v", p, err)
	}
	if p, _ := check(checkOptions{dir: dir, version: "1.5.0", helpers: true}); !has(p, "MANIFEST version 1.4.0") || !has(p, "nvn-window: missing") {
		t.Errorf("version and helpers: %v", p)
	}
	write(t, dir, "chrome-sandbox", "x")
	write(t, dir, "lib/libfreebl3.so", "longer")
	if p, _ := check(checkOptions{dir: dir}); !has(p, "chrome-sandbox: not listed") || !has(p, "chrome-sandbox: must not") ||
		!has(p, "incomplete: lib/libfreebl3.so") {
		t.Errorf("sandbox and size: %v", p)
	}
	// A real ELF file without RUNPATH and with host-only dependencies.
	dir = fakeRuntime(t)
	exe, err := os.ReadFile("/bin/true")
	if err != nil {
		t.Skip("no /bin/true")
	}
	write(t, dir, "nvn-window", string(exe))
	manifest(t, dir)
	if p, _ := check(checkOptions{dir: dir}); !has(p, `nvn-window: RUNPATH "", want "$ORIGIN:$ORIGIN/lib"`) {
		t.Errorf("ELF: %v", p)
	}
}

func has(problems []string, s string) bool {
	for _, p := range problems {
		if strings.Contains(p, s) {
			return true
		}
	}
	return false
}
