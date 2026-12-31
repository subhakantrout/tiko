package main

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"candle/market"
)

// goldProxyVenue is the primary Gold perpetual proxy (Binance USD-M);
// goldProxyFallback (Gate USDT perpetual) is used automatically when
// Binance is unreachable or blocked in the user's region.
const (
	goldProxyVenue      = "XAUUSDT.P"
	goldProxyFallback   = "GATE:XAU_USDT.P"
	goldProxyProbeTTL   = 4 * time.Second
	goldProxyRetryAfter = 2 * time.Minute
)

// isGoldSymbol reports whether sym is a spot/CFD/futures Gold symbol eligible
// for the opt-in Gold perpetual order-flow proxy. The proxy venues themselves
// and other crypto Gold pairs (XAUUSDT*, XAUUSDC*, XAU_USDT*) return false to
// avoid self-proxying.
func isGoldSymbol(sym string) bool {
	u := strings.ToUpper(strings.TrimSpace(sym))
	if u == "" || u == goldProxyVenue || u == goldProxyFallback ||
		strings.HasPrefix(u, "XAUUSDT") || strings.HasPrefix(u, "XAUUSDC") ||
		strings.Contains(u, "XAU_USDT") {
		return false
	}
	prefix, code, hasColon := strings.Cut(u, ":")
	if !hasColon {
		prefix, code = "", u
	}
	switch prefix {
	case "CME", "COMEX":
		return code == "GC" || code == "MGC"
	case "MT5":
		return code == "GOLD" ||
			strings.HasPrefix(code, "GOLD.") ||
			strings.HasPrefix(code, "GOLD#") ||
			strings.HasPrefix(code, "GOLD_") ||
			code == "GOLDM" ||
			code == "GOLDMICRO" ||
			strings.HasPrefix(code, "XAUUSD")
	case "OANDA", "FX", "BIQUOTE", "EXNESS", "":
		return code == "XAUUSD" || (hasColon && strings.HasPrefix(code, "XAUUSD"))
	default:
		return false
	}
}

var goldProxyFailedAt atomic.Int64 // Unix nano when primary last failed

func (a *application) goldProxyUseFallback() bool {
	if a.set.GoldProxyVenue != "" || a.goldProxyIdx.Load() != 1 {
		return false
	}
	if failedAt := goldProxyFailedAt.Load(); failedAt > 0 && time.Since(time.Unix(0, failedAt)) >= goldProxyRetryAfter {
		// Periodically allow retrying the primary venue after a transient outage.
		a.goldProxyIdx.CompareAndSwap(1, 0)
		goldProxyFailedAt.Store(0)
		return false
	}
	return true
}

func (a *application) effectiveGoldProxy() string {
	switch a.set.GoldProxyVenue {
	case goldProxyVenue, goldProxyFallback:
		return a.set.GoldProxyVenue
	}
	if a.goldProxyUseFallback() {
		return goldProxyFallback
	}
	return goldProxyVenue
}

func (a *application) goldProxyFallbackOf(primary string) (string, bool) {
	if a.set.GoldProxyVenue != "" || primary != goldProxyVenue {
		return "", false
	}
	return goldProxyFallback, true
}

func (a *application) failoverGoldProxy(failed string) {
	if failed != goldProxyVenue || a.set.GoldProxyVenue != "" {
		return
	}
	goldProxyFailedAt.Store(time.Now().UnixNano())
	if !a.goldProxyIdx.CompareAndSwap(0, 1) {
		return
	}
	a.post(func() {
		a.restartGoldFeeds()
	})
}

func (a *application) goldProxySym(sym string) (string, bool) {
	if a.set.GoldProxy && isGoldSymbol(sym) {
		return a.effectiveGoldProxy(), true
	}
	return "", false
}

func (a *application) supportsDerivs(sym string) bool {
	if supportsPerpDerivatives(sym) {
		return true
	}
	_, ok := a.goldProxySym(sym)
	return ok
}

func (a *application) supportsBook(sym string) bool {
	if market.SupportsDepth(sym) {
		return true
	}
	_, ok := a.goldProxySym(sym)
	return ok
}

type proxyDerivSource struct {
	src     derivSource
	proxy   string
	fbSrc   derivSource
	fbProxy string
	failed  func() bool
	onFail  func(string)
}

func (p proxyDerivSource) useFallback() bool {
	return p.fbSrc != nil && p.failed != nil && p.failed()
}

func withProbe(ctx context.Context, hasFB bool) (context.Context, context.CancelFunc) {
	if !hasFB {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, goldProxyProbeTTL)
}

func (p proxyDerivSource) tryFallback(ctx context.Context) bool {
	if p.fbSrc == nil || ctx.Err() != nil {
		return false
	}
	if p.onFail != nil {
		p.onFail(p.proxy)
	}
	return true
}

func (p proxyDerivSource) activeVenue() string {
	if p.useFallback() {
		return p.fbProxy
	}
	return p.proxy
}

func (p proxyDerivSource) OpenInterest(ctx context.Context, _ string) (market.OpenInterest, error) {
	if p.useFallback() {
		return p.fbSrc.OpenInterest(ctx, p.fbProxy)
	}
	pctx, cancel := withProbe(ctx, p.fbSrc != nil)
	v, err := p.src.OpenInterest(pctx, p.proxy)
	cancel()
	if err != nil && p.tryFallback(ctx) {
		return p.fbSrc.OpenInterest(ctx, p.fbProxy)
	}
	return v, err
}

