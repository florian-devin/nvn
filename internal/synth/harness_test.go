package synth_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/cli"
	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/synth"
)

// A comparison is one run of nvn on generated files.
type comparison struct {
	a, b synth.Files
	args []string
	// want says what the run must report; it returns "" when it does.
	want func(*outcome) string
	// also runs nvn again on the same files when the first result is as
	// wanted: it gets a function that runs with other arguments, side B
	// first when swapped is set.
	also func(first string, again func(swapped bool, args ...string) (*outcome, string)) string
	// about describes the case: the rewrites applied, the change injected.
	about string
}

// outcome is what nvn reported.
type outcome struct {
	code   int
	stderr string
	*compare.Result
}

// differs reports a difference of the circuits, settings excluded.
func (o *outcome) differs() bool {
	s := &o.Summary
	return s.Topology != "matches" || s.Differences > 0 || s.Capacitance.Outside > 0 || s.Resistance.Outside > 0
}

// describe lists the first differences, for messages.
func (o *outcome) describe() string {
	var out []string
	for i := range o.Devices {
		d := &o.Devices[i]
		if d.Status == diff.Identical {
			continue
		}
		pa, pb := "-", "-"
		if d.A != nil {
			pa = d.A.Path
		}
		if d.B != nil {
			pb = d.B.Path
		}
		out = append(out, fmt.Sprintf("%s %s/%s %s", d.Status, pa, pb, d.Summary))
	}
	for _, n := range o.Nets {
		if n.A == "" || n.B == "" {
			out = append(out, fmt.Sprintf("net %q/%q unpaired", n.A, n.B))
		}
	}
	for _, c := range o.Capacitance {
		if c.Outside {
			out = append(out, fmt.Sprintf("capacitance %v/%v %g to %g", c.A, c.B, c.CA, c.CB))
		}
	}
	for _, n := range o.Nets {
		if n.ROutside {
			out = append(out, fmt.Sprintf("resistance %s/%s %g to %g", n.A, n.B, n.RTotalA, n.RTotalB))
		}
	}
	if len(out) > 8 {
		out = append(out[:8], fmt.Sprintf("and %d more", len(out)-8))
	}
	return fmt.Sprintf("topology %s, %d differences: %s", o.Summary.Topology, o.Summary.Differences, strings.Join(out, "; "))
}

func writeFiles(dir string, f synth.Files) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for n, d := range f.Data {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(d), 0o644); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, f.Entry), nil
}

// nvn runs the command in this process, as a user would, without any
// configuration file.
func nvn(dir string, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = cli.Main(cli.Env{Args: args, Version: "test", Stdout: &out, Stderr: &errb,
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Cwd:      dir, NoApply: true})
	return code, out.String(), errb.String()
}

// run compares the files of c in dir and checks the result: first what
// holds for every result, then what the case wants.
func (c *comparison) run(dir string) string { return c.compare(dir, true) }

// compare is run; without strict, a warning is not a failure when nvn
// reports a difference that is wanted.
func (c *comparison) compare(dir string, strict bool) (msg string) {
	defer func() {
		if p := recover(); p != nil {
			buf := make([]byte, 4096)
			msg = fmt.Sprintf("panic: %v\n%s", p, buf[:runtime.Stack(buf, false)])
		}
	}()
	pa, err := writeFiles(filepath.Join(dir, "a"), c.a)
	if err != nil {
		return "harness: " + err.Error()
	}
	pb, err := writeFiles(filepath.Join(dir, "b"), c.b)
	if err != nil {
		return "harness: " + err.Error()
	}
	run := func(swapped bool, args ...string) (*outcome, string) {
		o := &outcome{Result: &compare.Result{}}
		var stdout string
		x, y := pa, pb
		if swapped {
			x, y = pb, pa
		}
		o.code, stdout, o.stderr = nvn(dir, append(append([]string{"compare", "--json", "-", "--no-summary"}, args...), x, y)...)
		if err := json.Unmarshal([]byte(stdout), o.Result); err != nil {
			return nil, fmt.Sprintf("no-result: exit code %d, %v: %s", o.code, err, o.stderr)
		}
		return o, stdout
	}
	o, stdout := run(false, c.args...)
	if o == nil {
		return stdout
	}
	if m := invariants(o); m != "" && (strict || !o.differs()) {
		return m
	}
	if m := c.want(o); m != "" || c.also == nil {
		return m
	}
	return c.also(stdout, run)
}

// allowed are the warnings that valid generated netlists may raise.
var allowed = map[string]bool{
	"CMP-W-PARTIAL-MATCH":       true,
	"VAL-W-SUSPICIOUS-GEOMETRY": true, // a width scaled by 1000 on purpose
	"LIB-W-BIN-GAP":             true, // a bin removed or resized on purpose
	"LIB-W-BIN-OVERLAP":         true,
	"RES-W-OVERSUBSCRIBED":      true,
	"RES-W-MEMORY":              true,
}

