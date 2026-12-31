package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"candle/lang"
	"candle/market"
)

func TestGoldProxyMatching(t *testing.T) {
	wantYes := []string{
		"MT5:GOLD",
		"MT5:GOLD.a",
		"MT5:GOLD#",
		"MT5:GOLDmicro",
		"MT5:XAUUSD",
		"MT5:XAUUSDm",
		"XAUUSD",
		"OANDA:XAUUSD",
		"Oanda:XAUUSD",
		"FX:XAUUSD",
		"Biquote:XAUUSD",
		"EXNESS:XAUUSD",
		"CME:GC",
		"CME:MGC",
		"COMEX:GC",
	}
	for _, sym := range wantYes {
		if !isGoldSymbol(sym) {
			t.Errorf("isGoldSymbol(%q) = false, want true", sym)
		}
	}
	wantNo := []string{
		"",
		"XAUUSDT.P",
		"XAUUSDT",
		"XAUUSDC",
		"BTCUSDT.P",
		"MT5:EURUSD",
		"MT5:SILVER",
		"US:GOLD",
		"NYSE:GOLD",
		"CME:ES",
		"CME:SI",
	}
	for _, sym := range wantNo {
		if isGoldSymbol(sym) {
			t.Errorf("isGoldSymbol(%q) = true, want false", sym)
		}
	}
}

type stubGoldFeed struct {
	market.Feed
	oiSym   string
	liqSym  string
	bookSym string
}

func (s *stubGoldFeed) OpenInterest(_ context.Context, sym string) (market.OpenInterest, error) {
	s.oiSym = sym
	return market.OpenInterest{}, nil
}
func (s *stubGoldFeed) OpenInterestHist(_ context.Context, sym, _ string, _ int64, _ int) ([]market.OpenInterest, error) {
	s.oiSym = sym
	return nil, nil
}
func (s *stubGoldFeed) Klines(_ context.Context, sym, _ string, _ int64, _ int) ([]market.Bar, error) {
	s.oiSym = sym
	return nil, nil
}
func (s *stubGoldFeed) Funding(_ context.Context, sym string) (market.Funding, error) {
	s.oiSym = sym
	return market.Funding{}, nil
}
func (s *stubGoldFeed) FundingHours(_ context.Context, sym string) (float64, error) {
	s.oiSym = sym
	return 8, nil
}
func (s *stubGoldFeed) StreamForceOrders(_ context.Context, sym string, _ func(market.ForceOrder)) error {
	s.liqSym = sym
	return nil
}
func (s *stubGoldFeed) StreamBook(_ context.Context, sym string, _ func(*market.Book)) error {
	s.bookSym = sym
	return nil
}

func TestGoldProxyToggleAndAdapters(t *testing.T) {
	a := testApp()
	a.symbol = "MT5:GOLD"
	if _, ok := a.goldProxySym("MT5:GOLD"); ok {
		t.Fatal("gold proxy should start disabled")
	}
	if a.supportsDerivs("MT5:GOLD") {
		t.Fatal("MT5:GOLD should not claim derivs when proxy is off")
	}
	if hint, ok := perpStatus(a); ok || hint == "" {
		t.Fatalf("perpStatus off = (%q, %v)", hint, ok)
	}
	if a.supportsBook("CME:GC") {
		t.Fatal("CME:GC should not claim book support when proxy is off")
	}

	stub := &stubGoldFeed{}
	pDeriv := proxyDerivSource{src: stub, proxy: goldProxyVenue}
	_, _ = pDeriv.OpenInterest(context.Background(), "MT5:GOLD")
	if stub.oiSym != "XAUUSDT.P" {
		t.Fatalf("proxyDerivSource forwarded %q, want XAUUSDT.P", stub.oiSym)
	}
	pLiq := proxyLiqSource{src: stub, proxy: goldProxyVenue}
	_ = pLiq.StreamForceOrders(context.Background(), "MT5:GOLD", nil)
	if stub.liqSym != "XAUUSDT.P" {
		t.Fatalf("proxyLiqSource forwarded %q, want XAUUSDT.P", stub.liqSym)
	}
	pBook := proxyBookStreamer{src: stub, proxy: goldProxyVenue}
	_ = pBook.StreamBook(context.Background(), "MT5:GOLD", nil)
	if stub.bookSym != "XAUUSDT.P" {
		t.Fatalf("proxyBookStreamer forwarded %q, want XAUUSDT.P", stub.bookSym)
	}

	a.toggleGoldProxy()
	if !a.set.GoldProxy {
		t.Fatal("toggleGoldProxy did not enable GoldProxy")
	}
	if px, ok := a.goldProxySym("MT5:GOLD"); !ok || px != "XAUUSDT.P" {
		t.Fatalf("goldProxySym = (%q, %v)", px, ok)
	}
	if !a.supportsDerivs("MT5:GOLD") || !a.supportsBook("CME:GC") {
		t.Fatal("GoldProxy did not unlock derivs/book for Gold symbols")
	}
	if hint, ok := perpStatus(a); !ok || hint != lang.F("Proxy: %s", "XAUUSDT.P") {
		t.Fatalf("perpStatus on = (%q, %v)", hint, ok)
	}
	if hint, ok := (bookKind{}).status(a); !ok || hint != lang.F("Proxy book %s · Connecting…", "XAUUSDT.P") {
		t.Fatalf("bookKind.status on = (%q, %v)", hint, ok)
	}

	a.toggleGoldProxy()
	if a.set.GoldProxy || a.supportsDerivs("MT5:GOLD") {
		t.Fatal("toggleGoldProxy did not disable GoldProxy")
	}
}

