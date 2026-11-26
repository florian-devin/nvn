package include

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Covers: REQ-INC-003
func TestExpand(t *testing.T) {
	x := Expander{
		LookupEnv: func(k string) (string, bool) {
			v, ok := map[string]string{"PDK": "/pdk", "V_1": "x"}[k]
			return v, ok
		},
		HomeDir: func(u string) (string, error) {
			if u == "" {
				return "/home/me", nil
			}
			if u == "bob" {
				return "/home/bob", nil
			}
			return "", errors.New("no user")
		},
	}
	cases := map[string]string{
		"$PDK/models.lib":   "/pdk/models.lib",
		"${PDK}/m/$V_1.inc": "/pdk/m/x.inc",
		"~/lib.sp":          "/home/me/lib.sp",
		"~bob/lib.sp":       "/home/bob/lib.sp",
		"~":                 "/home/me",
		"a$/b":              "a$/b",
		"plain/rel.inc":     "plain/rel.inc",
		"${PDK}${V_1}":      "/pdkx",
	}
	for in, want := range cases {
		got, err := x.Expand(in)
		if err != nil || got != want {
			t.Errorf("Expand(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	var u *UndefinedEnvError
	if _, err := x.Expand("$NOPE/x"); !errors.As(err, &u) || u.Name != "NOPE" {
		t.Errorf("undefined: %v", err)
	}
	if _, err := x.Expand("http://example.com/x.lib"); !errors.Is(err, ErrURL) {
		t.Errorf("URL: %v", err)
	}
	if _, err := x.Expand("~nobody/x"); err == nil {
		t.Error("unknown user accepted")
	}
}

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("* x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Covers: REQ-INC-004, REQ-INC-005
func TestResolveOrder(t *testing.T) {
	root := t.TempDir()
	inc, entry, cwd, search, user := filepath.Join(root, "inc"), filepath.Join(root, "entry"),
		filepath.Join(root, "cwd"), filepath.Join(root, "search"), filepath.Join(root, "user")
	ctx := Context{IncludingDir: inc, EntryDir: entry, Cwd: cwd, NetlistPaths: []string{search}, UserPaths: []string{user}}

	write(t, filepath.Join(user, "a.inc"))
	check := func(want, rule string, others int) {
		t.Helper()
		r, err := ctx.Resolve("a.inc")
		if err != nil || r.Path != want || r.Rule != rule || len(r.Others) != others {
			t.Errorf("Resolve = %+v, %v; want %s by %s with %d others", r, err, want, rule, others)
		}
	}
	check(filepath.Join(user, "a.inc"), RuleUser, 0)
	write(t, filepath.Join(search, "a.inc"))
	check(filepath.Join(search, "a.inc"), RuleNetlist, 1)
	write(t, filepath.Join(cwd, "a.inc"))
	check(filepath.Join(cwd, "a.inc"), RuleCwd, 2)
	write(t, filepath.Join(entry, "a.inc"))
	check(filepath.Join(entry, "a.inc"), RuleEntry, 3)
	write(t, filepath.Join(inc, "a.inc"))
	check(filepath.Join(inc, "a.inc"), RuleIncluding, 4)

	// The same file reached twice is not ambiguous.
	same := Context{IncludingDir: inc, EntryDir: inc}
	if r, err := same.Resolve("a.inc"); err != nil || len(r.Others) != 0 {
		t.Errorf("same dir: %+v %v", r, err)
	}
	// Absolute paths are used as they are.
	abs := filepath.Join(user, "a.inc")
	if r, err := ctx.Resolve(abs); err != nil || r.Path != abs || r.Rule != RuleAbsolute {
		t.Errorf("absolute: %+v %v", r, err)
	}
	if _, err := ctx.Resolve("missing.inc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestResolveNotRegular(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo:", err)
	}
	var nr *NotRegularError
	if _, err := (Context{IncludingDir: dir}).Resolve("pipe"); !errors.As(err, &nr) {
		t.Errorf("fifo: %v", err)
	}
	if _, err := (Context{IncludingDir: filepath.Dir(dir)}).Resolve(filepath.Base(dir)); !errors.As(err, &nr) {
		t.Errorf("directory: %v", err)
	}
}

func TestUnquote(t *testing.T) {
	for in, want := range map[string]string{`'a b'`: "a b", `"x"`: "x", "y": "y", `'z"`: `'z"`, `'`: `'`} {
		if got := Unquote(in); got != want {
			t.Errorf("Unquote(%s) = %s", in, got)
		}
	}
}
