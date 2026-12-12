package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"slices"
	"sync"
	"text/tabwriter"
	"time"

	"functions-microvms-benchmarking/workload"
)

type trial struct {
	Time      time.Time `json:"time"`
	Platform  string    `json:"platform"`
	Test      string    `json:"test"`
	Param     string    `json:"param,omitempty"`
	LatencyMs float64   `json:"latencyMs"`
	ComputeMs float64   `json:"computeMs"`
	APIMs     float64   `json:"apiMs,omitempty"`
	InitMs    float64   `json:"initMs,omitempty"`
	DBMs      float64   `json:"dbMs,omitempty"`
	Count     int       `json:"count"`
	StateKept *bool     `json:"stateKept,omitempty"`
	VM        string    `json:"vm,omitempty"`
	IDBefore  string    `json:"idBefore,omitempty"`
	IDAfter   string    `json:"idAfter,omitempty"`
	Error     string    `json:"error,omitempty"`
}

func (t *trial) set(latency time.Duration, res workload.Response, err error) {
	t.Time = time.Now().UTC()
	t.LatencyMs = ms(latency)
	t.ComputeMs = float64(res.DurationUs) / 1000
	t.DBMs = float64(res.DBUs) / 1000
	t.Count = res.Count
	if err != nil {
		t.Error = err.Error()
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

type recorder struct {
	mu     sync.Mutex
	out    io.Writer
	trials []trial
}

func (r *recorder) add(t trial) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trials = append(r.trials, t)
	if err := json.NewEncoder(r.out).Encode(t); err != nil {
		log.Printf("WARNING: could not write trial: %v", err)
	}
	if t.Error != "" {
		log.Printf("ERROR %s %s %s: %s", t.Platform, t.Test, t.Param, t.Error)
	}
}

type summary struct {
	Platform, Test, Param string
	N, Errors, Kept       int
	P50, P95, P99         float64
	ComputeP50            float64
}

func summarize(trials []trial) []summary {
	type key struct{ platform, test, param string }
	groups := map[key][]trial{}
	var order []key
	for _, t := range trials {
		k := key{t.Platform, t.Test, t.Param}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], t)
	}

	var out []summary
	for _, k := range order {
		s := summary{Platform: k.platform, Test: k.test, Param: k.param}
		var latency, compute []float64
		for _, t := range groups[k] {
			if t.Error != "" {
				s.Errors++
				continue
			}
			s.N++
			latency = append(latency, t.LatencyMs)
			compute = append(compute, t.ComputeMs)
			if t.StateKept != nil && *t.StateKept {
				s.Kept++
			}
		}
		s.P50, s.P95, s.P99 = percentile(latency, 50), percentile(latency, 95), percentile(latency, 99)
		s.ComputeP50 = percentile(compute, 50)
		out = append(out, s)
	}
	return out
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(values))
	return sorted[max(int(math.Ceil(p/100*float64(len(sorted))))-1, 0)]
}

func printSummary(w io.Writer, summaries []summary) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "test\tparam\tplatform\tn\terrors\tp50 ms\tp95 ms\tp99 ms\tcompute p50\tstate kept\t")
	for _, s := range summaries {
		kept := "-"
		if s.Test == "reuse" {
			kept = fmt.Sprintf("%d/%d", s.Kept, s.N)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%.1f\t%.1f\t%.1f\t%.1f\t%s\t\n",
			s.Test, s.Param, s.Platform, s.N, s.Errors, s.P50, s.P95, s.P99, s.ComputeP50, kept)
	}
	tw.Flush()
}
