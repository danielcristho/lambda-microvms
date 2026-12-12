package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"functions-microvms-benchmarking/workload"
	"time"
)

func TestSummarize(t *testing.T) {
	yes := true
	var trials []trial
	for i := 100; i >= 1; i-- {
		trials = append(trials, trial{Platform: "microvm", Test: "reuse", LatencyMs: float64(i), StateKept: &yes})
	}
	trials = append(trials, trial{Platform: "microvm", Test: "reuse", LatencyMs: 9999, Error: "boom"})

	got := summarize(trials)
	if len(got) != 1 {
		t.Fatalf("got %d groups", len(got))
	}
	s := got[0]
	if s.N != 100 || s.Errors != 1 || s.Kept != 100 || s.P50 != 50 || s.P95 != 95 || s.P99 != 99 {
		t.Fatalf("%+v", s)
	}
	var sb strings.Builder
	printSummary(&sb, got)
	if !strings.Contains(sb.String(), "100/100") {
		t.Fatal(sb.String())
	}
}

func TestPercentileSmall(t *testing.T) {
	if percentile(nil, 50) != 0 || percentile([]float64{7}, 99) != 7 {
		t.Fatal("bad percentile")
	}
}

func TestParseInitMs(t *testing.T) {
	if got := parseInitMs("REPORT RequestId: x\tDuration: 1.2 ms\tInit Duration: 45.67 ms\t"); got != 45.67 {
		t.Fatal(got)
	}
	if got := parseInitMs("REPORT Duration: 1.2 ms"); got != 0 {
		t.Fatal(got)
	}
}

func TestCallUntilReady(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-aws-proxy-auth") != "tok" || string(body) != `{"iterations":7}` {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"instanceId":"a","count":1}`)
	}))
	defer srv.Close()

	v := &vm{microvms: &microvms{http: srv.Client()}, url: srv.URL, token: "tok"}
	res, err := v.callUntilReady(t.Context(), workload.Request{Iterations: 7})
	if err != nil || res.InstanceID != "a" || n.Load() != 3 {
		t.Fatalf("%+v %v after %d calls", res, err, n.Load())
	}
}

func TestBatch(t *testing.T) {
	var n atomic.Int32
	batch(23, 5, func() { n.Add(1) })
	if n.Load() != 23 {
		t.Fatal(n.Load())
	}
}

func TestParseGaps(t *testing.T) {
	if g, err := parseGaps("1m,60m"); err != nil || len(g) != 2 {
		t.Fatal(g, err)
	}
	for _, bad := range []string{"", "x", "1s", "9h"} {
		if _, err := parseGaps(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestPaced(t *testing.T) {
	var n atomic.Int32
	start := time.Now()
	paced(context.Background(), 5, 2, func() { n.Add(1) }) // bursts of 2, 2, 1
	if n.Load() != 5 {
		t.Errorf("ran %d times, want 5", n.Load())
	}
	if d := time.Since(start); d < 700*time.Millisecond {
		t.Errorf("took %s, faster than the rate limit allows", d)
	}
}

func TestCallUntilReadyStopsOnAppError(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "bad", http.StatusBadRequest)
	}))
	defer srv.Close()

	v := &vm{microvms: &microvms{http: srv.Client()}, url: srv.URL}
	if _, err := v.callUntilReady(t.Context(), workload.Request{}); err == nil || n.Load() != 1 {
		t.Fatalf("err %v after %d calls, want an error after 1", err, n.Load())
	}
}
