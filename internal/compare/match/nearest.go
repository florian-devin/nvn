package match

import (
	"cmp"
	"slices"
	"strings"

	"github.com/florian-devin/nvn/internal/elab"
)

// nearestDevices is the number of candidates looked at on each side of a
// device in the order of parameters.
const nearestDevices = 32

type sideLabel struct {
	a     bool // side A
	label uint64
}

// nearest returns unpaired devices of the other side with the label of v
// whose parameters come next to its own, and the device of the same name.
func (m *matcher) nearest(v int32) []int32 {
	if m.near == nil {
		m.near = map[sideLabel][]int32{}
		for w := int32(0); w < m.nda+m.nna+m.ndb; w++ {
			if !m.isNet(w) && m.partner[w] < 0 {
				k := sideLabel{m.isA(w), m.label[w]}
				m.near[k] = append(m.near[k], w)
			}
		}
		for _, l := range m.near {
			slices.SortFunc(l, func(x, y int32) int {
				return cmp.Or(compareParams(m.device(x), m.device(y)), cmp.Compare(x, y))
			})
		}
	}
	k := sideLabel{m.isA(v), m.label[v]}
	list, own := m.near[sideLabel{!k.a, k.label}], m.near[k]
	byParams := func(w, v int32) int { return compareParams(m.device(w), m.device(v)) }
	// Devices with equal parameters are spread over their counterparts by
	// their rank, so that they do not all compete for the same ones.
	at, _ := slices.BinarySearchFunc(list, v, byParams)
	first, _ := slices.BinarySearchFunc(own, v, byParams)
	rank, _ := slices.BinarySearchFunc(own, v, func(w, v int32) int {
		return cmp.Or(byParams(w, v), cmp.Compare(w, v))
	})
	last, _ := slices.BinarySearchFunc(list, v, func(w, v int32) int {
		return cmp.Or(byParams(w, v), -1)
	})
	mid := min(last, at+rank-first)
	out := slices.Clone(list[max(0, mid-nearestDevices):min(len(list), mid+nearestDevices)])
	if w, ok := m.namesake(v); ok && m.partner[w] < 0 && m.label[w] == m.label[v] && !slices.Contains(out, w) {
		out = append(out, w)
	}
	return out
}

// namesake returns the B device with the name of an A device.
func (m *matcher) namesake(v int32) (int32, bool) {
	if nm := m.name(v); m.isA(v) && nm != "" {
		w, ok := m.nameB[nm]
		return w, ok
	}
	return -1, false
}

// compareParams orders devices by the names and values of their
// parameters.
func compareParams(x, y *elab.Device) int {
	return slices.CompareFunc(x.Params, y.Params, func(p, q elab.Param) int {
		c := cmp.Or(strings.Compare(p.Name, q.Name), cmp.Compare(p.Value.Num, q.Value.Num))
		if c == 0 && (!p.Value.IsNum || !q.Value.IsNum) {
			c = strings.Compare(p.Value.Raw, q.Value.Raw)
		}
		return c
	})
}
