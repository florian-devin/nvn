package policy

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// repoRoot is the module root relative to this package.
const repoRoot = "../.."

// goFiles returns every non-test Go file of the module outside vendor/ and
// testdata/, keyed by its slash-separated path relative to the module root.
func goFiles(t *testing.T) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoRoot, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel == "vendor", rel == "testdata", rel == ".git",
				strings.HasPrefix(rel, "web/node_modules"):
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		files[rel] = f
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found")
	}
	return files
}

// Covers: REQ-GEN-001, REQ-GEN-002
//
// Only the server (listening socket) and the CLI (browser launch) may use the
// network or start processes.
func TestRestrictedImports(t *testing.T) {
	restricted := map[string]bool{
		"net": true, "net/http": true, "os/exec": true,
		"net/http/httputil": true, "net/rpc": true, "net/smtp": true,
	}
	allowed := []string{"internal/server/", "internal/cli/"}
	for rel, f := range goFiles(t) {
		ok := false
		for _, p := range allowed {
			if strings.HasPrefix(rel, p) {
				ok = true
			}
		}
		if ok {
			continue
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if restricted[path] {
				t.Errorf("%s imports %q; only internal/server and internal/cli may", rel, path)
			}
		}
	}
}

// Covers: REQ-GEN-001, REQ-GEN-002
//
// Even where net and net/http are allowed, no code may open an outbound
// connection, resolve a name or create an HTTP client.
func TestNoOutboundNetworkCalls(t *testing.T) {
	forbidden := map[string]map[string]bool{
		"net": {
			"Dial": true, "DialTimeout": true, "DialTCP": true, "DialUDP": true,
			"DialIP": true, "DialUnix": true, "Dialer": true, "Resolver": true,
			"LookupHost": true, "LookupIP": true, "LookupAddr": true, "LookupCNAME": true,
			"LookupMX": true, "LookupNS": true, "LookupTXT": true, "LookupSRV": true,
			"LookupPort": true, "DefaultResolver": true,
		},
		"http": {
			"Get": true, "Head": true, "Post": true, "PostForm": true,
			"Client": true, "DefaultClient": true, "Transport": true,
			"DefaultTransport": true, "NewRequest": true, "NewRequestWithContext": true,
		},
	}
	fset := token.NewFileSet()
	for rel := range goFiles(t) {
		f, err := parser.ParseFile(fset, filepath.Join(repoRoot, rel), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{} // local name -> package path base
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			local := filepath.Base(path)
			if imp.Name != nil {
				local = imp.Name.Name
			}
			if path == "net" || path == "net/http" {
				names[local] = filepath.Base(path)
			}
		}
		if len(names) == 0 {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if pkg, ok := names[id.Name]; ok && forbidden[pkg][sel.Sel.Name] {
				t.Errorf("%s: %s uses %s.%s (outbound network)", rel,
					fset.Position(sel.Pos()), pkg, sel.Sel.Name)
			}
			return true
		})
	}
}
