// Package match pairs the devices and nets of two sides by anchored
// colour refinement with local commits (specs/comparison/matching.md,
// ADR-0005).
//
// Both sides form one bipartite graph (device and net vertices, edges
// labelled with pin classes). Colours are the classes of a partition of
// that graph, refined with Hopcroft's "process the smaller half" rule, so
// that a refinement pass costs O((V + E) log V) (REQ-CMP-043). A class
// holding one vertex of each side is a pair; committed pairs are frozen:
// they keep their colour, so a structural difference only changes colours
// near it.
package match

import (
	"hash/fnv"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/classify"
	"github.com/florian-devin/nvn/internal/compare/normalize"
	"github.com/florian-devin/nvn/internal/compare/reduce"
	"github.com/florian-devin/nvn/internal/elab"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
)

// Method says how a pair was made.
type Method string

// Pairing methods.
const (
	None       Method = ""
	AnchorName Method = "anchor-name"
	AnchorPort Method = "anchor-port"
	AnchorUser Method = "anchor-user"
	Topology   Method = "topology"
	TieBreak   Method = "tie-break"
	Partial    Method = "partial"
	Vote       Method = "vote"
	// Manual pairs come from device_map
	// (specs/comparison/matching.md#manual-device-pairs).
	Manual Method = "manual"
)

// Options are the matching options.
type Options struct {
	// NetNames is exact, ports (default) or auto.
	NetNames            string
	IgnoreInstanceNames bool
	MatchModel          bool
	// NetMap pairs side-A net names with side-B net names (normalised).
	NetMap map[string]string
	// DevicePairs are manual device pairs (A device, B device), already
	// resolved and checked by the caller: each device appears once.
	DevicePairs      [][2]int32
	PartialThreshold float64
	// Ignored reports the parameters that are not compared, for a pair of
	// models, and Default gives the value of a parameter that a device
	// does not have: both only break ties, and may be nil.
	Ignored func(name, modelA, modelB string) bool
	Default func(kind ir.DeviceKind, name string) (float64, bool)
	// Pool runs the linear parts (graph and labels) in parallel; nil runs
	// on one worker.
	Pool *parallel.Pool
	// Cancelled, when set, is polled between refinement steps: once it
	// returns true, Match stops and returns an incomplete result, which
	// the caller discards (REQ-GEN-025).
	Cancelled func() bool
}

// Result holds the pairs, indexed by the device and net IDs of each side.
type Result struct {
	DevA, DevB []int32 // partner on the other side, -1 when unpaired
	// DevMethod, DevClass and DevScore describe the pair of each A device:
	// how it was made, the class size for tie-breaks, the similarity
	// score for partial pairs.
	DevMethod []Method
	DevClass  []int32
	DevScore  []float64
	NetA      []int32
	NetB      []int32
	NetMethod []Method // per A net
	NetClass  []int32
	// ActiveA/ActiveB mark nets that take part in matching (connected to
	// a device, or anchored).
	ActiveA, ActiveB []bool
	// ClosestA/ClosestB give, for each unpaired device, the most similar
	// unpaired device of the other side (-1 when none).
	ClosestA, ClosestB []int32
	// Groups are the interchangeable groups, and the slices give the group
	// of each device and net, from 1, or 0 for none (REQ-CMP-058). The
	// slices may be shorter than the devices and nets: use DevGroup and
	// NetGroup.
	Groups               []Group
	DevGroupA, DevGroupB []int32
	NetGroupA, NetGroupB []int32
	Stats                Stats
	// Cancelled is set when Options.Cancelled stopped the matching; the
	// result is then empty.
	Cancelled bool
}

// Stats count the work of the matcher.
type Stats struct {
	Rounds    int `json:"rounds"`
	TieBreaks int `json:"tie_breaks"`
	Partial   int `json:"partial"`
	Votes     int `json:"votes"`
	// Heuristic is the number of device pairs made by tie-breaking or
	// partial pairing (CMP-W-PARTIAL-MATCH).
	Heuristic int `json:"heuristic_pairs"`
	// EdgeVisits counts the edges scanned by refinement (REQ-CMP-043).
	EdgeVisits int64 `json:"edge_visits"`
}

type edge struct {
	to  int32
	mix uint64
}

type matcher struct {
	a, b *elab.Design
	o    Options
	// Vertex layout: A devices, A nets, B devices, B nets.
	nda, nna, ndb, nnb int32
	adjStart           []int32
	adj                []edge
	active             []bool
	label              []uint64 // initial label of devices

	elems []int32
	pos   []int32
	cls   []int32
	// classes
	start, end []int32
	cntA       []int32
	frozen     []bool
	inQueue    []bool
	partnerCls []int32

	partner []int32 // vertex partner
	method  []Method
	csize   []int32
	score   []float64

	next    []int32
	changed []int32
	// pending are classes with one vertex per side, committed when they
	// survived confirmRounds more rounds (or when refinement is stable);
	// age counts the rounds survived.
	pending []int32
	age     map[int32]int
	mark    []int32
	epoch   int32
	sig     []uint64

	nameB map[string]int32 // normalised names of B vertices
	st    Stats
	stop  bool // cancelled

	ties ties // see splitTie and settle
	walk walk // see explore

	// ext is the state of the extension stage, nil until it starts.
	ext *extension

	// near lists the unpaired devices of a side and label by parameters,
	// for nearest; it is dropped before each partial pass.
	near      map[sideLabel][]sized
	nearNames map[uint64][]string

	// deferred: the last partial pass left ambiguous pairs waiting.
	deferred bool

	// log lists the classes to look at for tie-breaking, in the order
	// they changed; every tie phase has its cursor in it. It is kept from
	// the first tie-break on.
	log     []int32
	logging bool
	cursor  [tiePhases]int

	ignored map[[3]string]bool // cache of Options.Ignored
	// named is set per side when a net is a port or a global.
	named [2]bool
}

