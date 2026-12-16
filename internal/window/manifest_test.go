package window

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

const sample = `nvn-window-runtime 1
# comment
version 1.4.0
arch amd64
cef 143.0.10+g1234567+chromium-143.0.7499.110
chromium 143.0.7499.110
file 3 libcef.so
file 2 locales/en-US.pak
`

// Covers: REQ-CLI-012 (manifest of the runtime)
func TestManifestRoundTrip(t *testing.T) {
	m, err := ParseManifest(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.4.0" || m.Arch != "amd64" || m.Chromium != "143.0.7499.110" || len(m.Files) != 2 {
		t.Fatalf("%+v", m)
	}
	var b strings.Builder
	if _, err := m.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	m2, err := ParseManifest(strings.NewReader(b.String()))
	if err != nil || m2.CEF != m.CEF || m2.Files[0] != m.Files[0] {
		t.Fatalf("round trip: %+v %v\n%s", m2, err, b.String())
	}
}

func TestManifestErrors(t *testing.T) {
	for name, text := range map[string]string{
		"empty":       "",
		"magic":       "nvn-window-runtime 2\n",
		"no files":    "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\n",
		"no version":  "nvn-window-runtime 1\narch amd64\ncef x\nchromium y\nfile 1 a\n",
		"twice":       "nvn-window-runtime 1\nversion 1\nversion 2\narch amd64\ncef x\nchromium y\nfile 1 a\n",
		"bad size":    "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\nfile -1 a\n",
		"escape":      "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\nfile 1 ../a\n",
		"absolute":    "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\nfile 1 /a\n",
		"unknown key": "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\nfile 1 a\nmode x\n",
		"dup file":    "nvn-window-runtime 1\nversion 1\narch amd64\ncef x\nchromium y\nfile 1 a\nfile 1 a\n",
	} {
		if _, err := ParseManifest(strings.NewReader(text)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestManifestVerify(t *testing.T) {
	m, _ := ParseManifest(strings.NewReader(sample))
	fsys := fstest.MapFS{
		"libcef.so":         {Data: []byte("abc")},
		"locales/en-US.pak": {Data: []byte("xy")},
		"MANIFEST":          {Data: []byte(sample)},
	}
	if err := m.Verify(fsys); err != nil {
		t.Fatal(err)
	}
	if extra, err := m.Extra(fsys); err != nil || len(extra) != 0 {
		t.Errorf("extra %v %v", extra, err)
	}
	fsys["libcef.so"] = &fstest.MapFile{Data: []byte("ab")}
	var inc *IncompleteError
	if err := m.Verify(fsys); !errors.As(err, &inc) || inc.File != "libcef.so" ||
		err.Error() != "window runtime is incomplete: libcef.so" {
		t.Errorf("short file: %v", err)
	}
	delete(fsys, "locales/en-US.pak")
	fsys["libcef.so"] = &fstest.MapFile{Data: []byte("abc")}
	if err := m.Verify(fsys); !errors.As(err, &inc) || inc.File != "locales/en-US.pak" {
		t.Errorf("missing file: %v", err)
	}
	fsys["locales/en-US.pak"] = &fstest.MapFile{Data: []byte("xy")}
	fsys["lib/libx.so"] = &fstest.MapFile{Data: []byte("x")}
	if extra, _ := m.Extra(fsys); len(extra) != 1 || extra[0] != "lib/libx.so" {
		t.Errorf("extra %v", extra)
	}
}
