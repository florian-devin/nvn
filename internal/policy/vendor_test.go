package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Covers: REQ-GEN-006
//
// The backend must build without network access: as soon as go.mod requires
// a module, its source must be vendored.
func TestDependenciesVendored(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	var required []string
	inBlock := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "require ("):
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "" && !strings.HasPrefix(line, "//"):
			required = append(required, strings.Fields(line)[0])
		case strings.HasPrefix(line, "require "):
			required = append(required, strings.Fields(line)[1])
		}
	}
	if len(required) == 0 {
		return
	}
	modules, err := os.ReadFile(filepath.Join(repoRoot, "vendor", "modules.txt"))
	if err != nil {
		t.Fatalf("go.mod requires %v but vendor/modules.txt is missing: run go mod vendor", required)
	}
	for _, m := range required {
		if !strings.Contains(string(modules), "# "+m+" ") {
			t.Errorf("%s is required but not vendored: run go mod vendor", m)
		}
	}
}