func TestGoldProxyFlowMT5Status(t *testing.T) {
	a := testApp()
	a.symbol = "MT5:GOLD"
	a.tradesOf = func(string) (tradeFeed, bool) { return nil, true }
	now := a.bars[len(a.bars)-1].T
	a.fp = &footprint{
		bars:  map[int64]*fpBar{},
		since: now - 1,
	}
	a.fp.need.Store(now)
	if hint, ok := (tradeFlowKind{}).status(a); !ok || hint != lang.T("MT5 Tick Proxy") {
		t.Fatalf("MT5 default status = (%q, %v), want MT5 Tick Proxy", hint, ok)
	}
}

type failingGoldFeed struct {
	stubGoldFeed
	err   error
	calls int
}

func (f *failingGoldFeed) OpenInterest(context.Context, string) (market.OpenInterest, error) {
	f.calls++
	return market.OpenInterest{}, f.err
}
func (f *failingGoldFeed) StreamBook(ctx context.Context, _ string, _ func(*market.Book)) error {
	f.calls++
	<-ctx.Done()
	return ctx.Err()
}

func TestGoldProxyAutoFailover(t *testing.T) {
	a := testApp()
	a.symbol = "MT5:GOLD"
	a.set.GoldProxy = true
	if isGoldSymbol(goldProxyFallback) {
		t.Fatalf("isGoldSymbol(%q) must be false", goldProxyFallback)
	}

	// Deriv failover skips primary on subsequent calls once flipped.
	failed := false
	fb := &stubGoldFeed{}
	prim := &failingGoldFeed{err: errors.New("timeout")}
	pd := proxyDerivSource{
		src: prim, proxy: goldProxyVenue,
		fbSrc: fb, fbProxy: goldProxyFallback,
		failed: func() bool { return failed },
		onFail: func(string) { failed = true },
	}
	if _, err := pd.OpenInterest(context.Background(), "MT5:GOLD"); err != nil {
		t.Fatalf("expected fallback success, got %v", err)
	}
	if !failed || fb.oiSym != goldProxyFallback || prim.calls != 1 {
		t.Fatalf("failover state wrong: failed=%v fbSym=%q primCalls=%d", failed, fb.oiSym, prim.calls)
	}
	if _, err := pd.OpenInterest(context.Background(), "MT5:GOLD"); err != nil {
		t.Fatal(err)
	}
	if prim.calls != 1 {
		t.Fatalf("primary called again after failover: %d", prim.calls)
	}

	// Explicit venue selection overrides auto failover.
	a.set.GoldProxyVenue = goldProxyFallback
	if px, ok := a.goldProxySym("MT5:GOLD"); !ok || px != goldProxyFallback {
		t.Fatalf("explicit venue = (%q, %v), want %q", px, ok, goldProxyFallback)
	}
	a.set.GoldProxyVenue = ""
	a.goldProxyIdx.Store(1)
	if px, ok := a.goldProxySym("MT5:GOLD"); !ok || px != goldProxyFallback {
		t.Fatalf("auto failed-over venue = (%q, %v), want %q", px, ok, goldProxyFallback)
	}

	// Book failover cancels silent primary and switches to fallback.
	bookFailed := false
	fbBook := &stubGoldFeed{}
	primBook := &failingGoldFeed{}
	pb := proxyBookStreamer{
		src: primBook, proxy: goldProxyVenue,
		fbSrc: fbBook, fbProxy: goldProxyFallback,
		failed: func() bool { return bookFailed },
		onFail: func(string) { bookFailed = true },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_ = pb.StreamBook(ctx, "MT5:GOLD", func(*market.Book) {})
	if !bookFailed || fbBook.bookSym != goldProxyFallback {
		t.Fatalf("book failover wrong: failed=%v fbSym=%q", bookFailed, fbBook.bookSym)
	}
}
