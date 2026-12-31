package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestYahooChartQuoteFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v8/finance/spark":
			// Mirror Yahoo's live behavior: futures omit close, equities include it.
			fmt.Fprint(w, `{
				"GC=F":{"close":[],"chartPreviousClose":3564.2},
				"SI=F":{"close":[],"chartPreviousClose":41.472},
				"AAPL":{"close":[339.98],"chartPreviousClose":343.4}
			}`)
		case "/v8/finance/chart/GC=F":
			fmt.Fprint(w, `{"chart":{"result":[{"meta":{"regularMarketPrice":3572.0,"chartPreviousClose":3564.2,"priceHint":2}}],"error":null}}`)
		case "/v8/finance/chart/SI=F":
			fmt.Fprint(w, `{"chart":{"result":[{"meta":{"regularMarketPrice":42.4,"previousClose":41.472,"priceHint":3}}],"error":null}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	y := Yahoo{HTTP: srv.Client(), Base: srv.URL}
	got, err := y.Quotes(context.Background(), []string{"CME:GC", "CME:SI", "US:AAPL"})
	if err != nil {
		t.Fatalf("Quotes: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d quotes (%+v), want 3", len(got), got)
	}
	byID := map[string]Ticker{}
	for _, q := range got {
		byID[q.Symbol] = q
	}
	if q := byID["CME:GC"]; q.Last != 3572.0 || q.Open != 3564.2 {
		t.Errorf("CME:GC = %+v, want Last=3572 Open=3564.2", q)
	}
	if q := byID["CME:SI"]; q.Last != 42.4 || q.Open != 41.472 {
		t.Errorf("CME:SI = %+v, want Last=42.4 Open=41.472", q)
	}
	if q := byID["US:AAPL"]; q.Last != 339.98 || q.Open != 343.4 {
		t.Errorf("US:AAPL = %+v, want Last=339.98 Open=343.4", q)
	}
}
