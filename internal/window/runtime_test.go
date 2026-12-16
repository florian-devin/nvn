package window

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeRuntime(t *testing.T, dir, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"libcef.so": "abc", "locales/en-US.pak": "de"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := strings.Replace(sample, "version 1.4.0", "version "+version, 1)
	if err := os.WriteFile(filepath.Join(dir, "MANIFEST"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Covers: REQ-CLI-012 (runtime lookup)
func TestFind(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "nvn", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "nvn")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Find("", exe); err == nil || err.Error() != NoRuntime {
		t.Fatalf("no runtime: %v", err)
	}

	// <dir>/nvn-runtime/
	side := filepath.Join(bin, "nvn-runtime")
	writeRuntime(t, side, "1.4.0")
	if got, err := Find("", exe); err != nil || got != side {
		t.Fatalf("nvn-runtime: %q %v", got, err)
	}
	// <dir>/../libexec/nvn/ comes first.
	libexec := filepath.Join(root, "nvn", "libexec", "nvn")
	writeRuntime(t, libexec, "1.4.0")
	if got, err := Find("", exe); err != nil || got != libexec {
		t.Fatalf("libexec: %q %v", got, err)
	}
	// A link to nvn from a directory in PATH finds the same runtime.
	link := filepath.Join(root, "link")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if got, err := Find("", link); err != nil || got != libexec {
		t.Fatalf("link: %q %v", got, err)
	}
	// NVN_RUNTIME wins, and is the only place looked at when set.
	other := filepath.Join(root, "other")
	writeRuntime(t, other, "1.4.0")
	if got, err := Find(other, exe); err != nil || got != other {
		t.Fatalf("NVN_RUNTIME: %q %v", got, err)
	}
	if _, err := Find(filepath.Join(root, "missing"), exe); err == nil || !strings.Contains(err.Error(), "NVN_RUNTIME") {
		t.Fatalf("missing NVN_RUNTIME: %v", err)
	}
}

// Covers: REQ-CLI-012 (version and completeness)
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	writeRuntime(t, dir, "1.4.0")
	if m, err := Check(dir, "1.4.0"); err != nil || m.Chromium == "" {
		t.Fatalf("ok: %v", err)
	}
	if _, err := Check(dir, "1.4.1"); err == nil || err.Error() != "window runtime 1.4.0 does not match nvn 1.4.1" {
		t.Fatalf("version: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "locales", "en-US.pak")); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(dir, "1.4.0"); err == nil || err.Error() != "window runtime is incomplete: locales/en-US.pak" {
		t.Fatalf("incomplete: %v", err)
	}
}

func TestParseMode(t *testing.T) {
	for _, s := range []string{"auto", "always", "never", " never "} {
		if _, err := ParseMode(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "yes", "Always"} {
		if _, err := ParseMode(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

// Covers: REQ-CLI-023
func TestEnv(t *testing.T) {
	base := []string{
		"HOME=/home/u", "PATH=/usr/bin", "DISPLAY=:1", "LANG=en_US.UTF-8", "LC_ALL=C",
		"TZ=Europe/Paris", "XDG_RUNTIME_DIR=/run/user/1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/x",
		"NVN_WINDOW_GPU=1", "LD_PRELOAD=/evil.so", "XDG_CONFIG_HOME=/home/u/.config",
		"SSH_AUTH_SOCK=/tmp/agent",
	}
	for _, c := range []struct {
		name   string
		env    []string
		exists bool
		want   string // XAUTHORITY, "" for none
	}{
		{"set", append(slices.Clone(base), "XAUTHORITY=/tmp/xauth"), false, "/tmp/xauth"},
		{"unset, file", base, true, "/home/u/.Xauthority"},
		{"unset, no file", base, false, ""},
	} {
		priv := t.TempDir()
		got, err := Env(c.env, priv, "/rt", func(string) bool { return c.exists })
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, kv := range got {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		want := map[string]string{
			"HOME": filepath.Join(priv, "home"), "XDG_CONFIG_HOME": filepath.Join(priv, "config"),
			"XDG_CACHE_HOME": filepath.Join(priv, "cache"), "XDG_DATA_HOME": filepath.Join(priv, "data"),
			"TMPDIR": filepath.Join(priv, "tmp"), "DISPLAY": ":1", "LANG": "en_US.UTF-8", "LC_ALL": "C",
			"TZ": "Europe/Paris", "XDG_RUNTIME_DIR": "/run/user/1", "NVN_WINDOW_GPU": "1",
			"GIO_MODULE_DIR": "/rt/gio-modules", "GSETTINGS_BACKEND": "memory",
			"FONTCONFIG_FILE": "/rt/fonts/fonts.conf",
		}
		if c.want != "" {
			want["XAUTHORITY"] = c.want
		}
		if len(m) != len(want) {
			t.Errorf("%s: %v", c.name, got)
		}
		for k, v := range want {
			if m[k] != v {
				t.Errorf("%s: %s=%q, want %q", c.name, k, m[k], v)
			}
		}
		for _, d := range []string{"home", "config", "cache", "data", "tmp"} {
			if fi, err := os.Stat(filepath.Join(priv, d)); err != nil || !fi.IsDir() {
				t.Errorf("%s: %s not created", c.name, d)
			}
		}
	}
}
