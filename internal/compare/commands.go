package compare

import "strings"

// maxAlignCells bounds the table of alignCommands; longer lists are
// aligned greedily.
const maxAlignCells = 4 << 20

// alignCommands pairs the definitions of a cumulative option of the two
// sides in reading order (REQ-CMP-104). Equal commands are paired along a
// longest common subsequence; between them, commands with the same first
// word are paired in order, as one command with other arguments. The
// others stand alone, nil on the other side.
func alignCommands(a, b []settingDef) [][2]*settingDef {
	fold := false
	for _, l := range [][]settingDef{a, b} {
		for i := range l {
			fold = fold || l[i].dialect.SpiceFamily()
		}
	}
	texts := func(l []settingDef) []string {
		out := make([]string, len(l))
		for i := range l {
			out[i] = commandText(l[i].value.Raw, fold)
		}
		return out
	}
	ta, tb := texts(a), texts(b)
	var out [][2]*settingDef
	// gap adds the commands between two equal ones.
	gap := func(i, n, j, m int) {
		for ; i < n; i++ {
			k := j
			for k < m && firstWord(tb[k]) != firstWord(ta[i]) {
				k++
			}
			if k == m {
				out = append(out, [2]*settingDef{&a[i], nil})
				continue
			}
			for ; j < k; j++ {
				out = append(out, [2]*settingDef{nil, &b[j]})
			}
			out = append(out, [2]*settingDef{&a[i], &b[k]})
			j = k + 1
		}
		for ; j < m; j++ {
			out = append(out, [2]*settingDef{nil, &b[j]})
		}
	}
	i, j := 0, 0
	for _, p := range commonSubsequence(ta, tb) {
		gap(i, p[0], j, p[1])
		out = append(out, [2]*settingDef{&a[p[0]], &b[p[1]]})
		i, j = p[0]+1, p[1]+1
	}
	gap(i, len(a), j, len(b))
	return out
}

func firstWord(s string) string {
	w, _, _ := strings.Cut(s, " ")
	return strings.ToLower(w)
}

// commonSubsequence returns the index pairs of a longest common
// subsequence of a and b, or of a common subsequence when the lists are
// too long for the table.
func commonSubsequence(a, b []string) [][2]int {
	var out [][2]int
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		out = append(out, [2]int{start, start})
		start++
	}
	ea, eb := len(a), len(b)
	for ea > start && eb > start && a[ea-1] == b[eb-1] {
		ea, eb = ea-1, eb-1
	}
	n, m := ea-start, eb-start
	switch {
	case n == 0 || m == 0:
	case n > maxAlignCells/m:
		// Each command takes the next equal one of b.
		at := map[string][]int{}
		for j := start; j < eb; j++ {
			at[b[j]] = append(at[b[j]], j)
		}
		next := start
		for i := start; i < ea; i++ {
			l := at[a[i]]
			for len(l) > 0 && l[0] < next {
				l = l[1:]
			}
			if len(l) > 0 {
				out = append(out, [2]int{i, l[0]})
				next, l = l[0]+1, l[1:]
			}
			at[a[i]] = l
		}
	default:
		// best[i*(m+1)+j] is the length for a[start+i:ea], b[start+j:eb].
		best := make([]int32, (n+1)*(m+1))
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				at := i*(m+1) + j
				if a[start+i] == b[start+j] {
					best[at] = best[at+m+2] + 1
				} else {
					best[at] = max(best[at+m+1], best[at+1])
				}
			}
		}
		for i, j := 0, 0; i < n && j < m; {
			at := i*(m+1) + j
			switch {
			case a[start+i] == b[start+j]:
				out = append(out, [2]int{start + i, start + j})
				i, j = i+1, j+1
			case best[at+m+1] >= best[at+1]:
				i++
			default:
				j++
			}
		}
	}
	for ; ea < len(a); ea, eb = ea+1, eb+1 {
		out = append(out, [2]int{ea, eb})
	}
	return out
}
