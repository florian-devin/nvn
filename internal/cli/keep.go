package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parse"
)

// nvn mcp keeps the process of the trace tool, with the last netlist it
// read, between two calls (REQ-CLI-042): nvn trace --keep answers requests
// on standard input, each a command line, one JSON object per line. Each
// request runs as nvn trace does, except that the netlist is not read again
// when the same options would read the same files.

// keepRequest is a command line to run.
type keepRequest struct {
	Args []string `json:"args"`
}

// keepAnswer is what the command line printed, and its exit code.
type keepAnswer struct {
	Code   int    `json:"code"`
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

// freshFile is the age under which a file may change again without a new
// modification time (file systems keep it to 1 or 2 s, some caches later).
const freshFile = 2 * time.Second

// stamp is what was found at a path; the zero stamp is nothing.
type stamp struct {
	info fs.FileInfo
	// unsure is set when a change could go unseen.
	unsure bool
}

func (s stamp) same(st fs.FileInfo) bool {
	if s.info == nil || st == nil {
		return s.info == nil && st == nil
	}
	return os.SameFile(s.info, st) && s.info.Mode() == st.Mode() && s.info.Size() == st.Size() &&
		s.info.ModTime().Equal(st.ModTime()) && changeTime(s.info) == changeTime(st)
}

// keptNetlist is the last netlist nvn trace read; nil keeps nothing.
type keptNetlist struct {
	key string
	nl  *ir.Netlist
	b   *compare.Browse
	mu  sync.Mutex // seen
	// seen are the paths looked up while reading.
	seen map[string]stamp
	// read is set when the last request read a netlist.
	read bool
	// now is time.Now (tests).
	now func() time.Time
}

// fresh reports whether a file may change again without a new date.
func (k *keptNetlist) fresh(st fs.FileInfo) bool {
	now := time.Now()
	if k.now != nil {
		now = k.now()
	}
	return now.Sub(st.ModTime()) < freshFile || now.Sub(time.Unix(0, changeTime(st))) < freshFile
}

// look returns what is at path now, nil for nothing. On NFS, os.Stat may
// answer for a minute from what this host knew, while opening a file asks
// the server, as reading the netlist again would. So files and folders are
// opened, and the folder of a missing path; opening another type, such as a
// named pipe, could block.
func look(path string) fs.FileInfo {
	st, err := os.Stat(path)
	if err != nil {
		if d, err := os.Open(filepath.Dir(path)); err == nil {
			_ = d.Close()
		}
		if st, err = os.Stat(path); err != nil {
			return nil
		}
	}
	if !st.Mode().IsRegular() && !st.IsDir() {
		return st
	}
	f, err := os.Open(path)
	if err != nil {
		return st // not readable, as when it was looked up
	}
	defer func() { _ = f.Close() }()
	if fst, err := f.Stat(); err == nil {
		return fst
	}
	return st
}

// keepKey names what the options of a netlist make nvn read.
func keepKey(po parse.Options, top string) string {
	workers := po.Pool.Workers()
	po.Pool, po.Progress, po.Seen, po.Ctx = nil, nil, nil, nil
	po.Expander.LookupEnv, po.Expander.HomeDir = nil, nil // the process environment
	lists, _ := json.Marshal([][]string{{top}, po.Entries, po.Prelude, po.IncludePaths, po.ModelLibraryGlobs,
		po.BlackboxCells, po.PinSwap, po.NMOSCells, po.PMOSCells, po.NotMOSCells, po.ParasiticNamePatterns})
	return fmt.Sprintf("%s %d %+v", lists, workers, po)
}

// get returns the netlist kept, when reading key again would give the same.
func (k *keptNetlist) get(key string) (*ir.Netlist, *compare.Browse) {
	if k == nil || k.b == nil || k.key != key {
		return nil, nil
	}
	for p, s := range k.seen {
		if s.unsure || !s.same(look(p)) {
			return nil, nil
		}
	}
	return k.nl, k.b
}

// start forgets the netlist kept and notes in po what is looked up.
func (k *keptNetlist) start(po *parse.Options) {
	if k == nil {
		return
	}
	old := k.b != nil
	k.key, k.nl, k.b, k.seen, k.read = "", nil, nil, map[string]stamp{}, true
	if old {
		debug.FreeOSMemory() // two netlists are never in memory
	}
	po.Seen = func(p string, st fs.FileInfo) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if s, ok := k.seen[p]; ok {
			s.unsure = s.unsure || !s.same(st)
			k.seen[p] = s
			return
		}
		k.seen[p] = stamp{info: st, unsure: st != nil && k.fresh(st)}
	}
}

func (k *keptNetlist) put(key string, nl *ir.Netlist, b *compare.Browse) {
	if k != nil {
		k.key, k.nl, k.b = key, nl, b
	}
}

// serveTrace implements nvn trace --keep, the process nvn mcp runs.
func serveTrace(env Env) int {
	dec, enc := json.NewDecoder(env.Stdin), json.NewEncoder(env.Stdout)
	kept := &keptNetlist{}
	limit := debug.SetMemoryLimit(-1)
	for {
		var r keepRequest
		if err := dec.Decode(&r); err != nil {
			return ExitOK // the server is gone
		}
		var out, errb bytes.Buffer
		e := env
		e.Args, e.Stdin, e.Stdout, e.Stderr, e.kept = r.Args, nil, &out, &errb, kept
		kept.read = false
		debug.SetMemoryLimit(limit) // a request may set its own
		code := Main(e)
		if err := enc.Encode(keepAnswer{Code: code, Stdout: out.String(), Stderr: errb.String()}); err != nil {
			return ExitInternal
		}
		if kept.read {
			debug.FreeOSMemory() // what reading used and the netlist does not
		}
	}
}