func hashString(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Label is the matching label of a device: kind, model key (unless
// match_model is off) and pin-class counts. The substrate and coupling
// pins of a two-node device are left out: a device that lost one is
// compared with its counterpart.
func Label(dev *elab.Device, matchModel bool) string {
	var buf [8]string
	classes := buf[:0]
	for _, p := range dev.Pins {
		if p.Role == elab.RoleCoupled || p.Role == elab.RoleSub && dev.Kind != ir.KindBlackBox {
			continue
		}
		classes = append(classes, p.ClassOf(dev.Kind))
	}
	sort.Strings(classes)
	var b strings.Builder
	b.WriteString(string(dev.Kind))
	b.WriteByte('|')
	if matchModel {
		b.WriteString(dev.ModelKey)
	}
	for i := 0; i < len(classes); {
		j := i
		for j < len(classes) && classes[j] == classes[i] {
			j++
		}
		b.WriteByte('|')
		b.WriteString(classes[i])
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(j - i))
		i = j
	}
	return b.String()
}

// buildShard is the number of devices per graph-building task.
const buildShard = 8192

func (m *matcher) pool() *parallel.Pool {
	if m.o.Pool != nil {
		return m.o.Pool
	}
	return parallel.New(1)
}

// cancelled reports whether the comparison was cancelled.
func (m *matcher) cancelled() bool {
	if m.stop {
		return true
	}
	if m.o.Cancelled != nil && m.o.Cancelled() {
		m.stop = true
	}
	return m.stop
}

// Match pairs the devices and nets of a and b.
func Match(a, b *elab.Design, o Options) *Result {
	m := &matcher{a: a, b: b, o: o}
	m.build()
	m.initial()
	m.refine()
	opened := m.listOpen()
	for !m.cancelled() {
		if m.tieBreak() > 0 {
			continue
		}
		if m.extend() > 0 {
			continue
		}
		// When the last partial pass left ambiguous pairs waiting, the
		// nets its pairs reach are paired by vote first, so that those
		// pairs can be told apart.
		if m.deferred {
			m.deferred = false
			if k := m.vote(true); k > 0 {
				m.st.Votes += k
				m.refine()
				continue
			}
		}
		if m.partialPass() > 0 {
			m.refine()
			continue
		}
		// Nets around a difference may have lost every paired neighbour
		// to the disturbance: pairing them by vote lets partial pairing
		// resume from them.
		if k := m.vote(true); k > 0 {
			m.st.Votes += k
			m.refine()
			continue
		}
		if m.ext != nil && m.seed(seedClosest) > 0 {
			m.refine()
			continue
		}
		break
	}
	if m.stop {
		return &Result{Cancelled: true}
	}
	r := m.result()
	m.groups(r, opened)
	if m.stop {
		return &Result{Cancelled: true}
	}
	return r
}

func (m *matcher) isA(v int32) bool   { return v < m.nda+m.nna }
func (m *matcher) isNet(v int32) bool { return v >= m.nda && v < m.nda+m.nna || v >= m.nda+m.nna+m.ndb }
func (m *matcher) devB(i int32) int32 { return m.nda + m.nna + i }
func (m *matcher) netA(i int32) int32 { return m.nda + i }
func (m *matcher) netB(i int32) int32 { return m.nda + m.nna + m.ndb + i }

// local returns the index of a vertex within its side's devices or nets.
func (m *matcher) local(v int32) int32 {
	switch {
	case v < m.nda:
		return v
	case v < m.nda+m.nna:
		return v - m.nda
	case v < m.nda+m.nna+m.ndb:
		return v - m.nda - m.nna
	}
	return v - m.nda - m.nna - m.ndb
}

func (m *matcher) device(v int32) *elab.Device {
	if v < m.nda {
		return &m.a.Devices[v]
	}
	return &m.b.Devices[v-m.nda-m.nna]
}

func (m *matcher) build() {
	m.nda, m.nna = int32(len(m.a.Devices)), int32(len(m.a.Nets))
	m.ndb, m.nnb = int32(len(m.b.Devices)), int32(len(m.b.Nets))
	n := m.nda + m.nna + m.ndb + m.nnb
	nd := m.nda + m.ndb
	// Device vertices: labels and the pin-class mix of every pin, in
	// parallel over fixed shards (REQ-GEN-037, REQ-GEN-038).
	m.label = make([]uint64, n)
	pins := make([]int32, nd+1) // connected pins per device, then offsets
	pool := m.pool()
	shards := parallel.Shards(int(nd), buildShard)
	pool.For(len(shards), func(si int) {
		for v := int32(shards[si][0]); v < int32(shards[si][1]); v++ {
			dv := v
			if v >= m.nda {
				dv = v + m.nna
			}
			dev := m.device(dv)
			m.label[dv] = hashString(Label(dev, m.o.MatchModel))
			k := int32(0)
			for _, p := range dev.Pins {
				if p.Net >= 0 {
					k++
				}
			}
			pins[v+1] = k
		}
	})
	for v := int32(0); v < nd; v++ {
		pins[v+1] += pins[v]
	}
	type pinEdge struct {
		n   int32
		mix uint64
	}
	edges := make([]pinEdge, pins[nd])
	pool.For(len(shards), func(si int) {
		for v := int32(shards[si][0]); v < int32(shards[si][1]); v++ {
			dv, net0 := v, m.nda
			if v >= m.nda {
				dv, net0 = v+m.nna, m.nda+m.nna+m.ndb
			}
			dev := m.device(dv)
			k := pins[v]
			for _, p := range dev.Pins {
				if p.Net < 0 {
					continue
				}
				edges[k] = pinEdge{net0 + p.Net, splitmix(hashString(p.ClassOf(dev.Kind))) | 1}
				k++
			}
		}
	})
	devVertex := func(v int32) int32 {
		if v >= m.nda {
			return v + m.nna
		}
		return v
	}
	deg := make([]int32, n+1)
	for v := int32(0); v < nd; v++ {
		deg[devVertex(v)] = pins[v+1] - pins[v]
	}
	for _, e := range edges {
		deg[e.n]++
	}
	m.adjStart = make([]int32, n+1)
	for i := int32(0); i < n; i++ {
		m.adjStart[i+1] = m.adjStart[i] + deg[i]
	}
	m.adj = make([]edge, m.adjStart[n])
	// Device adjacency: the device's pins in order, in parallel.
	pool.For(len(shards), func(si int) {
		for v := int32(shards[si][0]); v < int32(shards[si][1]); v++ {
			at := m.adjStart[devVertex(v)]
			for k := pins[v]; k < pins[v+1]; k++ {
				m.adj[at] = edge{edges[k].n, edges[k].mix}
				at++
			}
		}
	})
	// Net adjacency: devices in vertex order, pins in order (one linear
	// pass, as the edges were listed).
	fill := append([]int32(nil), m.adjStart[:n]...)
	for v := int32(0); v < nd; v++ {
		d := devVertex(v)
		for k := pins[v]; k < pins[v+1]; k++ {
			e := edges[k]
			m.adj[fill[e.n]] = edge{d, e.mix}
			fill[e.n]++
		}
	}
	m.active = make([]bool, n)
	for v := int32(0); v < n; v++ {
		m.active[v] = !m.isNet(v) || deg[v] > 0
	}
	m.partner = make([]int32, n)
	for i := range m.partner {
		m.partner[i] = -1
	}
	m.method = make([]Method, n)
	m.csize = make([]int32, n)
	m.score = make([]float64, n)
	m.mark = make([]int32, n)
	m.sig = make([]uint64, n)
	m.cls = make([]int32, n)
	m.pos = make([]int32, n)
	m.nameB = map[string]int32{}
	for i := range m.b.Devices {
		if p := m.b.Devices[i].NormPath; p != "" {
			m.nameB["d\x00"+p] = m.devB(int32(i))
		}
	}
	for s, d := range []*elab.Design{m.a, m.b} {
		for i := range d.Nets {
			if n := &d.Nets[i]; n.Port || n.Global {
				m.named[s] = true
				break
			}
		}
	}
	for i := range m.b.Nets {
		if nm := m.b.Nets[i].Norm; nm != "" && !m.b.Nets[i].Placeholder {
			m.nameB["n\x00"+nm] = m.netB(int32(i))
		}
	}
}

// net returns a net vertex.
func (m *matcher) net(v int32) *elab.Net {
	if m.isA(v) {
		return &m.a.Nets[m.local(v)]
	}
	return &m.b.Nets[m.local(v)]
}

// fit reports whether two vertices may be paired without the user asking
// for it. Ground is never paired with an internal net, unless the side of
// that net names no port and no global net (REQ-CMP-048).
func (m *matcher) fit(va, vb int32) bool {
	if !m.isNet(va) {
		return true
	}
	x, y, side := m.net(va), m.net(vb), 1
	if y.Ground {
		x, y, side = y, x, 0
	}
	return !x.Ground || y.Ground || y.Port || y.Global || !m.named[side]
}

func (m *matcher) name(v int32) string {
	if m.isNet(v) {
		n := m.net(v)
		if n.Norm == "" || n.Placeholder {
			return ""
		}
		return "n\x00" + n.Norm
	}
	if p := m.device(v).NormPath; p != "" {
		return "d\x00" + p
	}
	return ""
}

// anchors computes the anchor pairs (A vertex, B vertex, method).
func (m *matcher) anchors() [][3]int32 {
	var out [][3]int32
	usedA := map[int32]bool{}
	usedB := map[int32]bool{}
	addPair := func(va, vb int32, meth Method) {
		if usedA[va] || usedB[vb] {
			return
		}
		usedA[va], usedB[vb] = true, true
		out = append(out, [3]int32{va, vb, methodCode(meth)})
	}
	byNameA := map[string]int32{}
	for i := range m.a.Nets {
		if nm := m.a.Nets[i].Norm; nm != "" && !m.a.Nets[i].Placeholder {
			byNameA[nm] = m.netA(int32(i))
		}
	}
	keys := make([]string, 0, len(m.o.NetMap))
	for k := range m.o.NetMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		va, oka := byNameA[k]
		vb, okb := m.nameB["n\x00"+m.o.NetMap[k]]
		if oka && okb {
			addPair(va, vb, AnchorUser)
		}
	}
	// Manual device pairs come before the device anchors by name.
	for _, p := range m.o.DevicePairs {
		if p[0] >= 0 && p[0] < m.nda && p[1] >= 0 && p[1] < m.ndb {
			addPair(p[0], m.devB(p[1]), Manual)
		}
	}
	ga, gb := int32(-1), int32(-1)
	for i := range m.a.Nets {
		if m.a.Nets[i].Ground {
			ga = m.netA(int32(i))
		}
	}
	for i := range m.b.Nets {
		if m.b.Nets[i].Ground {
			gb = m.netB(int32(i))
		}
	}
	if ga >= 0 && gb >= 0 {
		addPair(ga, gb, AnchorPort)
	}
	if m.o.NetNames == "exact" || m.o.NetNames == "ports" || m.o.NetNames == "" {
		for i := range m.a.Nets {
			na := &m.a.Nets[i]
			if na.Norm == "" || na.Placeholder {
				continue
			}
			vb, ok := m.nameB["n\x00"+na.Norm]
			if !ok {
				continue
			}
			nb := &m.b.Nets[m.local(vb)]
			portish := (na.Port || na.Global || na.Ground) && (nb.Port || nb.Global || nb.Ground)
			switch {
			case portish:
				addPair(m.netA(int32(i)), vb, AnchorPort)
			case m.o.NetNames == "exact":
				addPair(m.netA(int32(i)), vb, AnchorName)
			}
		}
	}
	if !m.o.IgnoreInstanceNames {
		for i := range m.a.Devices {
			va := int32(i)
			p := m.a.Devices[i].NormPath
			vb, ok := m.nameB["d\x00"+p]
			if ok && p != "" && m.label[va] == m.label[vb] {
				addPair(va, vb, AnchorName)
			}
		}
	}
	return out
}

