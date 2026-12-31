package main

import (
	"math"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"candle/market"
)

func TestIsBlockedIPIncludesCGNATAndMappedV6(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.10",
		"169.254.169.254", "100.64.0.1", "100.127.255.254",
		"0.0.0.0", "224.0.0.1", "::1", "::ffff:127.0.0.1", "::ffff:100.64.0.10",
	}
	for _, s := range blocked {
		if !isBlockedIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be blocked", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "100.63.255.254", "100.128.0.1", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if isBlockedIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be allowed", s)
		}
	}
}

func TestScriptFileNameBlocksWindowsDevices(t *testing.T) {
	for _, bad := range []string{"CON.pine", "nul.pine", "COM1.pine", "LPT9.extra.pine", "../evil.pine", ".hidden.pine", "bad.txt"} {
		if scriptFileName(bad) {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
	for _, good := range []string{"ApexSMC.pine", "my_ind-v2.pine", "console.pine"} {
		if !scriptFileName(good) {
			t.Errorf("expected %q to be accepted", good)
		}
	}
}

func TestFootprintCacheSanitizesColons(t *testing.T) {
	a := testApp()
	a.icons.dir = t.TempDir()
	p := a.footprintCache("MT5:GOLD", 60_000, 0.1)
	base := filepath.Base(p)
	if strings.Contains(base, ":") {
		t.Fatalf("footprint cache filename still contains colon: %q", base)
	}
	if _, _, ok := readFootprintCache(p, 0, 0.1); ok {
		t.Fatal("readFootprintCache accepted ivMs == 0")
	}
}

func TestDepthColumnGuardsInvalidInputsAndLargeSpan(t *testing.T) {
	b := &market.Book{Bids: map[float64]float64{100: 5}, Asks: map[float64]float64{101: 6}}
	if c := depthColumn(b, 100.5, 0, 1000); len(c.q) != 0 {
		t.Fatalf("expected empty column for step=0, got %+v", c)
	}
	if c := depthColumn(b, math.NaN(), 0.1, 1000); len(c.q) != 0 {
		t.Fatalf("expected empty column for NaN mid, got %+v", c)
	}
	if c := depthColumn(b, 1000, 0.0001, 1000); c.hi-c.lo+1 > heatMaxRows {
		t.Fatalf("column exceeded heatMaxRows: %d", c.hi-c.lo+1)
	}
}

func TestStreamlinedSupportedMarkets(t *testing.T) {
	keep := []string{
		"MT5:GOLD", "BYBIT:BTCUSDT", "GATE:BTC_USDT.P", "BTCUSDT",
		"CME:GC", "CME:MGC", "CME:SI", "CME:CL", "CME:MCL", "CME:NG", "CME:HG",
		"FX:EURUSD", "FX:USDINR", "TVC:DXY",
		"NSE:NIFTY", "NSE:BANKNIFTY", "BSE:SENSEX", "NSE:RELIANCE",
	}
	for _, s := range keep {
		if !isSupportedAppMarket(s) {
			t.Errorf("expected %s to be kept", s)
		}
	}
	drop := []string{
		"US:AAPL", "TVC:SPX", "TVC:DAX", "TVC:UKX", "TVC:NI225", "CBOE:VIX",
		"CME:ES", "CME:NQ", "CME:YM", "SSE:000001", "HKEX:00700", "OANDA:EUR_USD",
		"EXNESS:EURUSD", "BQ:EURUSD", "BIQUOTE:EURUSD", "PSX:KSE100", "MOEX:IMOEX",
	}
	for _, s := range drop {
		if isSupportedAppMarket(s) {
			t.Errorf("expected %s to be filtered out", s)
		}
	}
}

func TestMT5IndexPathWordBoundaries(t *testing.T) {
	for _, nonIdx := range []string{`EQUITIES\INDIA\RELIANCE`, `STOCKS\INDUSTRY`, `INDIVIDUAL\FOO`} {
		if isMT5IndexPath(nonIdx) {
			t.Errorf("expected %q NOT to match index path", nonIdx)
		}
	}
	for _, idx := range []string{`INDICES\US30`, `INDEX\SPX`, `CFD\IND\GER40`} {
		if !isMT5IndexPath(idx) {
			t.Errorf("expected %q to match index path", idx)
		}
	}
}

func TestIndicatorDialogKeepsScrollOnLegendRevisionTick(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)
	a.indList = true
	a.publishUI()
	tt.Frame()
	tt.Frame()
	if a.indKindsScroll == nil {
		t.Fatal("indKindsScroll not initialized")
	}
	// Scroll halfway down inside ind-kinds via TrackScroll's ScrollState.
	if a.indKindsScroll.MaxY() <= 0 {
		t.Fatalf("expected ind-kinds to be scrollable, got MaxY=%v", a.indKindsScroll.MaxY())
	}
	a.indKindsScroll.ScrollTo(0, 320)
	tt.Frame()
	tt.Frame()
	before := a.indKindsScroll.Y()
	if before < 300 {
		t.Fatalf("expected ind-kinds to scroll down, got Y=%v (MaxY=%v)", before, a.indKindsScroll.MaxY())
	}
	// Background request.security tick bumps legendRevision on the active cell.
	a.cell.legendRevision.Update(func(v uint64) uint64 { return v + 1 })
	tt.Frame()
	tt.Frame()
	if after := a.indKindsScroll.Y(); after != before {
		t.Fatalf("legendRevision tick reset indicator scroll from %v to %v", before, after)
	}
	// Even a catalog rebuild (e.g. starring a favorite) preserves scroll offset.
	a.toggleFavKind(indKinds[0].key)
	tt.Frame()
	tt.Frame()
	if after := a.indKindsScroll.Y(); after != before {
		t.Fatalf("favorite toggle reset indicator scroll from %v to %v", before, after)
	}
}
