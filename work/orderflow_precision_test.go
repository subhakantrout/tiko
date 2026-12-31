package main

import (
	"testing"

	"candle/market"
)

func TestFootprintPrecisionValueAreaStacksAndAuctions(t *testing.T) {
	// 5 contiguous price rows: 3 consecutive bullish stacked imbalances
	// (rows 101, 102, 103), zero-diagonal imbalance at 101 (below bid 0),
	// unfinished auction at BOTH extremes (bid>0 && ask>0 at 100 and 104).
	b := &fpBar{rows: map[int64]fpRow{
		100: {Bid: 0, Ask: 10},  // finished low (zero bid)
		101: {Bid: 5, Ask: 40},  // zero-diag buyHot (below bid 0, ask 40)
		102: {Bid: 4, Ask: 30},  // buyHot (30 >= 3*5)
		103: {Bid: 3, Ask: 25},  // buyHot (25 >= 3*4)
		104: {Bid: 12, Ask: 5},  // unfinished high (both sides > 0), not buyHot (5 < 3*3)
	}}
	lv, poc := b.levelsCachedOpts(1, 3, 0)
	if len(lv) != 5 || lv[poc].key != 101 {
		t.Fatalf("poc wrong: len=%d poc=%d (key=%d)", len(lv), poc, lv[poc].key)
	}
	if !lv[1].buyHot || !lv[2].buyHot || !lv[3].buyHot {
		t.Fatalf("expected 3 consecutive buyHot rows: %+v", lv)
	}
	if len(b.cachedStacks) != 1 || !b.cachedStacks[0].bull || b.cachedStacks[0].low != 1 || b.cachedStacks[0].high != 3 {
		t.Fatalf("expected 1 bull stack [1..3], got %+v", b.cachedStacks)
	}
	if b.cachedUnfLo {
		t.Fatal("row 100 has Bid=0, should be finished low")
	}
	if !b.cachedUnfHi {
		t.Fatal("row 104 has Bid>0 and Ask>0, should be unfinished high")
	}
	// Total vol = 10 + 45 + 34 + 28 + 17 = 134; 70% = 93.8.
	// POC (101) = 45 -> expand up (102+103=62) vs down (100=10) -> add 102 (79), 103 (107 >= 93.8).
	if b.cachedVAL != 1 || b.cachedVAH != 3 {
		t.Fatalf("value area = [%d..%d], want [1..3]", b.cachedVAL, b.cachedVAH)
	}
}

func TestOrderflowDataTiersAndBybitRouting(t *testing.T) {
	a := testApp()
	if _, ok := a.tradesOf("BYBIT:BTCUSDT"); !ok {
		t.Fatal("BYBIT:BTCUSDT should now support Tier 1 tradesOf")
	}
	if _, ok := a.booksOf("BYBIT:BTCUSDT"); !ok {
		t.Fatal("BYBIT:BTCUSDT should now support Tier 2 booksOf")
	}
	if _, ok := a.tradesOf("BYBIT:BTCUSDT.P"); !ok {
		t.Fatal("BYBIT:BTCUSDT.P should now support Tier 1 tradesOf")
	}
	if _, ok := a.booksOf("BYBIT:BTCUSDT.P"); !ok {
		t.Fatal("BYBIT:BTCUSDT.P should now support Tier 2 booksOf")
	}
	for _, tc := range []struct {
		sym, want string
	}{
		{"BTCUSDT", "T2"},
		{"BYBIT:BTCUSDT", "T2"},
		{"GATE:BTC_USDT.P", "T2"},
		{"CME:GC", "T0"},
		{"FX:EURUSD", "T0"},
		{"NSE:NIFTY", "T0"},
		{"MT5:GOLD", "T1·BBO"},
	} {
		got, _ := a.orderflowTier(tc.sym)
		if got != tc.want {
			t.Errorf("orderflowTier(%q) = %q, want %q", tc.sym, got, tc.want)
		}
	}
	// Verify all 4 footprint display modes render cleanly on both dark & light themes.
	for _, mode := range []string{"", "delta", "volume", "profile"} {
		for _, dark := range []bool{false, true} {
			set := defaultSettings()
			set.Chart.Type = "footprint"
			set.Chart.FPMode = mode
			if dark {
				set.Chart.Theme = "dark"
			} else {
				set.Chart.Theme = "light"
			}
			app := testAppFrom(set)
			app.fp = newFootprint(app.gen, 10)
			last := app.bars[len(app.bars)-1]
			app.fp.add([]market.Trade{
				{ID: 1, T: last.T + 10, Price: last.L + 10, Qty: 5, Buy: true},
				{ID: 2, T: last.T + 20, Price: last.L + 20, Qty: 30, Buy: true},
				{ID: 3, T: last.T + 30, Price: last.L + 30, Qty: 4, Buy: false},
				{ID: 4, T: last.T + 40, Price: last.L + 40, Qty: 25, Buy: true},
			}, app.bars, app.intervalMs())
			app.fp.cover(last.T - 1)
			app.view.spacing = 80
			tt := newTester(app, dark)
			tt.Frame()
		}
	}
}
