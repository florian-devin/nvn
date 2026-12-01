package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The man page and the completions list every option of the help.
func TestManPageAndCompletionsListEveryOption(t *testing.T) {
	man := ManPage("1.0.0", "2026-12-01")
	if !strings.HasPrefix(man, ".TH NVN 1") {
		t.Fatalf("man page header: %q", man[:40])
	}
	bash, err := Completion("bash")
	if err != nil {
		t.Fatal(err)
	}
	tcsh, _ := Completion("tcsh")
	zsh, _ := Completion("zsh")
	if !strings.HasPrefix(zsh, "#compdef nvn") || !strings.Contains(zsh, "bashcompinit") {
		t.Error("zsh script")
	}
	for _, o := range visible() {
		if o.long != "" && !strings.Contains(man, `\fB\-\-`+roff(o.long)+`\fR`) {
			t.Errorf("--%s is not in the man page", o.long)
		}
		for _, s := range spellings(o) {
			if !strings.Contains(bash, s) {
				t.Errorf("%s is not in the bash completion", s)
			}
		}
		if o.long != "" && !strings.Contains(tcsh, " "+o.long) && !strings.Contains(tcsh, "("+o.long) {
			t.Errorf("--%s is not in the tcsh completion", o.long)
		}
	}
	for _, o := range optionTable {
		if o.hidden && o.long != "" && strings.Contains(man, roff(o.long)) {
			t.Errorf("hidden option --%s is in the man page", o.long)
		}
	}
	// A netlist path is completed as the first argument (no list of
	// sub-commands only).
	if strings.Contains(tcsh, "'p/1/") || !strings.Contains(tcsh, "'n/*/f/'") {
		t.Error("tcsh: the first argument must complete paths")
	}
	if !strings.Contains(man, "XDG_STATE_HOME") {
		t.Error("man page: XDG_STATE_HOME is missing")
	}
	if _, err := Completion("fish"); err == nil {
		t.Error("unknown shell accepted")
	}
	// The bash script is valid bash.
	if sh, err := exec.LookPath("bash"); err == nil {
		p := filepath.Join(t.TempDir(), "nvn.bash")
		_ = os.WriteFile(p, []byte(bash), 0o644)
		if out, err := exec.Command(sh, "-n", p).CombinedOutput(); err != nil {
			t.Errorf("bash -n: %v\n%s", err, out)
		}
	}
}
