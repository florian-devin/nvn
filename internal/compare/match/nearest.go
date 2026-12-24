package match

import (
	"cmp"
	"slices"
)

// nearestDevices is the number of candidates looked at on each side of a
// device in the order of parameters.
const nearestDevices = 32

// spreadDevices is the same for the candidates taken by rank.
const spreadDevices = 4

type sideLabel struct {
	a     bool // side A
	label uint64
}

// sized is a device and what orders it.
type sized struct {
	key sizeKey
	v   int32
}

// nearest returns unpaired devices of the other side with the label of v
// whose parameters come next to its own, and the device of the same name.
func (m *matcher) nearest(v int32) []int32 {
	if m.near == nil {
		names := m.sizeNamesByLabel()
		m.near = map[sideLabel][]sized{}
		for w := int32(0); w < m.nda+m.nna+m.ndb; w++ {
			if !m.isNet(w) && m.partner[w] < 0 {
				k := sideLabel{m.isA(w), m.label[w]}
				m.near[k] = append(m.near[k], sized{sizeOf(m.device(w), names[m.label[w]]), w})
			}
		}
		m.nearNames = names
		for _, l := range m.near {
			slices.SortFunc(l, func(x, y sized) int {
				return cmp.Or(x.key.compare(y.key), cmp.Compare(x.v, y.v))
			})
		}
	}
	k := sideLabel{m.isA(v), m.label[v]}
	list, own := m.near[sideLabel{!k.a, k.label}], m.near[k]
	key := sizeOf(m.device(v), m.nearNames[k.label])
	byKey := func(x sized, key sizeKey) int { return x.key.compare(key) }
	// Devices with equal parameters are spread over their counterparts by
	// their rank, so that they do not all compete for the same ones.
	at, _ := slices.BinarySearchFunc(list, key, byKey)
	first, _ := slices.BinarySearchFunc(own, key, byKey)
	rank, _ := slices.BinarySearchFunc(own, v, func(x sized, v int32) int {
		return cmp.Or(byKey(x, key), cmp.Compare(x.v, v))
	})
	last, _ := slices.BinarySearchFunc(list, key, func(x sized, key sizeKey) int {
		return cmp.Or(byKey(x, key), -1)
	})
	mid := min(last, at+rank-first)
	var out []int32
	from, to := max(0, mid-nearestDevices), min(len(list), mid+nearestDevices)
	for _, x := range list[from:to] {
		out = append(out, x.v)
	}
	// So are devices smaller or larger than all of the other side: they
	// also get the devices of the same rank among all.
	if len(own) > 0 {
		at := rank * len(list) / len(own)
		for i := max(0, at-spreadDevices); i < min(len(list), at+spreadDevices); i++ {
			if i < from || i >= to {
				out = append(out, list[i].v)
			}
		}
	}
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