var methods = []Method{None, AnchorName, AnchorPort, AnchorUser, Topology, TieBreak, Partial, Vote, Manual}

func methodCode(x Method) int32 {
	for i, y := range methods {
		if x == y {
			return int32(i)
		}
	}
	return 0
}

func (m *matcher) newClass(s, e int32, cntA int32) int32 {
	id := int32(len(m.start))
	m.start = append(m.start, s)
	m.end = append(m.end, e)
	m.cntA = append(m.cntA, cntA)
	m.frozen = append(m.frozen, false)
	m.inQueue = append(m.inQueue, false)
	m.partnerCls = append(m.partnerCls, -1)
	return id
}

func (m *matcher) enqueue(c int32) {
	if p := m.partnerCls[c]; p >= 0 && p < c {
		c = p
	}
	if m.inQueue[c] {
		return
	}
	m.inQueue[c] = true
	if p := m.partnerCls[c]; p >= 0 {
		m.inQueue[p] = true
	}
	m.next = append(m.next, c)
}

// initial builds the first partition: anchored pairs, devices by label,
// free nets.
func (m *matcher) initial() {
	n := int32(len(m.cls))
	anchored := map[int32]bool{}
	anch := m.anchors()
	for _, p := range anch {
		anchored[p[0]], anchored[p[1]] = true, true
		m.active[p[0]], m.active[p[1]] = true, true
	}
	// Group the other active vertices by initial colour.
	type key struct {
		net bool
		lab uint64
	}
	groups := map[key][]int32{}
	var order []key
	for v := int32(0); v < n; v++ {
		if !m.active[v] || anchored[v] {
			continue
		}
		k := key{net: m.isNet(v), lab: m.label[v]}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], v)
	}
	m.elems = make([]int32, 0, n)
	place := func(vs []int32) int32 {
		s := int32(len(m.elems))
		cnt := int32(0)
		for _, v := range vs {
			m.pos[v] = int32(len(m.elems))
			m.elems = append(m.elems, v)
			if m.isA(v) {
				cnt++
			}
		}
		c := m.newClass(s, int32(len(m.elems)), cnt)
		for _, v := range vs {
			m.cls[v] = c
		}
		return c
	}
	for v := int32(0); v < n; v++ {
		m.cls[v] = -1
	}
	for _, p := range anch {
		c := place([]int32{p[0], p[1]})
		m.frozen[c] = true
		m.pair(p[0], p[1], methods[p[2]], 2, 1)
		m.enqueue(c)
	}
	for _, k := range order {
		c := place(groups[k])
		m.enqueue(c)
		m.changed = append(m.changed, c)
	}
}

func (m *matcher) pair(va, vb int32, meth Method, size int32, score float64) {
	m.partner[va], m.partner[vb] = vb, va
	m.method[va], m.method[vb] = meth, meth
	m.csize[va], m.csize[vb] = size, size
	m.score[va], m.score[vb] = score, score
	if m.ext != nil {
		m.ext.log = append(m.ext.log, va)
	}
}

// refine runs rounds until no class splits; after each round, every
// class with exactly one vertex per side is committed.
func (m *matcher) refine() {
	for len(m.next) > 0 || len(m.changed) > 0 {
		if m.cancelled() {
			return
		}
		cur := m.next
		m.next = nil
		for i, s := range cur {
			if i&1023 == 1023 && m.cancelled() {
				return
			}
			if !m.inQueue[s] {
				continue
			}
			m.inQueue[s] = false
			if p := m.partnerCls[s]; p >= 0 {
				m.inQueue[p] = false
			}
			m.splitBy(s)
		}
		m.st.Rounds++
		m.commit()
	}
}

