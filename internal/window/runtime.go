package window

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Mode is the window mode of REQ-CLI-011.
type Mode string

// Window modes.
const (
	Auto   Mode = "auto"
	Always Mode = "always"
	Never  Mode = "never"
)

// ParseMode reads NVN_WINDOW or the config key window.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(strings.TrimSpace(s)); m {
	case Auto, Always, Never:
		return m, nil
	}
	return "", fmt.Errorf("expected auto, always or never, not %q", s)
}

// DefaultTimeout is the start-up timeout of the window (REQ-CLI-012).
const DefaultTimeout = 15 * time.Second

// Unavailable is a failed availability check: the reason shown to the
// user (specs/cli/embedded-window.md#availability).
type Unavailable struct{ Reason string }

func (u *Unavailable) Error() string { return u.Reason }

// NoRuntime is the reason when no runtime is found.
const NoRuntime = "no window runtime next to nvn (install the full nvn archive, or set NVN_RUNTIME)"

// Helper is the executable of the helper inside a runtime directory.
const Helper = "nvn-window"

// Find looks the runtime up, in this order: NVN_RUNTIME (runtimeEnv), then
// <dir>/../libexec/nvn/ and <dir>/nvn-runtime/, where <dir> is the
// directory of the nvn executable with symbolic links resolved. A
// directory is a runtime when it holds a MANIFEST.
func Find(runtimeEnv, nvnExe string) (string, error) {
	var candidates []string
	if runtimeEnv != "" {
		candidates = append(candidates, runtimeEnv)
	} else if nvnExe != "" {
		exe, err := filepath.EvalSymlinks(nvnExe)
		if err != nil {
			exe = nvnExe
		}
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "..", "libexec", "nvn"), filepath.Join(dir, "nvn-runtime"))
	}
	for _, c := range candidates {
		if fi, err := os.Stat(filepath.Join(c, "MANIFEST")); err == nil && fi.Mode().IsRegular() {
			abs, err := filepath.Abs(c)
			if err != nil {
				return "", err
			}
			return filepath.Clean(abs), nil
		}
	}
	if runtimeEnv != "" {
		return "", &Unavailable{Reason: "no window runtime in NVN_RUNTIME=" + runtimeEnv}
	}
	return "", &Unavailable{Reason: NoRuntime}
}

// Check reads the runtime's MANIFEST, checks its version against nvn's
// and that every file it lists is present with its size.
func Check(dir, version string) (*Manifest, error) {
	f, err := os.Open(filepath.Join(dir, "MANIFEST"))
	if err != nil {
		return nil, &Unavailable{Reason: "window runtime is incomplete: MANIFEST"}
	}
	m, err := ParseManifest(f)
	f.Close()
	if err != nil {
		return nil, &Unavailable{Reason: "window runtime is incomplete: " + err.Error()}
	}
	if m.Version != version {
		return nil, &Unavailable{Reason: fmt.Sprintf("window runtime %s does not match nvn %s", m.Version, version)}
	}
	if err := m.Verify(os.DirFS(dir)); err != nil {
		var inc *IncompleteError
		if errors.As(err, &inc) {
			return nil, &Unavailable{Reason: inc.Error()}
		}
		return nil, &Unavailable{Reason: "window runtime is incomplete: " + err.Error()}
	}
	return m, nil
}

// Env is the private environment of the helper (REQ-CLI-023): HOME,
// XDG_CONFIG_HOME, XDG_CACHE_HOME, XDG_DATA_HOME and TMPDIR in the private
// temporary directory priv (which it creates), the display, locale and
// time zone variables kept, XAUTHORITY kept or set to the user's
// ~/.Xauthority, the runtime's GIO, GSettings and fontconfig settings,
// NVN_WINDOW_GPU and NVN_WINDOW_DEVTOOLS kept; every other variable,
// DBUS_SESSION_BUS_ADDRESS included, dropped. environ is os.Environ() in
// production; exists reports whether a file exists.
func Env(environ []string, priv, runtimeDir string, exists func(string) bool) ([]string, error) {
	get := map[string]string{}
	var keys []string
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, dup := get[k]; !dup {
			keys = append(keys, k)
		}
		get[k] = v
	}
	sub := map[string]string{
		"HOME":            "home",
		"XDG_CONFIG_HOME": "config",
		"XDG_CACHE_HOME":  "cache",
		"XDG_DATA_HOME":   "data",
		"TMPDIR":          "tmp",
	}
	out := map[string]string{}
	for k, d := range sub {
		p := filepath.Join(priv, d)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
		out[k] = p
	}
	for _, k := range keys {
		switch {
		case k == "DISPLAY", k == "WAYLAND_DISPLAY", k == "XDG_RUNTIME_DIR", k == "LANG", k == "TZ",
			k == "XAUTHORITY", k == "NVN_WINDOW_GPU", k == "NVN_WINDOW_DEVTOOLS",
			strings.HasPrefix(k, "LC_"):
			out[k] = get[k]
		}
	}
	if _, ok := out["XAUTHORITY"]; !ok {
		if home := get["HOME"]; home != "" {
			if xa := filepath.Join(home, ".Xauthority"); exists(xa) {
				out["XAUTHORITY"] = xa
			}
		}
	}
	out["GIO_MODULE_DIR"] = filepath.Join(runtimeDir, "gio-modules")
	out["GSETTINGS_BACKEND"] = "memory"
	out["FONTCONFIG_FILE"] = filepath.Join(runtimeDir, "fonts", "fonts.conf")

	env := make([]string, 0, len(out))
	for k, v := range out {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	return env, nil
}
