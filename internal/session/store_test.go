package session

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/compare/diff"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/resources"
)

// syntheticRows builds n device rows: blocks of transistors and
// capacitors under XI<k>, with a few differences of every status.
func syntheticRows(n int) []compare.DeviceRow {
	rows := make([]compare.DeviceRow, n)
	statuses := []string{"identical", "identical", "identical", "identical", "identical", "identical", "mismatch", "conn", "a-only", "b-only"}
	for i := range rows {
		st := statuses[i%len(statuses)]
		kind := ir.KindNMOS
		if i%3 == 1 {
			kind = ir.KindPMOS
		} else if i%7 == 2 {
			kind = ir.KindCap
		}
		path := "XI" + strconv.Itoa(i%64) + ".M" + strconv.Itoa(i)
		w := 1e-6 + float64(i%13)*1e-7
		side := func() *compare.DeviceSide {
			return &compare.DeviceSide{Path: path, Model: "nch_" + strconv.Itoa(i%8), Kind: kind,
				Nets:   map[string]string{"d": "n" + strconv.Itoa(i), "g": "WL" + strconv.Itoa(i%512), "s": "VSS", "b": "VSS"},
				Source: []string{"0:" + strconv.Itoa(i+1) + ":1"}}
		}
		r := compare.DeviceRow{ID: i, UnderlyingStatus: st, Kind: kind}
		r.Status = st
		if st != "b-only" {
			r.A = side()
		}
		if st != "a-only" {
			r.B = side()
		}
		wb := w
		if st == "mismatch" {
			wb = w * 1.07
			r.Changed, r.DeltaMax = []string{"w"}, 0.07
		}
		d := (wb - w) / w
		r.Params = []diff.Param{{Name: "w", A: w, B: wb, Equal: st != "mismatch", Delta: &d}, {Name: "l", A: 4e-8, B: 4e-8, Equal: true}}
		rows[i] = r
	}
	return rows
}

func TestStoreListing(t *testing.T) {
	st := newStore(syntheticRows(1000), parallel.New(3), false, nil, nil)
	cases := []struct {
		q     string
		total int
	}{
		{"", 400},
		{"status:identical", 600},
		{"status:mismatch type:nmos", 0},
		{"status:mismatch,conn path:XI1.*", 0},
		{"status:mismatch delta.w>5%", 100},
		{"status:a-only,b-only -has:w", 0},
		{"pin.g:WL1", 0},
		{"w>1.5u", 0},
	}
	for _, c := range cases {
		n, perr := query.Parse(c.q)
		if perr != nil {
			t.Fatal(perr)
		}
		l, err := st.list(n, "status", false, 0, 50, FacetNames)
		if err != nil {
			t.Fatalf("%s: %v", c.q, err)
		}
		// Check against a direct evaluation over every row.
		p, _ := query.Compile(n, st.schema, st, query.Options{})
		want := 0
		for i := range st.rows {
			if p(i) && (query.HasField(n, func(f string) bool { return f == "status" }) || defaultStatuses[st.rows[i].status]) {
				want++
			}
		}
		if l.total != want {
			t.Errorf("%q: total %d, want %d", c.q, l.total, want)
		}
		if c.total > 0 && l.total != c.total {
			t.Errorf("%q: total %d, want %d", c.q, l.total, c.total)
		}
		if len(l.rows) != min(50, l.total) {
			t.Errorf("%q: page of %d rows", c.q, len(l.rows))
		}
	}
	// Default order: status rank, then delta descending, then ID.
	l, _ := st.list(nil, "status", false, 0, 1000, nil)
	for i := 1; i < len(l.rows); i++ {
		a, b := st.rows[l.rows[i-1]], st.rows[l.rows[i]]
		if a.status > b.status || a.status == b.status && a.delta < b.delta {
			t.Fatalf("rows %d and %d out of order", l.rows[i-1], l.rows[i])
		}
	}
	// Results do not depend on the number of workers.
	st1 := newStore(syntheticRows(1000), parallel.New(1), false, nil, nil)
	n, _ := query.Parse("type:pmos XI3")
	x, _ := st.list(n, "instance", true, 10, 20, FacetNames)
	y, _ := st1.list(n, "instance", true, 10, 20, FacetNames)
	if fmt.Sprint(x) != fmt.Sprint(y) {
		t.Errorf("listing depends on the workers:\n%v\n%v", x, y)
	}
}

// Covers: REQ-GEN-023
// Filtering, sorting and paging a 1 M-row result with facet counts takes
// at most 300 ms on the reference host; here the budget is scaled by
// NVN_STORE_BUDGET_MS (default 1500 ms, for shared CI runners).
func TestStoreMillionRows(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("1 M rows: not with -short or the race detector")
	}
	workers := resources.Detect(resources.SystemHost(), resources.Options{}).CPU.Workers
	st := newStore(syntheticRows(1_000_000), parallel.New(workers), false, nil, nil)
	budget := 1500 * time.Millisecond
	if v := os.Getenv("NVN_STORE_BUDGET_MS"); v != "" {
		ms, _ := strconv.Atoi(v)
		budget = time.Duration(ms) * time.Millisecond
	}
	for _, q := range []string{"", "type:nmos w>1.2u -path:XI1*", "status:mismatch delta>5% WL1"} {
		n, _ := query.Parse(q)
		for _, sortKey := range []string{"status", "instance"} {
			start := time.Now()
			l, err := st.list(n, sortKey, true, 500, 100, FacetNames)
			el := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%-32q sort %-8s %d rows in %v (%d workers)", q, sortKey, l.total, el, workers)
			if el > budget {
				t.Errorf("%q: %v > %v", q, el, budget)
			}
		}
	}
}

func BenchmarkStoreList(b *testing.B) {
	st := newStore(syntheticRows(1_000_000), parallel.New(4), false, nil, nil)
	n, _ := query.Parse("type:nmos w>1.2u -path:XI1*")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.list(n, "status", false, 0, 100, FacetNames); err != nil {
			b.Fatal(err)
		}
	}
}
