package parse

import (
	"bytes"
	"fmt"
	"os"

	"github.com/florian-devin/nvn/internal/detect"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/source"
)

// Costs of the memory model (specs/architecture/performance.md#memory-model),
// measured over the whole comparison of a side (netlist, elaborated design
// and result rows) by the design-growth scaling test.
const (
	costDevice  = 2200
	costNet     = 400
	costPair    = 64 + 4*32 // a capacitance pair with four kept contributors
	costFixed   = 256 << 20
	gzipFactor  = 5 // assumed compression ratio of gzip netlists
	sampleLines = 1 << 14
)

// Estimate is the memory pre-check estimate of a side (REQ-GEN-035).
type Estimate struct {
	Bytes   int64
	Devices int64
	Nets    int64
	Pairs   int64
}

// EstimateMemory estimates the peak memory of loading the given files
// from their sizes and the statements sampled from their first 64 KiB:
// designed devices, nets and capacitance pairs cost what the memory model
// says; parasitic elements cost nothing, since they are not stored.
//
// It is a rough estimate for a warning: the head of a file may not be
// typical of the rest, included files are not known yet, the number of
// nets is taken as 1.5 per device, the devices of a DSPF file as one per
// three *|I records, and the number of capacitance pairs as one per eight
// parasitic capacitors. Devices of a hierarchical netlist are counted
// before flattening.
func EstimateMemory(paths []string, workers int, chunkSize int64) Estimate {
	var e Estimate
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := source.Open(p)
		if err != nil {
			continue
		}
		head, err := f.Head(detect.HeadSize)
		_ = f.Close()
		if err != nil || len(head) == 0 {
			continue
		}
		size := st.Size()
		if source.IsGzip(p) {
			size *= gzipFactor
		}
		extracted := detect.ExtractionBanner(head) || bytes.Contains(head, []byte("*|DSPF"))
		spectre := detect.Detect(head, p).Dialect == ir.Spectre
		var dev, rc, caps, inst int64
		for i, line := range bytes.SplitN(head, []byte("\n"), sampleLines) {
			if i == sampleLines-1 {
				break // the rest of the head
			}
			t := bytes.TrimLeft(line, " \t")
			if len(t) == 0 {
				continue
			}
			if len(t) > 3 && t[0] == '*' && t[1] == '|' && t[2]|0x20 == 'i' && (t[3] == ' ' || t[3] == '(') {
				inst++ // a DSPF instance pin
				continue
			}
			if spectre {
				// Spectre: an instance is "name (nodes) master …", whatever
				// its first letter.
				switch {
				case t[0] == '*' || t[0] == '/' || bytes.IndexByte(t, '(') < 0:
				case bytes.Contains(t, []byte(" capacitor")):
					rc++
					caps++
				case bytes.Contains(t, []byte(" resistor")), bytes.Contains(t, []byte(" inductor")):
					rc++
				default:
					dev++
				}
				continue
			}
			switch t[0] | 0x20 {
			case 'm', 'x', 'd', 'q', 'j':
				dev++
			case 'r', 'l':
				rc++
			case 'c':
				rc++
				caps++
			}
		}
		scale := float64(size) / float64(len(head))
		d := int64(float64(dev) * scale)
		// The instance section of a DSPF file comes last, after the net
		// sections the head samples: its devices are counted from the
		// instance pins of the sections, about three per device.
		if id := int64(float64(inst) * scale / 3); id > d {
			d = id
		}
		if !extracted {
			d += int64(float64(rc) * scale) // designed R, C and L
		} else {
			e.Pairs += int64(float64(caps)*scale) / 8 // capacitors per pair, a guess
		}
		e.Devices += d
		e.Nets += d * 3 / 2
	}
	e.Bytes = costFixed + 2*int64(workers)*chunkSize + e.Devices*costDevice + e.Nets*costNet + e.Pairs*costPair
	return e
}

// precheck raises RES-W-MEMORY when the estimate exceeds 90 % of the
// memory limit.
func (a *assembler) precheck(paths []string) {
	if a.o.MemoryLimit <= 0 {
		return
	}
	e := EstimateMemory(paths, a.o.Pool.Workers(), source.DefaultChunkSize)
	if float64(e.Bytes) > 0.9*float64(a.o.MemoryLimit) {
		a.diags.Addf("RES-W-MEMORY", nil, "estimated peak memory %s exceeds 90 %% of the memory limit %s (%s): about %d devices, %d nets, %d capacitance pairs",
			gib(e.Bytes), gib(a.o.MemoryLimit), a.o.MemoryLimitSource, e.Devices, e.Nets, e.Pairs)
	}
}

func gib(n int64) string { return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30)) }

// SideEstimate is the estimate of one side for nvn estimate (REQ-CLI-028).
type SideEstimate struct {
	Estimate
	Files int   // files that would be read first: entry and folder files
	Size  int64 // their size on disk
	// Expanded is their size once decompressed (gzip counted ×5).
	Expanded int64
}

// EstimateSide estimates the side described by o without parsing it:
// folders are discovered as Load does, then the files are sized and their
// heads sampled by EstimateMemory. Included files are not followed.
func EstimateSide(o Options) SideEstimate {
	o.fill()
	a := newAssembler(&o, &files{o: &o, cache: map[fileKey]*future{}})
	_, all := a.collectEntries()
	var s SideEstimate
	for _, p := range all {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		s.Files++
		s.Size += st.Size()
		if source.IsGzip(p) {
			s.Expanded += st.Size() * gzipFactor
		} else {
			s.Expanded += st.Size()
		}
	}
	s.Estimate = EstimateMemory(all, o.Pool.Workers(), source.DefaultChunkSize)
	return s
}

// peakFactor turns the variable part of the estimate into the expected
// peak heap of a comparison: the measured peak is about 1.2 times the
// memory model, and the head sample counts about 10 % fewer devices, nets
// and pairs than the comparison keeps. TestScalingDesignGrowth checks the
// expected peak against the measured one.
const peakFactor = 1.3

// PeakMemory is the expected peak memory of a comparison that loads every
// side with workers: the fixed cost and the read buffers, counted once
// since the sides are read one after the other, and the devices, nets and
// capacitance pairs of every side with peakFactor.
func PeakMemory(sides []SideEstimate, workers int) int64 {
	var v int64
	for _, s := range sides {
		v += s.Devices*costDevice + s.Nets*costNet + s.Pairs*costPair
	}
	return int64(costFixed) + 2*int64(max(workers, 1))*source.DefaultChunkSize + int64(peakFactor*float64(v))
}

// Memory request of a job (REQ-CLI-028): nvn keeps its heap below 90 % of
// the limit, and the garbage collector needs about a third more than the
// live heap to run without slowing down (measured: a limit 1.25 times
// the peak cost 35 % more time, 1.5 times none).
const (
	requestHeadroom = 1.35
	requestHeapCap  = 0.9
	requestStep     = 512 << 20
)

// RequestMemory is the memory to request for a job whose expected peak is
// peak, rounded up to 512 MiB.
func RequestMemory(peak int64) int64 {
	n := int64(float64(peak) * requestHeadroom / requestHeapCap)
	return (n + requestStep - 1) / requestStep * requestStep
}