// confirmRounds is the number of rounds a class with one vertex per side
// must survive before it is committed: a structural difference can make
// two unrelated vertices look unique together for a round or two, and a
// wrong early commit would then be frozen.
const confirmRounds = 1

func (m *matcher) commit() {
	stable := len(m.next) == 0
	unique := func(c int32) bool {
		return !m.frozen[c] && m.end[c]-m.start[c] == 2 && m.cntA[c] == 1
	}
	if m.age == nil {
		m.age = map[int32]int{}
	}
	ch := m.changed
	m.changed = nil
	for _, c := range ch {
		if unique(c) {
			if _, ok := m.age[c]; !ok {
				m.age[c] = 0
				m.pending = append(m.pending, c)
			}
		}
	}
	var cands, keep []int32
	for _, c := range m.pending {
		if !unique(c) {
			delete(m.age, c)
			continue
		}
		if stable || m.age[c] >= confirmRounds {
			cands = append(cands, c)
			delete(m.age, c)
			continue
		}
		m.age[c]++
		keep = append(keep, c)
	}
	m.pending = keep
	sort.Slice(cands, func(i, j int) bool { return cands[i] < cands[j] })
	for _, c := range cands {
		x, y := m.elems[m.start[c]], m.elems[m.start[c]+1]
		if !m.isA(x) {
			x, y = y, x
		}
		m.frozen[c] = true
		if !m.fit(x, y) {
			// The two nets have the same place in the circuit but are not
			// the same net: both stay unpaired, and the devices around
			// them are compared as if they were at the same place.
			continue
		}
		m.pair(x, y, Topology, 2, 1)
		m.enqueue(c)
	}
	// Classes that are still waiting keep refinement going.
	if len(m.next) == 0 && len(m.pending) > 0 {
		m.changed = append(m.changed, m.pending[0])
	}
}

// splitBy refines every class by the number of edges (per pin class) to
// the members of splitter class s and its partner.
func (m *matcher) splitBy(s int32) {
	m.epoch++
	var touched []int32
	visit := func(c int32) {
		for i := m.start[c]; i < m.end[c]; i++ {
			u := m.elems[i]
			m.st.EdgeVisits += int64(m.adjStart[u+1] - m.adjStart[u])
			for _, e := range m.adj[m.adjStart[u]:m.adjStart[u+1]] {
				v := e.to
				if !m.active[v] || m.frozen[m.cls[v]] {
					continue
				}
				if m.mark[v] != m.epoch {
					m.mark[v] = m.epoch
					m.sig[v] = 0
					touched = append(touched, v)
				}
				m.sig[v] += e.mix
			}
		}
	}
	visit(s)
	if p := m.partnerCls[s]; p >= 0 {
		visit(p)
	}
	m.splitTouched(touched)
}

// splitTouched splits the classes of the touched vertices by signature.
func (m *matcher) splitTouched(touched []int32) {
	sort.Slice(touched, func(i, j int) bool {
		a, b := touched[i], touched[j]
		if m.cls[a] != m.cls[b] {
			return m.cls[a] < m.cls[b]
		}
		if m.sig[a] != m.sig[b] {
			return m.sig[a] < m.sig[b]
		}
		return a < b
	})
	for i := 0; i < len(touched); {
		j := i + 1
		for j < len(touched) && m.cls[touched[j]] == m.cls[touched[i]] {
			j++
		}
		m.split(m.cls[touched[i]], touched[i:j])
		i = j
	}
}

// split splits class c: the touched vertices T (sorted by signature) move
// to the end of its segment, grouped by signature; the untouched rest
// keeps the class.
func (m *matcher) split(c int32, t []int32) {
	size := m.end[c] - m.start[c]
	if int32(len(t)) == size && m.sig[t[0]] == m.sig[t[len(t)-1]] {
		return
	}
	tail := m.end[c] - int32(len(t))
	for k, v := range t {
		dst := tail + int32(k)
		w := m.elems[dst]
		pv := m.pos[v]
		m.elems[dst], m.elems[pv] = v, w
		m.pos[v], m.pos[w] = dst, pv
	}
	type part struct{ c, size int32 }
	var parts []part
	keep := tail - m.start[c]
	first := 0
	if keep == 0 {
		// Every member was touched: the first signature group keeps c.
		g := 1
		for g < len(t) && m.sig[t[g]] == m.sig[t[0]] {
			g++
		}
		keep = int32(g)
		first = g
	}
	m.end[c] = m.start[c] + keep
	parts = append(parts, part{c, keep})
	moved := int32(0)
	for i := first; i < len(t); {
		j := i + 1
		for j < len(t) && m.sig[t[j]] == m.sig[t[i]] {
			j++
		}
		s := m.pos[t[i]]
		cnt := int32(0)
		for _, v := range t[i:j] {
			if m.isA(v) {
				cnt++
			}
		}
		nc := m.newClass(s, s+int32(j-i), cnt)
		for _, v := range t[i:j] {
			m.cls[v] = nc
		}
		moved += cnt
		parts = append(parts, part{nc, int32(j - i)})
		i = j
	}
	m.cntA[c] -= moved
	if m.inQueue[c] {
		for _, p := range parts[1:] {
			m.enqueue(p.c)
		}
	} else {
		big := 0
		for i, p := range parts {
			if p.size > parts[big].size {
				big = i
			}
		}
		for i, p := range parts {
			if i != big {
				m.enqueue(p.c)
			}
		}
	}
	for _, p := range parts {
		m.changed = append(m.changed, p.c)
		if m.logging && p.size > 1 {
			m.log = append(m.log, p.c)
		}
	}
}

// isolate moves v into a class of its own and returns it.
func (m *matcher) isolate(v int32) int32 {
	c := m.cls[v]
	if m.end[c]-m.start[c] == 1 {
		return c
	}
	m.sig[v] = 1
	m.split(c, []int32{v})
	return m.cls[v]
}

// commitPair pairs two vertices made by a heuristic: each gets a frozen
// class of its own, linked to the other's.
func (m *matcher) commitPair(va, vb int32, meth Method, size int32, score float64) {
	ca := m.isolate(va)
	cb := m.isolate(vb)
	m.frozen[ca], m.frozen[cb] = true, true
	m.partnerCls[ca], m.partnerCls[cb] = cb, ca
	if m.inQueue[ca] || m.inQueue[cb] {
		m.inQueue[ca], m.inQueue[cb] = false, false
	}
	m.enqueue(ca)
	m.pair(va, vb, meth, size, score)
}

// Phases of tie-breaking, from the ties that something decides to those
// that nothing does.
const (
	tieShapes = iota // devices with other pins on one net
	tieNames         // equal names
	tieCoarse        // sizes that as many vertices of each side have
	tieFine          // the same, for close sizes
	tieParams        // devices that their parameters tell apart
	tieDevices
	tieNets
	tiePhases
)

