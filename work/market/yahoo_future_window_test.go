package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestYahooCMEFutureMinWindow(t *testing.T) {
	const (
		minWant = int64(7*86400 + 300) // > 7d+60s threshold with clock-skew buffer
		max1m   = int64(8 * 86400)     // Yahoo returns HTTP 422 on 1m past 8 days
	)
	var mu sync.Mutex
	var reqs []struct {
		iv   string
		span int64
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		iv := r.URL.Query().Get("interval")
		p1, _ := strconv.ParseInt(r.URL.Query().Get("period1"), 10, 64)
		p2, _ := strconv.ParseInt(r.URL.Query().Get("period2"), 10, 64)
		mu.Lock()
		reqs = append(reqs, struct {
			iv   string
			span int64
		}{iv, p2 - p1})
		mu.Unlock()
		step := int64(900)
		if iv == "1m" {
			step = 60
		}
		last := (p2 - step) / step * step
		var tsList, os, hs, ls, cs, vs string
		for i := 4; i >= 0; i-- {
			if tsList != "" {
				tsList += ","
				os += ","
				hs += ","
				ls += ","
				cs += ","
				vs += ","
			}
			tsList += strconv.FormatInt(last-int64(i)*step, 10)
			os += "3570"
			hs += "3576"
			ls += "3568"
			cs += "3575"
			vs += "100"
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"exchangeTimezoneName":"America/New_York","dataGranularity":%q},"timestamp":[%s],"indicators":{"quote":[{"open":[%s],"high":[%s],"low":[%s],"close":[%s],"volume":[%s]}]}}],"error":null}}`, iv, tsList, os, hs, ls, cs, vs)
	}))
	defer srv.Close()

	y := Yahoo{HTTP: srv.Client(), Base: srv.URL, Every: 10 * time.Millisecond}

	// 15m single request
	bars, err := y.Klines(context.Background(), "CME:GC", "15m", 0, 5)
	if err != nil {
		t.Fatalf("Klines 15m: %v", err)
	}
	mu.Lock()
	if len(bars) != 5 || len(reqs) != 1 || reqs[0].span < minWant {
		t.Fatalf("Klines 15m: bars=%d reqs=%+v (want span >= %ds)", len(bars), reqs, minWant)
	}
	reqs = nil
	mu.Unlock()

	// 1m single request must stay > 7d+5m (not clamped back by yi.span=7d) and < 8d
	bars, err = y.Klines(context.Background(), "CME:GC", "1m", 0, 5)
	if err != nil {
		t.Fatalf("Klines 1m: %v", err)
	}
	mu.Lock()
	if len(bars) != 5 || len(reqs) != 1 || reqs[0].span < minWant || reqs[0].span >= max1m {
		t.Fatalf("Klines 1m: bars=%d reqs=%+v (want %d <= span < %d)", len(bars), reqs, minWant, max1m)
	}
	reqs = nil
	mu.Unlock()

	// 1m multi-page pagination must keep full non-floor chunks in [minWant, max1m)
	_, err = y.Klines(context.Background(), "CME:GC", "1m", 0, 10000)
	if err != nil {
		t.Fatalf("Klines 1m paged: %v", err)
	}
	mu.Lock()
	if len(reqs) < 2 {
		t.Fatalf("Klines 1m paged: expected >= 2 requests, got %d", len(reqs))
	}
	for i := range len(reqs) - 1 { // final chunk may be clipped at floor
		if reqs[i].span < minWant || reqs[i].span >= max1m {
			t.Errorf("Klines 1m page %d span=%ds, want [%d, %d)", i, reqs[i].span, minWant, max1m)
		}
	}
	reqs = nil
	mu.Unlock()

	// Stream for 15m and 1m
	for _, iv := range []string{"15m", "1m"} {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			_ = y.Stream(ctx, "CME:GC", iv, func(Bar, bool, int64) {
				mu.Lock()
				n := len(reqs)
				mu.Unlock()
				if n >= 2 {
					cancel()
				}
			})
		}()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatalf("Stream %s timed out", iv)
		}
		mu.Lock()
		if len(reqs) < 2 {
			t.Fatalf("Stream %s: expected >= 2 polls, got %d", iv, len(reqs))
		}
		for i, req := range reqs {
			if req.span < minWant || (iv == "1m" && req.span >= max1m) {
				t.Errorf("Stream %s poll %d span=%ds out of bounds", iv, i, req.span)
			}
		}
		reqs = nil
		mu.Unlock()
	}
}