func (p proxyDerivSource) OpenInterestHist(ctx context.Context, _ string, period string, end int64, limit int) ([]market.OpenInterest, error) {
	if p.useFallback() {
		return p.fbSrc.OpenInterestHist(ctx, p.fbProxy, period, end, limit)
	}
	pctx, cancel := withProbe(ctx, p.fbSrc != nil)
	v, err := p.src.OpenInterestHist(pctx, p.proxy, period, end, limit)
	cancel()
	if err != nil && p.tryFallback(ctx) {
		return p.fbSrc.OpenInterestHist(ctx, p.fbProxy, period, end, limit)
	}
	return v, err
}

func (p proxyDerivSource) Klines(ctx context.Context, _ string, interval string, end int64, limit int) ([]market.Bar, error) {
	if p.useFallback() {
		return p.fbSrc.Klines(ctx, p.fbProxy, interval, end, limit)
	}
	pctx, cancel := withProbe(ctx, p.fbSrc != nil)
	v, err := p.src.Klines(pctx, p.proxy, interval, end, limit)
	cancel()
	if err != nil && p.tryFallback(ctx) {
		return p.fbSrc.Klines(ctx, p.fbProxy, interval, end, limit)
	}
	return v, err
}

func (p proxyDerivSource) Funding(ctx context.Context, _ string) (market.Funding, error) {
	if p.useFallback() {
		return p.fbSrc.Funding(ctx, p.fbProxy)
	}
	pctx, cancel := withProbe(ctx, p.fbSrc != nil)
	v, err := p.src.Funding(pctx, p.proxy)
	cancel()
	if err != nil && p.tryFallback(ctx) {
		return p.fbSrc.Funding(ctx, p.fbProxy)
	}
	return v, err
}

func (p proxyDerivSource) FundingHours(ctx context.Context, _ string) (float64, error) {
	if p.useFallback() {
		return p.fbSrc.FundingHours(ctx, p.fbProxy)
	}
	pctx, cancel := withProbe(ctx, p.fbSrc != nil)
	v, err := p.src.FundingHours(pctx, p.proxy)
	cancel()
	if err != nil && p.tryFallback(ctx) {
		return p.fbSrc.FundingHours(ctx, p.fbProxy)
	}
	return v, err
}

type proxyLiqSource struct {
	src     liqSource
	proxy   string
	fbSrc   liqSource
	fbProxy string
	failed  func() bool
	onFail  func(string)
}

func (p proxyLiqSource) StreamForceOrders(ctx context.Context, _ string, fn func(market.ForceOrder)) error {
	if p.fbSrc == nil {
		return p.src.StreamForceOrders(ctx, p.proxy, fn)
	}
	if p.failed != nil && p.failed() {
		return p.fbSrc.StreamForceOrders(ctx, p.fbProxy, fn)
	}
	pctx, cancel := context.WithCancel(ctx)
	var got atomic.Bool
	timer := time.AfterFunc(goldProxyProbeTTL, func() {
		if !got.Load() {
			cancel()
		}
	})
	err := p.src.StreamForceOrders(pctx, p.proxy, func(o market.ForceOrder) {
		if got.CompareAndSwap(false, true) {
			timer.Stop()
		}
		fn(o)
	})
	timer.Stop()
	cancel()
	if !got.Load() && ctx.Err() == nil && (err != nil || pctx.Err() != nil) {
		if p.onFail != nil {
			p.onFail(p.proxy)
		}
		return p.fbSrc.StreamForceOrders(ctx, p.fbProxy, fn)
	}
	return err
}

type proxyBookStreamer struct {
	src     bookStreamer
	proxy   string
	fbSrc   bookStreamer
	fbProxy string
	failed  func() bool
	onFail  func(string)
}

func (p proxyBookStreamer) StreamBook(ctx context.Context, _ string, fn func(*market.Book)) error {
	if p.fbSrc == nil {
		return p.src.StreamBook(ctx, p.proxy, fn)
	}
	if p.failed != nil && p.failed() {
		return p.fbSrc.StreamBook(ctx, p.fbProxy, fn)
	}
	pctx, cancel := context.WithCancel(ctx)
	var got atomic.Bool
	timer := time.AfterFunc(goldProxyProbeTTL, func() {
		if !got.Load() {
			cancel()
		}
	})
	err := p.src.StreamBook(pctx, p.proxy, func(b *market.Book) {
		if got.CompareAndSwap(false, true) {
			timer.Stop()
		}
		fn(b)
	})
	timer.Stop()
	cancel()
	if !got.Load() && ctx.Err() == nil && (err != nil || pctx.Err() != nil) {
		if p.onFail != nil {
			p.onFail(p.proxy)
		}
		return p.fbSrc.StreamBook(ctx, p.fbProxy, fn)
	}
	return err
}

func (a *application) restartGoldFeeds() {
	for sym, f := range a.books {
		if isGoldSymbol(sym) {
			f.stop()
			delete(a.books, sym)
		}
	}
	for sym, f := range a.liqs {
		if isGoldSymbol(sym) {
			f.stop()
			delete(a.liqs, sym)
		}
	}
	for _, c := range a.allCells() {
		if isGoldSymbol(c.symbol) {
			if c.deriv != nil {
				c.deriv.stop()
				c.deriv = nil
			}
			if c.lmap != nil {
				c.lmap.stop()
				c.lmap = nil
			}
			c.repaintData()
		}
	}
	a.refreshOrderBook()
	a.publishUI()
}

func (a *application) toggleGoldProxy() {
	a.set.GoldProxy = !a.set.GoldProxy
	a.goldProxyIdx.Store(0)
	a.save()
	a.restartGoldFeeds()
}