// tied reports whether class c is a tie: the same number of vertices on
// both sides, more than one.
func (m *matcher) tied(c int32) bool {
	return !m.frozen[c] && m.cntA[c] > 1 && 2*m.cntA[c] == m.end[c]-m.start[c]
}

// tieBreak pairs the vertices of the classes with equal counts on both
// sides (> 1), one pair at a time: refinement runs after each, so that
// what the pair decides around it is not decided again, differently, by
// another tie. It returns the number of pairs made and of classes split.
func (m *matcher) tieBreak() int {
	if !m.logging {
		m.logging = true
		for c := range m.start {
			if !m.frozen[c] && m.end[c]-m.start[c] > 1 {
				m.log = append(m.log, int32(c))
			}
		}
	}
	n, pairs := 0, 0
	for p := 0; p < tiePhases; {
		if m.cancelled() {
			break
		}
		if m.cursor[p] == len(m.log) {
			p++
			continue
		}
		c := m.log[m.cursor[p]]
		k := 0
		if m.tied(c) {
			switch p {
			case tieNames:
				k = m.tieByName(c)
				pairs += k
			case tieShapes, tieCoarse, tieFine:
				k = m.splitTie(c, p)
			default:
				k = m.tieOne(c, p)
				pairs += k
			}
		}
		if k == 0 {
			m.cursor[p]++
			continue
		}
		n += k
		p = 0
	}
	m.st.TieBreaks += pairs
	return n
}

// members returns the vertices of a class, per side, in source order.
func (m *matcher) members(c int32) (as, bs []int32) {
	for _, v := range m.elems[m.start[c]:m.end[c]] {
		if m.isA(v) {
			as = append(as, v)
		} else {
			bs = append(bs, v)
		}
	}
	slices.Sort(as)
	slices.Sort(bs)
	return as, bs
}

// breakTie commits a pair of a tied class and refines.
func (m *matcher) breakTie(va, vb int32) {
	m.commitPair(va, vb, TieBreak, m.cntA[m.cls[va]], 1)
	m.refine()
}

// tieByName pairs the vertices of a class that have the same name, as long
// as they are tied.
func (m *matcher) tieByName(c int32) int {
	n := 0
	as, _ := m.members(c)
	for _, va := range as {
		nm := m.name(va)
		if nm == "" || m.partner[va] >= 0 {
			continue
		}
		vb, ok := m.nameB[nm]
		if !ok || m.partner[vb] >= 0 || m.cls[va] != m.cls[vb] || !m.tied(m.cls[va]) || !m.fit(va, vb) {
			continue
		}
		m.breakTie(va, vb)
		n++
		if m.cancelled() {
			break
		}
	}
	return n
}

// smallTie is the number of devices per side up to which the closest pair
// of a class is looked for among all; in a larger class, the first devices
// of A choose. A device whose counterpart was resized thus does not take
// that of another one.
const smallTie = 16

// tieOne pairs two vertices of a class in one of the last phases; 0 when
// the class is for another phase.
func (m *matcher) tieOne(c int32, phase int) int {
	net := m.isNet(m.elems[m.start[c]])
	if net != (phase == tieNets) {
		return 0
	}
	as, bs := m.members(c)
	if net {
		va, vb, ok := m.settle(as, func(v int32) (out []int32) {
			for _, w := range bs {
				if len(out) < tieOptions && m.fit(v, w) {
					out = append(out, w)
				}
			}
			return out
		})
		if !ok {
			return 0
		}
		m.breakTie(va, vb)
		return 1
	}
	differ := false
	for _, w := range bs[1:] {
		if m.gap(bs[0], w) > 0 {
			differ = true
			break
		}
	}
	if differ != (phase == tieParams) {
		return 0
	}
	from := as
	if differ {
		va := as[0]
		best := math.Inf(1)
		for _, v := range as[:min(len(as), smallTie)] {
			if best == 0 {
				break
			}
			for _, w := range bs {
				if d := m.gap(v, w); d < best {
					best, va = d, v
				}
			}
		}
		// The devices as close as the closest one are told apart by what
		// is around them.
		from = []int32{va}
		var closest []int32
		for _, w := range bs {
			if m.gap(va, w) <= best+1e-9 {
				closest = append(closest, w)
			}
		}
		bs = closest
	}
	va, vb, _ := m.settle(from, func(int32) []int32 { return bs })
	m.breakTie(va, vb)
	return 1
}

// oneSided is the distance of a parameter that only one device has, and
// that has no default: less than a difference of values, which says more.
const oneSided = 0.01

// gap is the parameter distance of two device vertices, of either side,
// drain and source parameters being compared per net.
func (m *matcher) gap(v, w int32) float64 {
	return m.distance(m.device(v), m.device(w), func() bool { return m.crossed(v, w) })
}

// crossed reports whether two MOS devices are drawn in opposite
// directions: the drain of one corresponds to the source of the other, as
// far as the nets paired or refined so far tell.
func (m *matcher) crossed(v, w int32) bool {
	if !classify.IsMOS(m.device(v).Kind) || !classify.IsMOS(m.device(w).Kind) {
		return false
	}
	dv, sv := m.ends(v)
	dw, sw := m.ends(w)
	return (m.sameNet(dv, sw) || m.sameNet(sv, dw)) && !m.sameNet(dv, dw) && !m.sameNet(sv, sw)
}

// ends returns the net vertices of the drain and of the source of a MOS
// device, -1 for an unconnected pin.
func (m *matcher) ends(v int32) (d, s int32) {
	d, s = -1, -1
	for _, p := range m.device(v).Pins {
		if p.Net < 0 || p.Role != "d" && p.Role != "s" {
			continue
		}
		n := m.netB(p.Net)
		if m.isA(v) {
			n = m.netA(p.Net)
		}
		if p.Role == "d" {
			d = n
		} else {
			s = n
		}
	}
	return d, s
}

// sameNet reports whether two net vertices are the same net, paired with
// each other (for the walk under way too) or, both unpaired, of one class.
func (m *matcher) sameNet(x, y int32) bool {
	if x < 0 || y < 0 {
		return false
	}
	partner := m.paired
	if m.walk.partner != nil {
		partner = m.tentative
	}
	p, q := partner(x), partner(y)
	return x == y || p == y || p < 0 && q < 0 && m.cls[x] == m.cls[y]
}

// endParams are the parameters of one end of a MOS device.
var endParams = [...]string{"ad", "as", "nrd", "nrs", "pd", "ps"}