// invariants checks what holds for any comparison of valid netlists.
// Covers: REQ-CLI-007, REQ-CMP-010
func invariants(o *outcome) string {
	for _, d := range o.Diagnostics {
		p := strings.Split(d.Code, "-")
		if len(p) > 1 && (p[1] == "W" || p[1] == "E") && !allowed[d.Code] {
			return fmt.Sprintf("diagnostic: %s on a valid netlist: %s", d.Code, d.Message)
		}
	}
	want := cli.ExitOK
	if o.differs() || o.SettingsDiffer() {
		want = cli.ExitDifferences
	}
	if o.code != want {
		return fmt.Sprintf("exit-code: %d, want %d (%s)", o.code, want, o.describe())
	}
	if o.Library != nil {
		return "" // rows of models, not of devices
	}
	// Every device of each side is in exactly one row.
	na, nb, by, bad := 0, 0, map[string]int{}, ""
	for i := range o.Devices {
		d := &o.Devices[i]
		by[d.Status]++
		if d.A != nil {
			na++
		}
		if d.B != nil {
			nb++
		}
		switch d.Status {
		case diff.AOnly:
			if d.B != nil {
				bad = "an a-only row has a B device"
			}
		case diff.BOnly:
			if d.A != nil {
				bad = "a b-only row has an A device"
			}
		default:
			if d.A == nil || d.B == nil {
				bad = d.Status + " row with one device"
			} else if (d.Status == diff.Mismatch) != (len(d.Changed) > 0) && d.Status != diff.Conn {
				bad = fmt.Sprintf("%s row with changed parameters %v", d.Status, d.Changed)
			}
		}
	}
	dc := o.Summary.Devices
	if na != dc.DevicesA || nb != dc.DevicesB {
		bad = fmt.Sprintf("rows hold %d and %d devices, the summary %d and %d", na, nb, dc.DevicesA, dc.DevicesB)
	}
	for s, n := range by {
		if dc.ByStatus[s] != n {
			bad = fmt.Sprintf("%d rows are %s, the summary says %d", n, s, dc.ByStatus[s])
		}
	}
	if bad != "" {
		return "invariant: " + bad
	}
	return ""
}

// same wants no difference of the circuits.
func same(o *outcome) string {
	if o.differs() {
		return "false-difference: " + o.describe()
	}
	return ""
}

// same0 also wants the settings to be equal, so exit code 0.
func same0(o *outcome) string {
	if m := same(o); m != "" {
		return m
	}
	if o.code != cli.ExitOK {
		return fmt.Sprintf("false-difference: exit code %d, settings differ: %+v", o.code, o.Summary.Settings)
	}
	return ""
}

// changed wants at least one difference of the circuits, whatever the
// settings.
func changed(o *outcome) string {
	if !o.differs() {
		return "false-zero: 0 differences reported between different circuits"
	}
	return ""
}

// A property derives comparisons from random netlists.
type property struct {
	name string
	// seeds is the number of netlists of a normal run.
	seeds int
	gen   func(r *rand.Rand) *synth.Netlist
	// derive makes the comparison; nil when the netlist does not fit.
	derive func(r *rand.Rand, n *synth.Netlist) *comparison
}

// Volume: NVN_SYNTH_SCALE multiplies the number of seeds (nightly runs),
// NVN_SYNTH_BASE moves the first seed, NVN_SYNTH_SEED runs one seed only
// and NVN_SYNTH_OUT keeps the files of failing cases.
func envInt(name string, def int64) int64 {
	if v, err := strconv.ParseInt(os.Getenv(name), 10, 64); err == nil {
		return v
	}
	return def
}

const maxReported = 5 // failures shown per property

// check runs a property over its seeds in parallel, and shrinks what
// fails.
func check(t *testing.T, p property) {
	t.Helper()
	first, count := envInt("NVN_SYNTH_BASE", 1), int64(p.seeds)*envInt("NVN_SYNTH_SCALE", 1)
	if testing.Short() || raceEnabled {
		// The race detector makes every run about ten times slower, and
		// another job runs the whole suite without it.
		count = max(count/30, 3)
	}
	if s := envInt("NVN_SYNTH_SEED", -1); s >= 0 {
		first, count = s, 1
	}
	root := t.TempDir()
	var next, ran, failed atomic.Int64
	next.Store(first)
	kinds := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < runtime.GOMAXPROCS(0); w++ {
		dir := filepath.Join(root, strconv.Itoa(w))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				seed := next.Add(1) - 1
				if seed >= first+count {
					return
				}
				n := p.gen(rand.New(rand.NewSource(mix(p.name, seed, 0))))
				c, msg := p.try(n, mix(p.name, seed, 1), dir)
				if c == nil {
					continue
				}
				ran.Add(1)
				if msg == "" {
					continue
				}
				kind, _, _ := strings.Cut(msg, ":")
				mu.Lock()
				kinds[kind]++
				show := kinds[kind] <= maxReported
				mu.Unlock()
				failed.Add(1)
				if show {
					p.report(t, seed, n, msg, dir)
				}
			}
		}()
	}
	wg.Wait()
	t.Logf("%s: %d comparisons from %d netlists, %d failed %v", p.name, ran.Load(), count, failed.Load(), kinds)
	if ran.Load() == 0 && count >= 100 {
		t.Errorf("%s: no netlist fits the property", p.name)
	}
}

