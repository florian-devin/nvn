package compare_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
)

// groupRows counts the device and net rows that have a group.
func groupRows(r *compare.Result) (devs, nets int) {
	for _, d := range r.Devices {
		if d.Group > 0 {
			devs++
		}
	}
	for _, n := range r.Nets {
		if n.Group > 0 {
			nets++
		}
	}
	return devs, nets
}

// Covers: REQ-CMP-058
//
// Any device of a group can be paired with any other one of the group: the
// number of differences stays the same.
func TestGroupMembersCanBeExchanged(t *testing.T) {
	for _, family := range []string{"slices", "rings", "sram"} {
		c := repetitive(family, 200)
		a, b := c.text(), c.mutate("remove", 1, 3).renamed(4)
		opts := []string{"net_names=auto", "ignore_instance_names=true", "merge_parallel_mos=false"}
		r := run(t, a, b, 2, opts...)
		if r.Summary.Interchangeable.Devices == 0 {
			if family != "sram" { // its word lines are a chain between two ports
				t.Errorf("%s: no group", family)
			}
			continue
		}
		tried := 0
		first := map[int32]*compare.DeviceRow{}
		for i := range r.Devices {
			d := &r.Devices[i]
			if d.Group == 0 || d.A == nil || d.B == nil {
				continue
			}
			f := first[d.Group]
			if f == nil {
				first[d.Group] = d
				continue
			}
			if tried++; tried > 12 {
				break
			}
			x := run(t, a, b, 2, append(opts, "device_map="+f.A.Path+"="+d.B.Path)...)
			if x.Summary.Differences != r.Summary.Differences {
				t.Errorf("%s: %s with %s gives %d differences instead of %d", family, f.A.Path, d.B.Path, x.Summary.Differences, r.Summary.Differences)
			}
		}
		if tried == 0 {
			t.Errorf("%s: nothing exchanged", family)
		}
	}
}

// Covers: REQ-CMP-058
func TestGroupsPerCellAndWorkers(t *testing.T) {
	cell := func(a, b, c string) string {
		return ".subckt slice in out vss\nM1 out in " + a + " vss nch w=1u l=1u\nM2 " + a + " in vss vss nch w=1u l=1u\n" +
			"M3 out in " + b + " vss nch w=1u l=1u\nM4 " + b + " in vss vss nch w=1u l=1u\n.ends\n" +
			".subckt pair in out vss\nM1 out in " + c + " vss nch w=1u l=1u\nM2 " + c + " in vss vss nch w=2u l=1u\n.ends\n" +
			".subckt top a b c vss\nX1 a b vss slice\nX2 b c vss pair\nX3 c a vss slice\n.ends\n"
	}
	a, b := header+cell("x", "y", "z"), header+cell("p", "q", "r")
	opts := []string{"hierarchy=per_subckt", "ignore_instance_names=true", "merge_parallel_mos=false"}
	r := run(t, a, b, 1, opts...)
	if g := r.Summary.Interchangeable; len(differences(r)) > 0 || g != (compare.GroupCounts{Groups: 0}) {
		// The instance names of the cells are equal: they decide.
		t.Errorf("equal names: %v, %v", g, differences(r))
	}
	b = strings.NewReplacer("M1 ", "MA ", "M2 ", "MB ", "M3 ", "MC ", "M4 ", "MD ").Replace(b)
	r = run(t, a, b, 1, opts...)
	if g := r.Summary.Interchangeable; g != (compare.GroupCounts{Groups: 3, Devices: 4, Nets: 2}) || !hasDiag(r, "CMP-I-INTERCHANGEABLE") {
		t.Errorf("groups %+v", g)
	}
	for _, d := range r.Devices {
		if in := d.A != nil && strings.HasPrefix(d.A.Path, "slice."); in != (d.Group > 0) || in != strings.Contains(d.Explanation, "Interchangeable with 1 other device (group") {
			t.Errorf("%+v: group %d, %q", d.A, d.Group, d.Explanation)
		}
	}
	devs, nets := groupRows(r)
	if g := r.Summary.Interchangeable; devs != g.Devices || nets != g.Nets {
		t.Errorf("%d devices and %d nets have a group, the summary says %+v", devs, nets, g)
	}
	// The same document whatever the number of workers.
	c := repetitive("slices", 600)
	var docs [2]string
	for i, w := range []int{1, 4} {
		x := run(t, c.text(), c.renamed(9), w, "net_names=auto", "ignore_instance_names=true")
		x.Inputs = nil // temporary paths
		j, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		docs[i] = string(j)
	}
	if docs[0] != docs[1] {
		t.Error("the groups depend on the number of workers")
	}
}
