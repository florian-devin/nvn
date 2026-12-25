package reduce

import (
	"sort"
	"strconv"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// stackFree are the parameters a series MOS stack merge sums or
// recomputes; every other parameter must be equal (REQ-CMP-034).
var stackFree = map[string]bool{"l": true, "ad": true, "as": true, "pd": true, "ps": true}

func stackSkip(name string) bool { return stackFree[name] || isLayout(name) }

// stackKey is the key of a MOS device that may be part of a stack: kind,
// model and the nets of every pin but d and s, which must be present
// once each. The placeholder bulk nets of 3-terminal devices
// (REQ-PAR-034) all compare equal.
func stackKey(d *elab.Design, dev *elab.Device) (string, bool) {
	var nd, ns int
	var g, b, e string
	for _, p := range dev.Pins {
		switch p.Role {
		case "d":
			nd++
		case "s":
			ns++
		case "g":
			g = strconv.Itoa(int(p.Net))
		case "b":
			b = strconv.Itoa(int(p.Net))
			if p.Net >= 0 && d.Nets[p.Net].Placeholder {
				b = "-"
			}
		default:
			e += p.Role + "=" + strconv.Itoa(int(p.Net)) + ";"
		}
	}
	if nd != 1 || ns != 1 {
		return "", false
	}
	return string(dev.Kind) + "\x00" + dev.ModelKey + "\x00" + g + "\x00" + b + "\x00" + e, true
}

// pinNet returns the net of the pin with the role.
func pinNet(dev *elab.Device, role string) elab.NetID {
	for _, p := range dev.Pins {
		if p.Role == role {
			return p.Net
		}
	}
	return -1
}

func setPin(dev *elab.Device, role string, n elab.NetID) {
	for i := range dev.Pins {
		if dev.Pins[i].Role == role {
			dev.Pins[i].Net = n
		}
	}
}

// setValue sets a parameter value, keeping the list sorted.
func setValue(dev *elab.Device, name string, v ir.Value) {
	ps := dev.Params
	i := sort.Search(len(ps), func(i int) bool { return ps[i].Name >= name })
	if i < len(ps) && ps[i].Name == name {
		ps[i].Value = v
		return
	}
	dev.Params = append(ps, elab.Param{})
	copy(dev.Params[i+1:], dev.Params[i:])
	dev.Params[i] = elab.Param{Name: name, Value: v}
}

type pinUse struct {
	dev  int
	role string
}

// mergeStacks merges chains of series MOS devices joined by stack nets
// (specs/comparison/reduction.md#8-merge-series-mos-stacks) and returns
// the number of devices removed.
func mergeStacks(d *elab.Design, o Options) int {
	keys := make([]string, len(d.Devices))
	okk := make([]bool, len(d.Devices))
	shards := parallel.Shards(len(d.Devices), 4096)
	o.Pool.For(len(shards), func(si int) {
		for i := shards[si][0]; i < shards[si][1]; i++ {
			dev := &d.Devices[i]
			if classify.IsMOS(dev.Kind) && !dev.Parasitic {
				keys[i], okk[i] = stackKey(d, dev)
			}
		}
	})
	uses := make([][]pinUse, len(d.Nets))
	for i := range d.Devices {
		for _, p := range d.Devices[i].Pins {
			if p.Net >= 0 && len(uses[p.Net]) < 3 {
				uses[p.Net] = append(uses[p.Net], pinUse{i, p.Role})
			}
		}
	}
	parent := make([]int, len(d.Devices))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	sd := func(r string) bool { return r == "d" || r == "s" }
	stackNet := make([]bool, len(d.Nets))
	joined := false
	for id, u := range uses {
		nt := &d.Nets[id]
		if len(u) != 2 || nt.Port || nt.Global || nt.Ground {
			continue
		}
		a, b := u[0].dev, u[1].dev
		if a == b || !okk[a] || !okk[b] || keys[a] != keys[b] || !sd(u[0].role) || !sd(u[1].role) {
			continue
		}
		if !compatibleSkip(&d.Devices[a], &d.Devices[b], o.Tolerance, stackSkip) {
			continue
		}
		stackNet[id] = true
		joined = true
		ra, rb := find(a), find(b)
		if ra != rb {
			if rb < ra {
				ra, rb = rb, ra
			}
			parent[rb] = ra
		}
	}
	if !joined {
		return 0
	}
	size := map[int]int{}
	for i := range d.Devices {
		if okk[i] {
			size[find(i)]++
		}
	}
	var roots []int
	for r, n := range size {
		if n > 1 {
			roots = append(roots, r)
		}
	}
	sort.Ints(roots)
	drop := make([]bool, len(d.Devices))
	n := 0
	for _, r := range roots {
		// r is the smallest index of its component: the first device in
		// source order.
		chain, ends, ok := walkStack(d, r, uses, stackNet)
		if !ok || len(chain) != size[r] {
			continue
		}
		if !mergeStack(d, chain, ends, o.Tolerance) {
			continue
		}
		head := &d.Devices[r]
		sort.Ints(chain)
		for _, i := range chain[1:] {
			head.Origin = append(head.Origin, d.Devices[i].Origin...)
			head.Merges |= elab.MergedSeries | d.Devices[i].Merges
			elab.MergeCard(head, &d.Devices[i])
			drop[i] = true
			n++
		}
	}
	compact(d, drop)
	return n
}

// stackEnd is an end net of a stack and the pin of the device that
// touches it.
type stackEnd struct {
	net  elab.NetID
	use  pinUse
	seen bool
}

// walkStack walks the chain of head from its d pin, then from its s pin.
// It returns the devices of the chain and its d and s end nets, or false
// for a ring or a chain whose ends are the same net.
func walkStack(d *elab.Design, head int, uses [][]pinUse, stackNet []bool) ([]int, [2]stackEnd, bool) {
	var ends [2]stackEnd
	chain := []int{head}
	other := map[string]string{"d": "s", "s": "d"}
	for k, start := range []string{"d", "s"} {
		dev, role := head, start
		for {
			net := pinNet(&d.Devices[dev], role)
			if net < 0 || !stackNet[net] {
				ends[k] = stackEnd{net: net, use: pinUse{dev, role}, seen: true}
				break
			}
			u := uses[net]
			next := u[0]
			if next.dev == dev {
				next = u[1]
			}
			if next.dev == head {
				return nil, ends, false // ring
			}
			chain = append(chain, next.dev)
			dev, role = next.dev, other[next.role]
		}
	}
	if ends[0].net < 0 || ends[1].net < 0 || ends[0].net == ends[1].net {
		return nil, ends, false
	}
	return chain, ends, true
}

// mergeStack writes the merged stack into its first device chain[0].
func mergeStack(d *elab.Design, chain []int, ends [2]stackEnd, rel float64) bool {
	head := &d.Devices[chain[0]]
	var sum ir.FloatSum
	for _, i := range chain {
		dev := &d.Devices[i]
		if i != chain[0] && !compatibleSkip(head, dev, rel, stackSkip) {
			return false
		}
		l, ok := value(dev, "l")
		if !ok {
			return false
		}
		sum.Add(l)
	}
	// Diffusion parameters of the end pins, read before head changes.
	type diff struct {
		name string
		v    ir.Value
		ok   bool
	}
	var diffs []diff
	for k, role := range []string{"d", "s"} {
		e := ends[k].use
		src := &d.Devices[e.dev]
		for _, pre := range []string{"a", "p"} {
			v, ok := normalize.Get(src, pre+e.role)
			diffs = append(diffs, diff{pre + role, v, ok})
		}
	}
	keep := map[string]bool{}
	for _, p := range mosLayout {
		v, ok := normalize.Get(head, p)
		same := true
		for _, i := range chain[1:] {
			w, okw := normalize.Get(&d.Devices[i], p)
			same = same && ok == okw && (!ok || Equal(v, w, rel))
		}
		keep[p] = same
	}
	setPin(head, "d", ends[0].net)
	setPin(head, "s", ends[1].net)
	normalize.Set(head, "l", sum.Float64())
	for _, df := range diffs {
		if df.ok {
			setValue(head, df.name, df.v)
		} else {
			drop(head, df.name)
		}
	}
	for _, p := range mosLayout {
		if !keep[p] {
			drop(head, p)
		}
	}
	return true
}