// mix makes a seed from the property, the case and a purpose, so that
// properties do not share netlists.
func mix(name string, seed int64, purpose int) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/%d/%d", name, seed, purpose)
	return int64(h.Sum64() >> 1)
}

func (p *property) try(n *synth.Netlist, seed int64, dir string) (*comparison, string) {
	c := p.derive(rand.New(rand.NewSource(seed)), n.Clone())
	if c == nil {
		return nil, ""
	}
	_ = os.RemoveAll(dir)
	return c, c.run(dir)
}

// report shrinks a failing netlist and prints the smallest case.
func (p *property) report(t *testing.T, seed int64, n *synth.Netlist, msg, dir string) {
	kind, _, _ := strings.Cut(msg, ":")
	small, dseed := p.shrink(n, mix(p.name, seed, 1), kind, dir)
	c, m := p.try(small, dseed, dir)
	var b strings.Builder
	fmt.Fprintf(&b, "%s, seed %d (NVN_SYNTH_SEED=%d go test ./internal/synth -run '%s')\n%s\nreduced to: %s\n%s\noptions: %s\n",
		p.name, seed, seed, t.Name(), msg, c.about, m, strings.Join(c.args, " "))
	if c.a.Size()+c.b.Size() < 6000 {
		for i, f := range []synth.Files{c.a, c.b} {
			for _, name := range f.Names() {
				fmt.Fprintf(&b, "--- %c/%s\n%s", 'a'+i, name, f.Data[name])
			}
		}
	}
	if out := os.Getenv("NVN_SYNTH_OUT"); out != "" {
		d := filepath.Join(out, fmt.Sprintf("%s-%d", strings.ReplaceAll(p.name, "/", "-"), seed))
		_, errA := writeFiles(filepath.Join(d, "a"), c.a)
		_, errB := writeFiles(filepath.Join(d, "b"), c.b)
		errC := os.WriteFile(filepath.Join(d, "case.txt"), []byte(b.String()), 0o644)
		if err := errors.Join(errA, errB, errC); err != nil {
			t.Errorf("cannot keep the case: %v", err)
		}
	}
	t.Error(b.String())
}

// shrink removes definitions, devices and parameters while the property
// still fails in the same way, for some choice of the derivation.
func (p *property) shrink(n *synth.Netlist, seed int64, kind, dir string) (*synth.Netlist, int64) {
	deadline := time.Now().Add(15 * time.Second)
	fails := func(k *synth.Netlist) (int64, bool) {
		for i := int64(0); i < 12; i++ {
			s := seed
			if i > 0 {
				s = mix("shrink", seed, int(i))
			}
			if c, m := p.try(k, s, dir); c != nil && strings.HasPrefix(m, kind+":") {
				return s, true
			}
		}
		return 0, false
	}
	for again := true; again; {
		again = false
		for _, cut := range cuts(n) {
			if time.Now().After(deadline) {
				return n, seed
			}
			k := n.Clone()
			if !cut(k) {
				continue
			}
			k.Prune()
			if s, ok := fails(k); ok {
				n, seed, again = k, s, true
				break
			}
		}
	}
	return n, seed
}

// cuts lists the ways to make a netlist smaller: the biggest first.
func cuts(n *synth.Netlist) []func(*synth.Netlist) bool {
	cellAt := func(k *synth.Netlist, i int) *synth.Cell {
		var out *synth.Cell
		j := 0
		k.Walk(func(c *synth.Cell) {
			if j == i {
				out = c
			}
			j++
		})
		return out
	}
	var half, one, param []func(*synth.Netlist) bool
	i := 0
	n.Walk(func(c *synth.Cell) {
		ci := i
		i++
		dn := len(c.Devs)
		if dn > 3 {
			for _, part := range [][2]int{{0, dn / 2}, {dn / 2, dn}} {
				half = append(half, func(k *synth.Netlist) bool {
					kc := cellAt(k, ci)
					kc.Devs = append(append([]*synth.Dev{}, kc.Devs[:part[0]]...), kc.Devs[part[1]:]...)
					return true
				})
			}
		}
		for d := range c.Devs {
			if dn > 1 {
				one = append(one, func(k *synth.Netlist) bool {
					kc := cellAt(k, ci)
					kc.Devs = append(append([]*synth.Dev{}, kc.Devs[:d]...), kc.Devs[d+1:]...)
					return true
				})
			}
			for pi, q := range c.Devs[d].Params {
				if q.Name == "w" || q.Name == "l" || q.Name == "r" || q.Name == "c" {
					continue
				}
				param = append(param, func(k *synth.Netlist) bool {
					kd := cellAt(k, ci).Devs[d]
					kd.Params = append(append([]synth.Param{}, kd.Params[:pi]...), kd.Params[pi+1:]...)
					return true
				})
			}
		}
	})
	return append(append(half, one...), param...)
}
