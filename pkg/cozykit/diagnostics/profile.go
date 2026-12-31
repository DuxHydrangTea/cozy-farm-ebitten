package diagnostics

import (
	"runtime/metrics"
	"slices"
	"time"
)

type Cost struct {
	Samples int   `json:"samples"`
	MeanUS  int64 `json:"mean_us"`
	P95US   int64 `json:"p95_us"`
	MaxUS   int64 `json:"max_us"`
}
type Window struct {
	values  [120]int64
	next, n int
}

func (w *Window) Add(d time.Duration) {
	w.values[w.next] = d.Microseconds()
	w.next = (w.next + 1) % len(w.values)
	w.n = min(w.n+1, len(w.values))
}

func (w *Window) Cost() Cost {
	if w.n == 0 {
		return Cost{}
	}
	scratch := w.values
	v := scratch[:w.n]
	slices.Sort(v)
	var total int64
	for _, us := range v {
		total += us
	}
	return Cost{w.n, total / int64(w.n), v[(w.n*95-1)/100], v[w.n-1]}
}

type PerformanceInfo struct {
	Update    Cost    `json:"update"`
	Draw      Cost    `json:"draw_cpu"`
	FPS       float64 `json:"fps"`
	TPS       float64 `json:"tps"`
	HeapBytes uint64  `json:"heap_bytes"`
	GC        uint64  `json:"gc_cycles"`
	GPUImages int64   `json:"gpu_image_bytes"`
}
type Profiler struct {
	Update, Draw Window
	samples      [2]metrics.Sample
}

// Sample lấy thông số runtime định kỳ, không gọi mỗi khung.
func (p *Profiler) Sample(fps, tps float64, gpu int64) PerformanceInfo {
	p.samples[0].Name = "/memory/classes/heap/objects:bytes"
	p.samples[1].Name = "/gc/cycles/total:gc-cycles"
	metrics.Read(p.samples[:])
	return PerformanceInfo{p.Update.Cost(), p.Draw.Cost(), fps, tps, p.samples[0].Value.Uint64(), p.samples[1].Value.Uint64(), gpu}
}