// distance is the parameter distance of two devices: the sum of the
// relative differences of their compared parameters, a missing one being
// its default. When crossed says so, the drain parameters of a are compared
// with the source parameters of b, and the reverse; it is only called for
// devices that have such parameters.
func (m *matcher) distance(a, b *elab.Device, crossed func() bool) float64 {
	d := 0.0
	asked, cross := false, false
	i, j := 0, 0
	for i < len(a.Params) || j < len(b.Params) {
		var x, y *elab.Param
		switch {
		case j >= len(b.Params) || i < len(a.Params) && a.Params[i].Name < b.Params[j].Name:
			x = &a.Params[i]
			i++
		case i >= len(a.Params) || b.Params[j].Name < a.Params[i].Name:
			y = &b.Params[j]
			j++
		default:
			x, y = &a.Params[i], &b.Params[j]
			i++
			j++
		}
		p := x
		if p == nil {
			p = y
		}
		if m.skipped(p.Name, a.Model, b.Model) {
			continue
		}
		if normalize.SwapEnds(p.Name) != p.Name {
			if !asked {
				asked, cross = true, crossed()
			}
			if cross {
				continue // below
			}
		}
		var vx, vy *ir.Value
		if x != nil {
			vx = &x.Value
		}
		if y != nil {
			vy = &y.Value
		}
		d += m.valueDistance(a.Kind, p.Name, vx, vy)
	}
	if !cross {
		return d
	}
	for _, n := range endParams {
		if m.skipped(n, a.Model, b.Model) {
			continue
		}
		var vx, vy *ir.Value
		if v, ok := normalize.Get(a, n); ok {
			vx = &v
		}
		if v, ok := normalize.Get(b, normalize.SwapEnds(n)); ok {
			vy = &v
		}
		if vx != nil || vy != nil {
			d += m.valueDistance(a.Kind, n, vx, vy)
		}
	}
	return d
}

// valueDistance is the distance of two values of a parameter, one of them
// nil when a device does not have it.
func (m *matcher) valueDistance(k ir.DeviceKind, name string, x, y *ir.Value) float64 {
	if x == nil || y == nil {
		if m.o.Default == nil {
			return oneSided
		}
		def, ok := m.o.Default(k, name)
		if !ok {
			return oneSided
		}
		if x == nil {
			x = y
		}
		y = &ir.Value{Num: def, IsNum: true}
	}
	if x.IsNum && y.IsNum {
		if ir.Within(x.Num, y.Num, 0, 0) {
			return 0
		}
		return math.Abs(y.Num-x.Num) / math.Max(math.Abs(x.Num), math.Abs(y.Num))
	}
	if reduce.Equal(*x, *y, 0) {
		return 0
	}
	return termDistance(*x, *y)
}

// skipped reports whether a parameter is not compared.
func (m *matcher) skipped(name, modelA, modelB string) bool {
	if m.o.Ignored == nil {
		return false
	}
	k := [3]string{name, modelA, modelB}
	v, ok := m.ignored[k]
	if !ok {
		if m.ignored == nil {
			m.ignored = map[[3]string]bool{}
		}
		v = m.o.Ignored(name, modelA, modelB)
		m.ignored[k] = v
	}
	return v
}

// termDistance is the distance of two values that are not both numbers:
// the relative difference of their numbers when they have the same factor
// (3*number and 5*number, REQ-CMP-066), else one.
func termDistance(x, y ir.Value) float64 {
	a, fa, oka := reduce.Term(x)
	b, fb, okb := reduce.Term(y)
	if !oka || !okb || fa != fb {
		return 1
	}
	den := math.Max(math.Abs(a), math.Abs(b))
	if den == 0 {
		return 0
	}
	return math.Min(1, math.Abs(b-a)/den)
}

// netPartner returns the B net paired with an A net (or the A net paired
// with a B net), as a local index, or -1.
func (m *matcher) netPartnerA(n elab.NetID) elab.NetID {
	p := m.partner[m.netA(n)]
	if p < 0 {
		return -1
	}
	return m.local(p)
}

// Correspondence maps each pin of a (side A) to a pin of b (side B) of the
// same class: first pins whose nets are already paired with each other,
// then the others in order. -1 when b has no pin left in that class.
func Correspondence(a, b *elab.Device, partner func(elab.NetID) elab.NetID) []int {
	out := make([]int, len(a.Pins))
	used := make([]bool, len(b.Pins))
	for i := range out {
		out[i] = -1
	}
	for i, p := range a.Pins {
		ca := p.ClassOf(a.Kind)
		pn := elab.NetID(-1)
		if p.Net >= 0 {
			pn = partner(p.Net)
		}
		if pn < 0 {
			continue
		}
		for j, q := range b.Pins {
			if !used[j] && q.Net == pn && q.ClassOf(b.Kind) == ca {
				out[i], used[j] = j, true
				break
			}
		}
	}
	for i, p := range a.Pins {
		if out[i] >= 0 {
			continue
		}
		ca := p.ClassOf(a.Kind)
		// Same role first, then any pin of the class.
		for pass := 0; pass < 2 && out[i] < 0; pass++ {
			for j, q := range b.Pins {
				if used[j] || q.ClassOf(b.Kind) != ca || pass == 0 && q.Role != p.Role {
					continue
				}
				out[i], used[j] = j, true
				break
			}
		}
	}
	return out
}

// Score is the similarity of two devices: the fraction of pins whose nets
// are paired with each other.
func Score(a, b *elab.Device, partner func(elab.NetID) elab.NetID) float64 {
	n := max(len(a.Terminals()), len(b.Terminals()))
	if n == 0 {
		return 1
	}
	corr := Correspondence(a, b, partner)
	ok := 0
	for i, j := range corr[:len(a.Terminals())] {
		if j >= 0 && a.Pins[i].Net >= 0 && partner(a.Pins[i].Net) == b.Pins[j].Net {
			ok++
		}
	}
	return float64(ok) / float64(n)
}

type cand struct {
	a, b  int32 // vertices
	score float64
	same  bool // equal normalised names
	dist  float64
	// ambiguous: another candidate of a or of b is as good (same score,
	// name equality and distance), so the choice is arbitrary. Only set
	// by assign: in the large groups that greedy pairs, deferring would
	// commit a few pairs per pass, and each pass is quadratic.
	ambiguous bool
}

// sameName reports whether two devices have equal, non-empty normalised
// paths: in partial pairing, the criterion after the score and before the
// parameter distance, as in the tie-breaking order.
func (m *matcher) sameName(va, vb int32) bool {
	p := m.device(va).NormPath
	return p != "" && p == m.device(vb).NormPath
}

