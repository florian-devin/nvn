package session

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/florian-devin/nvn/internal/compare"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/parallel"
	"github.com/florian-devin/nvn/internal/query"
	"github.com/florian-devin/nvn/internal/server/api"
	"github.com/florian-devin/nvn/internal/units"
)

// Browse devices (specs/filtering/overview.md#exploring-one-side): the
// devices of one loaded side, elaborated and normalised on the first
// request and kept until the side changes.

// SideDeviceQuery is a listing of the devices of one side.
type SideDeviceQuery struct {
	Q      string
	Sort   string // instance (default), type or model
	Desc   bool
	Offset int
	Limit  int
}

// SideSortKeys are the sort keys of Browse devices.
var SideSortKeys = []string{"instance", "type", "model"}

type sideBrowse struct {
	mu    sync.Mutex
	epoch int
	b     *compare.Browse
	nl    *ir.Netlist
	pool  *parallel.Pool
	perms map[string][]int32
}

// browseOf returns the elaborated side, elaborating it when the side
// changed since the last request.
func (s *Session) browseOf(letter string) (*sideBrowse, int, error) {
	k, err := sideIndex(letter)
	if err != nil {
		return nil, 0, err
	}
	s.mu.Lock()
	sd := s.sides[k]
	if sd.st.State != api.SideLoaded || sd.nl == nil {
		s.mu.Unlock()
		return nil, 0, errorf(409, "API-E-CONFLICT", "load netlist %s first", strings.ToUpper(letter))
	}
	if sd.browse == nil {
		sd.browse = &sideBrowse{epoch: -1}
	}
	sb, epoch, gen, nl, top := sd.browse, sd.epoch, sd.st.Generation, sd.nl, sd.st.Top
	co := s.parseOptions()
	po, err := s.readOptions(sd, &co)
	s.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.epoch != epoch || sb.b == nil {
		sb.b = compare.BrowseSide(nl, co, s.cfg.Pool, top, &po, k)
		sb.nl, sb.epoch, sb.perms, sb.pool = nl, epoch, map[string][]int32{}, s.cfg.Pool
	}
	return sb, gen, nil
}

// SideDevices lists the devices of one side (GET /sides/{a|b}/devices).
func (s *Session) SideDevices(letter string, q SideDeviceQuery) (api.SideDevicePage, error) {
	start := time.Now()
	if q.Sort == "" {
		q.Sort = "instance"
	}
	if err := checkKeys("sort key", q.Sort, SideSortKeys); err != nil {
		return api.SideDevicePage{}, err
	}
	q.Offset, q.Limit = pageLimits(q.Offset, q.Limit)
	sb, gen, err := s.browseOf(letter)
	if err != nil {
		return api.SideDevicePage{}, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	page := api.SideDevicePage{Side: letter, Generation: gen, Offset: q.Offset, Rows: []api.SideDevice{}}
	d := sb.b.Design
	if d.Fatal {
		return page, errorf(422, "CMP-E-FAILED", "%s could not be elaborated: see its diagnostics", strings.ToUpper(letter))
	}
	var pred query.Predicate
	if strings.TrimSpace(q.Q) != "" {
		n, qerr := parseQuery(q.Q, sb.b.Schema())
		page.Error = qerr
		if qerr == nil {
			if pred, err = sb.b.Match(n); err != nil {
				return page, errorf(400, "FLT-E-QUERY", "%v", err)
			}
		}
	}
	perm := sb.perm(q.Sort, q.Desc)
	hits := perm
	if pred != nil {
		shards := parallel.Shards(len(perm), shard)
		parts := make([][]int32, len(shards))
		s.cfg.Pool.For(len(shards), func(si int) {
			var out []int32
			for k := shards[si][0]; k < shards[si][1]; k++ {
				if pred(int(perm[k])) {
					out = append(out, perm[k])
				}
			}
			parts[si] = out
		})
		hits = nil
		for _, p := range parts {
			hits = append(hits, p...)
		}
	}
	page.Total = len(hits)
	for k := q.Offset; k < len(hits) && k < q.Offset+q.Limit; k++ {
		page.Rows = append(page.Rows, sb.row(int(hits[k])))
	}
	page.ElapsedMicros = time.Since(start).Microseconds()
	return page, nil
}

// perm returns the device order of a sort key (sb.mu held).
func (sb *sideBrowse) perm(key string, desc bool) []int32 {
	id := key
	if desc {
		id += ":desc"
	}
	if p, ok := sb.perms[id]; ok {
		return p
	}
	devs := sb.b.Design.Devices
	p := make([]int32, len(devs))
	for i := range p {
		p[i] = int32(i)
	}
	val := func(i int32) string {
		d := &devs[i]
		switch key {
		case "type":
			return query.DeviceType(string(d.Kind))
		case "model":
			return d.Model
		}
		return d.Path
	}
	parallel.SortStable(sb.pool, p, func(x, y int32) bool {
		a, b := val(x), val(y)
		if a == b {
			return devs[x].Path < devs[y].Path
		}
		if desc {
			return a > b
		}
		return a < b
	})
	sb.perms[id] = p
	return p
}

func (sb *sideBrowse) row(i int) api.SideDevice {
	d := sb.b.Design
	dev := &d.Devices[i]
	out := api.SideDevice{ID: i, Path: dev.Path, Type: query.DeviceType(string(dev.Kind)), Model: dev.Model,
		Pins: []api.SidePin{}, Params: []api.SideParam{}}
	for _, p := range dev.Terminals() {
		net := ""
		if p.Net >= 0 {
			net = d.Nets[p.Net].Name
		}
		out.Pins = append(out.Pins, api.SidePin{Role: p.Role, Net: net})
	}
	for _, p := range dev.Params {
		v := p.Value.Raw
		if p.Value.IsNum {
			v = units.Format(p.Value.Num)
		}
		out.Params = append(out.Params, api.SideParam{Name: p.Name, Value: v})
	}
	if len(dev.Origin) > 0 {
		if f, line := fileOf(sb.nl, dev.Origin[0].Loc.String()); f != "" {
			out.Source = f + ":" + strconv.Itoa(line)
		}
	}
	return out
}
