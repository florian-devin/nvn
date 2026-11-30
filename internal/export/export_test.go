package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/parallel"
)

func TestHashInputsAndFileName(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "sram ctrl.cir")
	if err := os.WriteFile(a, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &compare.Result{Inputs: map[string]compare.SideInfo{
		"a": {Files: []compare.FileInfo{{Path: a, Entry: true}}},
		"b": {Files: []compare.FileInfo{{Path: filepath.Join(dir, "gone.dspf"), Entry: true}}},
	}}
	HashInputs(r, parallel.New(2), false)
	fa, fb := r.Inputs["a"].Files[0], r.Inputs["b"].Files[0]
	if fa.SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || fa.Modified != "" || fb.SHA256 != "" {
		t.Errorf("digests %+v %+v", fa, fb)
	}
	HashInputs(r, nil, true)
	if r.Inputs["a"].Files[0].Modified == "" {
		t.Error("no modification time with timestamps")
	}
	got := FileName(r, time.Date(2026, 11, 30, 9, 5, 0, 0, time.UTC), "html")
	if got != "nvn-sram ctrl-vs-gone-20261130-0905.html" {
		t.Errorf("FileName = %q", got)
	}
}

func TestNetsText(t *testing.T) {
	s := &compare.DeviceSide{Kind: "nmos", Nets: map[string]string{"b": "0", "d": "x", "g": "y", "s": "z", "extra": "e"}}
	if got := netsText(s); got != "d=x;g=y;s=z;b=0;extra=e" {
		t.Errorf("netsText = %q", got)
	}
	if !strings.Contains(sourceText(&compare.Result{Inputs: map[string]compare.SideInfo{"a": {Files: []compare.FileInfo{{Path: "/p/top.cir"}}}}}, "a", []string{"0:12:3", "7:1:1"}), "/p/top.cir:12") {
		t.Error("sourceText")
	}
}