// candidates returns the unpaired B devices with the label of A device va
// that share one of va's paired nets (the two least connected ones).
func (m *matcher) candidates(va int32, fromA bool) []int32 {
	dev := m.device(va)
	type nd struct {
		v   int32
		deg int32
	}
	var nets []nd
	for _, p := range dev.Pins {
		if p.Net < 0 {
			continue
		}
		var nv int32
		if fromA {
			nv = m.netA(p.Net)
		} else {
			nv = m.netB(p.Net)
		}
		q := m.partner[nv]
		if q < 0 {
			continue
		}
		nets = append(nets, nd{q, m.adjStart[q+1] - m.adjStart[q]})
	}
	sort.Slice(nets, func(i, j int) bool {
		if nets[i].deg != nets[j].deg {
			return nets[i].deg < nets[j].deg
		}
		return nets[i].v < nets[j].v
	})
	seen := map[int32]bool{}
	var out []int32
	for k, x := range nets {
		if k == 2 {
			break
		}
		if x.deg > localNet {
			for _, w := range m.nearest(va) {
				if !seen[w] {
					seen[w] = true
					out = append(out, w)
				}
			}
			continue
		}
		for _, e := range m.adj[m.adjStart[x.v]:m.adjStart[x.v+1]] {
			w := e.to
			if m.partner[w] < 0 && m.label[w] == m.label[va] && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (m *matcher) partnerFn(fromA bool) func(elab.NetID) elab.NetID {
	if fromA {
		return m.netPartnerA
	}
	return func(n elab.NetID) elab.NetID {
		p := m.partner[m.netB(n)]
		if p < 0 {
			return -1
		}
		return m.local(p)
	}
}

// partialPass pairs unpaired devices of equal labels by similarity: an
// optimal assignment for groups of up to 64 × 64, greedy above.
func (m *matcher) partialPass() int {
	m.near = nil
	groupsA := map[uint64][]int32{}
	groupsB := map[uint64][]int32{}
	var order []uint64
	for v := int32(0); v < m.nda; v++ {
		if m.partner[v] < 0 {
			if _, ok := groupsA[m.label[v]]; !ok {
				order = append(order, m.label[v])
			}
			groupsA[m.label[v]] = append(groupsA[m.label[v]], v)
		}
	}
	for i := int32(0); i < m.ndb; i++ {
		v := m.devB(i)
		if m.partner[v] < 0 {
			groupsB[m.label[v]] = append(groupsB[m.label[v]], v)
		}
	}
	pf := m.partnerFn(true)
	var all []cand
	for _, lab := range order {
		as, bs := groupsA[lab], groupsB[lab]
		if len(bs) == 0 {
			continue
		}
		if len(as) <= 64 && len(bs) <= 64 {
			all = append(all, m.assign(as, bs, pf)...)
		} else {
			all = append(all, m.greedy(as, pf)...)
		}
	}
	// Most confident first: only the best score of this pass is
	// committed; refinement then sharpens the others.
	// Unambiguous pairs go first: an arbitrary choice among equals is
	// left to a later pass, once the pairs made around it can decide.
	best, bestSure := 0.0, 0.0
	for _, c := range all {
		best = math.Max(best, c.score)
		if !c.ambiguous {
			bestSure = math.Max(bestSure, c.score)
		}
	}
	sure := bestSure >= m.o.PartialThreshold && bestSure > 0
	if sure {
		for _, c := range all {
			if c.ambiguous && c.score >= m.o.PartialThreshold {
				m.deferred = true
				break
			}
		}
		best = bestSure
	}
	n := 0
	if best < m.o.PartialThreshold || best <= 0 {
		return 0
	}
	for _, c := range all {
		if c.score < best-1e-12 || sure && c.ambiguous || m.partner[c.a] >= 0 || m.partner[c.b] >= 0 {
			continue
		}
		meth := Partial
		if c.score >= 1 {
			meth = Topology
		} else {
			m.st.Heuristic++
		}
		m.commitPair(c.a, c.b, meth, 0, c.score)
		n++
	}
	m.st.Partial += n
	return n
}

func (m *matcher) greedy(as []int32, pf func(elab.NetID) elab.NetID) []cand {
	var cs []cand
	for _, va := range as {
		for _, vb := range m.candidates(va, true) {
			s := Score(m.device(va), m.device(vb), pf)
			if s > 0 {
				cs = append(cs, cand{va, vb, s, m.sameName(va, vb), m.gap(va, vb), false})
			}
		}
	}
	sortCands(cs)
	takenA, takenB := map[int32]bool{}, map[int32]bool{}
	var out []cand
	for _, c := range cs {
		if takenA[c.a] || takenB[c.b] {
			continue
		}
		takenA[c.a], takenB[c.b] = true, true
		out = append(out, c)
	}
	return out
}

func sortCands(cs []cand) {
	sort.Slice(cs, func(i, j int) bool {
		x, y := cs[i], cs[j]
		if x.score != y.score {
			return x.score > y.score
		}
		if x.same != y.same {
			return x.same
		}
		if x.dist != y.dist {
			return x.dist < y.dist
		}
		if x.a != y.a {
			return x.a < y.a
		}
		return x.b < y.b
	})
}

// assign solves the assignment problem maximising the total score (ties
// broken by parameter distance) with the Hungarian algorithm.
func (m *matcher) assign(as, bs []int32, pf func(elab.NetID) elab.NetID) []cand {
	na, nb := len(as), len(bs)
	n := max(na, nb)
	cost := make([][]float64, n)
	sc := make([][]float64, na)
	ds := make([][]float64, na)
	same := make([][]bool, na)
	any := false
	for i := range cost {
		cost[i] = make([]float64, n)
	}
	for i, va := range as {
		sc[i] = make([]float64, nb)
		ds[i] = make([]float64, nb)
		same[i] = make([]bool, nb)
		for j, vb := range bs {
			s := Score(m.device(va), m.device(vb), pf)
			d := m.gap(va, vb)
			sc[i][j], ds[i][j], same[i][j] = s, d, m.sameName(va, vb)
			any = any || s > 0
			// Lexicographic order: score, then equal names, then
			// parameter distance. Over at most 64 rows, the name terms
			// (≤ 6.4e-5) stay below any score step and the distance
			// terms (≤ 6.4e-7) below one name term.
			cost[i][j] = -s + 1e-8*math.Min(d, 10)/10
			if !same[i][j] {
				cost[i][j] += 1e-6
			}
		}
	}
	if !any {
		return nil
	}
	assignment := hungarian(cost)
	var out []cand
	for i := 0; i < na; i++ {
		j := assignment[i]
		if j < nb && sc[i][j] > 0 {
			c := cand{as[i], bs[j], sc[i][j], same[i][j], ds[i][j], false}
			for k := 0; k < nb && !c.ambiguous; k++ {
				c.ambiguous = k != j && sc[i][k] > 0 && math.Abs(cost[i][k]-cost[i][j]) < 1e-12
			}
			for k := 0; k < na && !c.ambiguous; k++ {
				c.ambiguous = k != i && sc[k][j] > 0 && math.Abs(cost[k][j]-cost[i][j]) < 1e-12
			}
			out = append(out, c)
		}
	}
	sortCands(out)
	return out
}

// hungarian returns, for a square cost matrix, the column assigned to
// each row minimising the total cost (O(n³)).
func hungarian(a [][]float64) []int {
	n := len(a)
	inf := math.Inf(1)
	u := make([]float64, n+1)
	v := make([]float64, n+1)
	p := make([]int, n+1)
	way := make([]int, n+1)
	for i := 1; i <= n; i++ {
		p[0] = i
		j0 := 0
		minv := make([]float64, n+1)
		used := make([]bool, n+1)
		for j := range minv {
			minv[j] = inf
		}
		for {
			used[j0] = true
			i0 := p[j0]
			delta := inf
			j1 := 0
			for j := 1; j <= n; j++ {
				if used[j] {
					continue
				}
				cur := a[i0-1][j-1] - u[i0] - v[j]
				if cur < minv[j] {
					minv[j] = cur
					way[j] = j0
				}
				if minv[j] < delta {
					delta = minv[j]
					j1 = j
				}
			}
			for j := 0; j <= n; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for {
			j1 := way[j0]
			p[j0] = p[j1]
			j0 = j1
			if j0 == 0 {
				break
			}
		}
	}
	out := make([]int, n)
	for j := 1; j <= n; j++ {
		if p[j] > 0 {
			out[p[j]-1] = j - 1
		}
	}
	return out
}

// vote pairs unpaired nets when the pins of paired devices touching an A
// net land on a single unpaired B net for at least half of them. With
// commit, the pairs are frozen into the partition so that refinement can
// use them.
func (m *matcher) vote(commit bool) int {
	n := 0
	pf := m.partnerFn(true)
	for i := int32(0); i < m.nna; i++ {
		va := m.netA(i)
		if !m.active[va] || m.partner[va] >= 0 {
			continue
		}
		tally := map[int32]int{}
		total := 0
		for _, e := range m.adj[m.adjStart[va]:m.adjStart[va+1]] {
			da := e.to
			db := m.partner[da]
			if db < 0 {
				continue
			}
			a, b := m.device(da), m.device(db)
			corr := Correspondence(a, b, pf)
			for k, p := range a.Pins {
				if p.Net != i {
					continue
				}
				total++
				if j := corr[k]; j >= 0 && b.Pins[j].Net >= 0 {
					tally[b.Pins[j].Net]++
				}
			}
		}
		best, bestN := int32(-1), 0
		for nb, c := range tally {
			if c > bestN || c == bestN && nb < best {
				best, bestN = nb, c
			}
		}
		if best < 0 || 2*bestN < total {
			continue
		}
		vb := m.netB(best)
		if m.partner[vb] >= 0 || !m.active[vb] || !m.fit(va, vb) {
			continue
		}
		if commit {
			m.commitPair(va, vb, Vote, 0, float64(bestN)/float64(total))
		} else {
			m.pair(va, vb, Vote, 0, float64(bestN)/float64(total))
		}
		n++
	}
	return n
}

// coupledNet returns the placeholder net that stands for an inductor in
// the mutual inductances that name it, -1 without one.
func (m *matcher) coupledNet(v int32) int32 {
	dev := m.device(v)
	n := len(dev.Pins)
	if n == 0 || dev.Pins[n-1].Role != elab.RoleCoupled {
		return -1
	}
	if m.isA(v) {
		return m.netA(dev.Pins[n-1].Net)
	}
	return m.netB(dev.Pins[n-1].Net)
}

// coupledNets pairs the placeholder nets of the inductors as the inductors
// are paired, whatever matching made of them: a mutual inductance is the
// same when it couples the same inductors (REQ-CMP-047).
func (m *matcher) coupledNets() {
	each := func(f func(v, net int32)) {
		for v := int32(0); v < m.nda+m.nna+m.ndb; v++ {
			if !m.isNet(v) {
				if n := m.coupledNet(v); n >= 0 {
					f(v, n)
				}
			}
		}
	}
	each(func(_, n int32) {
		if p := m.partner[n]; p >= 0 {
			m.partner[n], m.partner[p] = -1, -1
		}
	})
	each(func(v, n int32) {
		if w := m.partner[v]; m.isA(v) && w >= 0 {
			if o := m.coupledNet(w); o >= 0 {
				m.pair(n, o, Topology, 2, 1)
			}
		}
	})
}

func (m *matcher) result() *Result {
	for pass := 0; pass < 4; pass++ {
		k := m.vote(false)
		m.st.Votes += k
		if k == 0 {
			break
		}
	}
	m.coupledNets()
	// A partial pair whose terminals all landed on counterpart nets in the
	// end is a pair by connectivity; only the others depend on the
	// heuristic.
	pf := m.partnerFn(true)
	m.st.Heuristic = 0
	for i := int32(0); i < m.nda; i++ {
		p := m.partner[i]
		if p < 0 {
			continue
		}
		switch m.method[i] {
		case Partial:
			if sc := Score(m.device(i), m.device(p), pf); sc >= 1 {
				m.method[i], m.method[p], m.score[i], m.score[p] = Topology, Topology, 1, 1
			} else {
				m.score[i], m.score[p] = sc, sc
				m.st.Heuristic++
			}
		case TieBreak:
			m.st.Heuristic++
		}
	}
	r := &Result{Stats: m.st}
	r.DevA = make([]int32, m.nda)
	r.DevMethod = make([]Method, m.nda)
	r.DevClass = make([]int32, m.nda)
	r.DevScore = make([]float64, m.nda)
	r.DevB = make([]int32, m.ndb)
	for i := int32(0); i < m.nda; i++ {
		p := m.partner[i]
		r.DevA[i] = -1
		if p >= 0 {
			r.DevA[i] = m.local(p)
			r.DevMethod[i], r.DevClass[i], r.DevScore[i] = m.method[i], m.csize[i], m.score[i]
		}
	}
	for i := int32(0); i < m.ndb; i++ {
		p := m.partner[m.devB(i)]
		r.DevB[i] = -1
		if p >= 0 {
			r.DevB[i] = m.local(p)
		}
	}
	r.NetA = make([]int32, m.nna)
	r.NetMethod = make([]Method, m.nna)
	r.NetClass = make([]int32, m.nna)
	r.ActiveA = make([]bool, m.nna)
	for i := int32(0); i < m.nna; i++ {
		v := m.netA(i)
		r.ActiveA[i] = m.active[v]
		r.NetA[i] = -1
		if p := m.partner[v]; p >= 0 {
			r.NetA[i] = m.local(p)
			r.NetMethod[i], r.NetClass[i] = m.method[v], m.csize[v]
		}
	}
	r.NetB = make([]int32, m.nnb)
	r.ActiveB = make([]bool, m.nnb)
	for i := int32(0); i < m.nnb; i++ {
		v := m.netB(i)
		r.ActiveB[i] = m.active[v]
		r.NetB[i] = -1
		if p := m.partner[v]; p >= 0 {
			r.NetB[i] = m.local(p)
		}
	}
	m.near = nil
	r.ClosestA = m.closest(0, m.nda, true)
	r.ClosestB = m.closest(m.nda+m.nna, m.ndb, false)
	return r
}

// closest finds, for each unpaired device, the most similar unpaired
// device of the other side.
func (m *matcher) closest(base, n int32, fromA bool) []int32 {
	out := make([]int32, n)
	pf := m.partnerFn(fromA)
	for i := int32(0); i < n; i++ {
		out[i] = -1
		v := base + i
		if m.partner[v] >= 0 {
			continue
		}
		best := cand{a: -1, b: -1}
		for _, w := range m.candidates(v, fromA) {
			s := Score(m.device(v), m.device(w), pf)
			c := cand{a: v, b: w, score: s, dist: m.gap(v, w)}
			if s > 0 && (best.b < 0 || c.score > best.score || c.score == best.score && (c.dist < best.dist || c.dist == best.dist && c.b < best.b)) {
				best = c
			}
		}
		if best.b >= 0 {
			out[i] = m.local(best.b)
		}
	}
	return out
}
