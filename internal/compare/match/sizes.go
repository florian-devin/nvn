package match

import (
	"cmp"
	"math"
	"slices"

	"github.com/florian-devin/nvn/internal/elab"
)

// Sizes order devices, and the nets around them, by their parameters. They
// only choose which candidates are compared first when there are too many to
// compare them all: distance and explore decide between those.

// sizeNames is the number of parameters that order devices.
const sizeNames = 4

type sizeKey [sizeNames]float64

func (k sizeKey) compare(o sizeKey) int { return slices.Compare(k[:], o[:]) }

// firstNames are the parameters that say most about a device, in order.
var firstNames = []string{"w", "l", "nf", "m", "r", "c", "area"}

// junctionNames are left out: extraction computes them, and they are
// exchanged with the drain and the source.
var junctionNames = []string{"ad", "as", "pd", "ps", "nrd", "nrs"}

// sizeParams returns the parameters that order the devices of a label, given
// some devices of each side: numbers that are compared and that both sides
// have.
func (m *matcher) sizeParams(a, b *elab.Device) []string {
	var out []string
	for i := range a.Params {
		p := &a.Params[i]
		if !p.Value.IsNum || slices.Contains(junctionNames, p.Name) || m.skipped(p.Name, a.Model, b.Model) {
			continue
		}
		if slices.ContainsFunc(b.Params, func(q elab.Param) bool { return q.Name == p.Name && q.Value.IsNum }) {
			out = append(out, p.Name)
		}
	}
	rank := func(n string) int {
		if i := slices.Index(firstNames, n); i >= 0 {
			return i
		}
		return len(firstNames)
	}
	slices.SortStableFunc(out, func(x, y string) int { return cmp.Compare(rank(x), rank(y)) })
	return out[:min(len(out), sizeNames)]
}

// sizeOf returns the values of the named parameters, as logarithms rounded
// enough to hide the last digits of a printed number.
func sizeOf(d *elab.Device, names []string) sizeKey {
	var k sizeKey
	for i, n := range names {
		for j := range d.Params {
			if p := &d.Params[j]; p.Name == n && p.Value.IsNum {
				k[i] = math.Round(math.Log(math.Abs(p.Value.Num)+1e-30)*1e6) / 1e6
			}
		}
	}
	return k
}

// sizeNamesByLabel returns sizeParams for the labels that unpaired devices
// of both sides have, taken from the first one of each side.
func (m *matcher) sizeNamesByLabel() map[uint64][]string {
	first := map[uint64]*elab.Device{}
	for v := int32(0); v < m.nda; v++ {
		if m.partner[v] < 0 && first[m.label[v]] == nil {
			first[m.label[v]] = m.device(v)
		}
	}
	out := map[uint64][]string{}
	for i := int32(0); i < m.ndb; i++ {
		v := m.devB(i)
		if m.partner[v] >= 0 {
			continue
		}
		a := first[m.label[v]]
		if _, ok := out[m.label[v]]; !ok && a != nil {
			out[m.label[v]] = m.sizeParams(a, m.device(v))
		}
	}
	return out
}

// netSizes gives every unpaired net a number made of the parameters of the
// devices around it, up to those one net further. Nets with the same
// profile and the same devices around them have the same number. Large nets
// are not followed: a difference anywhere on them would change the number of
// all their neighbours.
func (m *matcher) netSizes() []float64 {
	names := m.sizeNamesByLabel()
	n := int32(len(m.cls))
	own, sum := make([]float64, n), make([]float64, n)
	weight := func(h uint64) float64 { return 0.5 + float64(splitmix(h)>>11)/(1<<53) }
	for v := int32(0); v < n; v++ {
		if m.isNet(v) || m.partner[v] >= 0 {
			continue
		}
		k := sizeOf(m.device(v), names[m.label[v]])
		for i, x := range k {
			own[v] += x * weight(m.label[v]+uint64(i))
		}
	}
	around := func(v int32, of []float64) float64 {
		t := 0.0
		for _, e := range m.adj[m.adjStart[v]:m.adjStart[v+1]] {
			if m.partner[e.to] < 0 && m.degree(e.to) <= crowd {
				t += of[e.to] * weight(e.mix)
			}
		}
		return t
	}
	for pass := 0; pass < 2; pass++ {
		for v := int32(0); v < n; v++ {
			if m.isNet(v) && m.partner[v] < 0 {
				sum[v] = around(v, own)
			}
		}
		if pass == 1 {
			break
		}
		for v := int32(0); v < n; v++ {
			if !m.isNet(v) && m.partner[v] < 0 && m.degree(v) > 0 {
				sum[v] = own[v] + 0.3*around(v, sum)
			}
		}
		for v := int32(0); v < n; v++ {
			if !m.isNet(v) {
				own[v] = sum[v]
			}
		}
	}
	return sum
}
