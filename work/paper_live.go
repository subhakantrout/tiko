package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// Live paper trading: 模拟交易 in the tools menu puts a bar over the chart's
// bottom to trade its market with the paper account of paper.go, at its
// prices as they come, from the chart's stream or the watchlist's quotes.
// The account, its position, orders and record are kept with the settings.

// paperSettings are the live paper trading's: the bar shown, the part of
// the buying power an order takes (0 for all of it), and the account, whose
// money and leverage the replay's account starts with too.
type paperSettings struct {
	On   bool    `json:",omitempty"`
	Size float64 `json:",omitempty"`
	Acct paperAccount
}

// paperForm is the bar's order being made: market, a limit or a stop and
// its price, the stops and the money typed, fixed-unit sizing per symbol,
// what was wrong with them, and the menu open.
type paperForm struct {
	kind                     int // 0 market, 1 limit, 2 stop
	price, sl, tp, capital   string
	unitMode                 bool // false = % of buying power, true = exact symbol units (lots/ct/sh/coin)
	unitText                 string
	lastSym                  string
	err                      string
	lev, kinds, sizes, stops bool
	orders                   bool
}

var paperKinds = []string{"Market", "Limit", "Stop"}

var paperIcon = svg("<path d='M2.5 13.5h11M4.5 11V7.5M8 11V4M11.5 11V6'/><circle cx='11.5' cy='3.5' r='1.3'/>")

func (a *application) orderSize() float64 {
	if s := a.set.Paper.Size; slices.Contains(paperSizes, s) {
		return s
	}
	return 1
}

func leverageText(l float64) string { return strconv.FormatFloat(l, 'f', -1, 64) + "x" }
func sizeText(s float64) string     { return strconv.FormatFloat(s*100, 'f', -1, 64) + "%" }

func sideText(side int) string {
	if side > 0 {
		return lang.T("Buy")
	}
	return lang.T("Sell")
}

func kindText(k orderKind) string { return lang.T(paperKinds[1+int(k)]) }

// positionSideText is 多 for a long, 空 for a short, 空仓 for none.
func positionSideText(side int) string {
	switch {
	case side > 0:
		return lang.T("Long")
	case side < 0:
		return lang.T("Short")
	}
	return lang.T("Flat")
}

// orderText names an order waiting: 限价 买, 触发单 卖.
func orderText(k orderKind, side int) string { return kindText(k) + " " + sideText(side) }

// exitText is why a trade closed, "" closed by hand.
func exitText(why paperExit) string {
	switch why {
	case exitStop:
		return lang.T("Stop loss")
	case exitTarget:
		return lang.T("Take profit")
	case exitLiquidated:
		return lang.T("Liquidated")
	}
	return ""
}

func parsePrice(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), 64)
	return v, err == nil && validPrice(v)
}

// onPrice is a market's price heard, from its chart's stream or the
// watchlist's quotes: for its alerts, and the paper account trading it.
func (a *application) onPrice(sym string, price float64) {
	a.checkAlerts(sym, price)
	if !a.set.Paper.Acct.holds(sym) {
		return
	}
	defer a.publishUI()
	a.changePaper(func(acct *paperAccount) bool {
		if !acct.onBar(sym, market.Bar{T: time.Now().UnixMilli(), O: price, H: price, L: price, C: price}) {
			return false
		}
		base, _ := a.names(sym)
		a.notify(lang.F("Paper trading: an order filled on %s", base), "")
		return true
	})
}

// changePaper changes the live account with fn, saving it if fn says it
// changed, and follows the prices of the markets it holds now.
func (a *application) changePaper(fn func(acct *paperAccount) bool) {
	before := a.quotedSymbols()
	if fn(&a.set.Paper.Acct) {
		a.save()
	}
	if !slices.Equal(before, a.quotedSymbols()) {
		a.watchQuotes()
	}
}

func (a *application) togglePaper() {
	defer a.publishUI()
	a.set.Paper.On = !a.set.Paper.On
	a.save()
}

// paperTopButton puts virtual paper trading one click away on the top bar so
// users can demo trade any live chart (MT5, crypto, forex, futures, stocks)
// with virtual money and zero broker login.
func (a *application) paperTopButton(t *ui.Theme, k palette) {
	on := a.set.Paper.On
	held := len(a.set.Paper.Acct.Positions) > 0
	label := lang.T("Paper")
	tip := lang.T("Paper trading with virtual money (no broker required)")
	b := ui.ButtonBase().Key("paper-toggle").Style(mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Margin(0, 3), mygostyle.Padding(0, 11), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(13), mygostyle.BorderWidth(1), mygostyle.Cursor(mygostyle.CursorPointer)).
		Label(label).Tooltip(tip).AccessSelected(on)
	ink := t.Text
	if on {
		b.Style(mygostyle.Background(k.chosen), mygostyle.BorderColor(k.accent.Alpha(0.75)))
		ink = mygostyle.Hex("#7aa2ff")
	} else {
		b.Style(mygostyle.Background(mygostyle.Transparent), mygostyle.BorderColor(k.line), mygostyle.Hover(mygostyle.Background(k.hover), mygostyle.BorderColor(k.text.Alpha(0.3))))
	}
	b.Children(func() {
		ui.Icon(paperIcon).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(ink))
		if a.bar.fold < foldWords {
			ui.Text(label).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
		}
		if held {
			ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.NoShrink(true), mygostyle.Background(k.up))
		}
	}).OnClick(a.togglePaper)
}

// quickTradeButtons renders TradingView-style translucent SELL | spread | BUY
// one-click demo buttons directly beneath the chart legend while Paper Trading
// is active.
func (a *application) quickTradeButtons(_ *ui.Theme, k palette) ui.Element {
	cl := a.cell
	readQuote := func() (bid, ask, spread string) {
		p, ok := a.livePrice()
		if !ok {
			return "—", "—", ""
		}
		var sp float64
		if f := a.books[cl.symbol]; f != nil && len(f.top.Bids) > 0 && len(f.top.Asks) > 0 {
			b, ak := f.top.Bids[0].Price, f.top.Asks[0].Price
			if b > 0 && ak >= b {
				return a.priceText(cl.symbol, b), a.priceText(cl.symbol, ak), strconv.FormatFloat(ak-b, 'f', min(a.chartDecimals(p), 5), 64)
			}
		}
		if spec, ok := market.MT5SpecOf(cl.symbol); ok && spec.Spread > 0 && spec.Point > 0 {
			sp = float64(spec.Spread) * spec.Point
			return a.priceText(cl.symbol, p), a.priceText(cl.symbol, p+sp), strconv.Itoa(spec.Spread)
		}
		tx := a.priceText(cl.symbol, p)
		return tx, tx, ""
	}
	sellCol := mygostyle.Hex("#f23645")
	buyCol := mygostyle.Hex("#2962ff")
	qBox := func(key, sideLabel string, side int, accent mygostyle.Color, priceFn func() string) {
		b := ui.ButtonBase().Key(key).Label(lang.T(sideLabel)).Tooltip(lang.F("Instant demo %s order", sideLabel)).
			Style(mygostyle.Height(36), mygostyle.MinWidth(74), mygostyle.Padding(2, 10), mygostyle.Radius(4),
				mygostyle.Background(k.bg.Alpha(0.72)), mygostyle.BorderWidth(1), mygostyle.BorderColor(accent.Alpha(0.85)),
				mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer),
				mygostyle.Hover(mygostyle.Background(accent.Alpha(0.22))))
		b.Children(func() {
			ui.Column().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(1)).Children(func() {
				ui.Text(func() string {
					cl.dataRevision.Get()
					return priceFn()
				}).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(700), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(accent), mygostyle.SingleLine(true))
				ui.Text(sideLabel).Style(mygostyle.FontSize(8.5), mygostyle.FontWeight(700), mygostyle.TextColor(accent.Alpha(0.9)), mygostyle.SingleLine(true))
			})
		}).OnClick(func() {
			a.paperOrder(side)
		})
	}
	wrap := ui.Row().Key("quick-trade-btns").Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Margin(mygostyle.Pad(4, 0, 4, 4).Logical()), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center))
	wrap.Children(func() {
		qBox("quick-sell", "SELL", -1, sellCol, func() string { b, _, _ := readQuote(); return b })
		ui.Text(func() string {
			cl.dataRevision.Get()
			_, _, sp := readQuote()
			return sp
		}).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(500), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.muted), mygostyle.SingleLine(true))
		qBox("quick-buy", "BUY", 1, buyCol, func() string { _, ak, _ := readQuote(); return ak })
	})
	return wrap
}

// livePrice is the market's traded price, never an adjusted chart price.
func (a *application) livePrice() (float64, bool) {
	if !a.barPricesAreQuotes(a.symbol, a.interval) {
		q, ok := a.quotes[a.symbol]
		return q.Last, ok && validPrice(q.Last)
	}
	bars := a.live()
	if len(bars) > 0 && validPrice(bars[len(bars)-1].C) {
		return bars[len(bars)-1].C, true
	}
	q, ok := a.quotes[a.symbol]
	return q.Last, ok && validPrice(q.Last)
}

// paperMark is the chart's market's price for the live account: the chart's,
// the last heard there while the chart has none.
func (a *application) paperMark() float64 {
	if p, ok := a.livePrice(); ok {
		return p
	}
	return a.set.Paper.Acct.Marks[a.symbol]
}

// syncPaperSymbol keeps fixed-unit input aligned to the opened symbol so
// switching from e.g. BYBIT:BTCUSDT to MT5:GOLD or CME:NQ never carries an
// invalid unit size across markets.
func (a *application) syncPaperSymbol() {
	f := &a.paper
	if f.lastSym == a.symbol {
		return
	}
	f.lastSym = a.symbol
	f.err = ""
	f.price = ""
	f.sl = ""
	f.tp = ""
	f.kind = 0
	spec := a.paperSpecOf(a.symbol)
	if len(spec.Presets) > 0 {
		f.unitText = strconv.FormatFloat(spec.Presets[0], 'f', -1, 64)
	} else {
		f.unitText = strconv.FormatFloat(max(spec.MinQty, 1), 'f', -1, 64)
	}
}

// paperOrderQty returns the base-unit quantity for the current form and the
// human label shown on the size button.
func (a *application) paperOrderQty(price float64) (baseQty float64, ok bool) {
	a.syncPaperSymbol()
	f := &a.paper
	if !f.unitMode {
		return a.set.Paper.Acct.sizeAt(a.symbol, a.orderSize(), price), true
	}
	u, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(f.unitText), ",", ""), 64)
	if err != nil || !(u > 0) {
		return 0, false
	}
	spec := a.paperSpecOf(a.symbol)
	return u * spec.ContractSize, true
}

func (a *application) paperSizeButtonText() string {
	a.syncPaperSymbol()
	f := &a.paper
	if !f.unitMode {
		return sizeText(a.orderSize())
	}
	spec := a.paperSpecOf(a.symbol)
	u, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(f.unitText), ",", ""), 64)
	if err != nil || !(u > 0) {
		return spec.Unit
	}
	return spec.formatUnits(u * spec.ContractSize)
}

// paperOrder places the bar's order of side in the chart's market: at the
// price now, a position of its own, or waiting for the one typed.
func (a *application) paperOrder(side int) {
	defer a.publishUI()
	a.syncPaperSymbol()
	f := &a.paper
	price, ok := a.livePrice()
	if !ok {
		f.err = lang.T("Waiting for a live price on this symbol…")
		return
	}
	at := 0.0
	if f.kind != 0 {
		if at, ok = parsePrice(f.price); !ok {
			f.err = lang.T("Enter the order's price first")
			return
		}
	}
	now := time.Now().UnixMilli()
	if f.unitMode {
		qty, valid := a.paperOrderQty(price)
		if !valid || qty <= 0 {
			f.err = lang.T("Enter a valid order size")
			return
		}
		a.changePaper(func(acct *paperAccount) bool {
			if f.kind == 0 {
				ok = acct.fill(a.symbol, side, qty, price, now)
			} else {
				ok = acct.placeQty(a.symbol, orderKind(f.kind-1), side, qty, at, price, now)
			}
			return ok
		})
	} else {
		a.changePaper(func(acct *paperAccount) bool {
			if f.kind == 0 {
				ok = acct.open(a.symbol, side, a.orderSize(), price, now)
			} else {
				ok = acct.place(a.symbol, orderKind(f.kind-1), side, a.orderSize(), at, price, now)
			}
			return ok
		})
	}
	f.err = ""
	if !ok {
		f.err = lang.T("Not enough buying power")
	}
}

// paperClose closes the positions in the chart's market.
func (a *application) paperClose() {
	defer a.publishUI()
	price, ok := a.livePrice()
	if !ok {
		a.paper.err = lang.T("Waiting for a live price on this symbol…")
		return
	}
	a.changePaper(func(acct *paperAccount) bool {
		return acct.closeAll(a.symbol, 0, price, time.Now().UnixMilli(), exitManual)
	})
}

// paperReverse turns the positions in the chart's market, all on one side,
// the other way.
func (a *application) paperReverse() {
	defer a.publishUI()
	price, ok := a.livePrice()
	if !ok {
		a.paper.err = lang.T("Waiting for a live price on this symbol…")
		return
	}
	a.changePaper(func(acct *paperAccount) bool {
		return acct.reverse(a.symbol, price, time.Now().UnixMilli())
	})
}

// setStops sets the stop-loss and take-profit of the one position in the
// chart's market as typed, empty for none: each on its side of the price
// now. With more, each is set on its tag on the chart.
func (a *application) setStops() bool {
	defer a.publishUI()
	acct, f := &a.set.Paper.Acct, &a.paper
	held := acct.in(a.symbol)
	if len(held) != 1 {
		return false
	}
	price, ok := a.livePrice()
	if !ok {
		f.err = lang.T("Waiting for a live price on this symbol…")
		return false
	}
	p := acct.position(held[0].ID)
	var sl, tp float64
	for _, s := range []struct {
		text string
		to   *float64
		loss bool
	}{{f.sl, &sl, true}, {f.tp, &tp, false}} {
		if strings.TrimSpace(s.text) == "" {
			continue
		}
		v, ok := parsePrice(s.text)
		if !ok || !stopFits(p.Side, s.loss, v, price) {
			f.err = lang.T("The stop loss goes on the losing side, the take profit on the winning side")
			return false
		}
		*s.to = v
	}
	p.SL, p.TP, f.err = sl, tp, ""
	a.save()
	return true
}

// resetPaper starts the live account over with the money typed and its
// leverage.
func (a *application) resetPaper() {
	defer a.publishUI()
	acct, f := &a.set.Paper.Acct, &a.paper
	money, ok := parsePrice(f.capital)
	if !ok {
		f.err = lang.T("The initial balance must be a positive number")
		return
	}
	open := acct.ReportOpen
	*acct = newPaperAccount(money, acct.Leverage)
	acct.ReportOpen = open
	f.err = ""
	a.setPopup(&f.lev, false)
	a.save()
}

// paperBar floats over the chart while live paper trading is on: the
// account, its leverage and money, the order to make, and the open
// position's close, reverse and stops. There is one account and one form,
// so one bar, on the active chart, which its orders trade. It docks at the
// bottom and can be dragged by its grip off the panes it would hide.
func (a *application) paperBar(t *ui.Theme, k palette) {
	tradeCellRegion(a, func() paperBarState {
		a.syncPaperSymbol()
		acct, f := &a.set.Paper.Acct, &a.paper
		return paperBarState{a.set.Paper.On && a.trades() && !a.replay.active && !a.replay.picking, acct.holding(), acct.Leverage, a.orderSize(), f.kind, len(acct.Orders), f.err, a.symbol, f.unitMode, f.unitText}
	}, func() {
		if a.set.Paper.On && a.trades() && !a.replay.active && !a.replay.picking {
			owner := a.cell
			ui.DynamicOn(func() bool { return owner.chartEl.Size().Get().Width-axisW < 820 }, func(compact bool) {
				a.on(owner, func() { a.buildPaperBar(t, k, compact) })
			})
		}
	})
}

func (a *application) buildPaperBar(t *ui.Theme, _ palette, compact bool) {
	k := chromePalette()
	acct, f := &a.set.Paper.Acct, &a.paper
	bar := func(build func(grip func())) {
		a.floatingBar(t, k, "paper", &a.set.PaperBarX, &a.set.PaperBarY, lang.T("Drag the paper trading bar"), build)
	}
	if a.phone {
		bar = a.phoneDock
	}
	bar(func(grip func()) {
		ui.Column().Key("paper-bar").Style(mygostyle.Padding(0, 6), mygostyle.Radius(8), mygostyle.Background(k.bg.Alpha(0.92)), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.45)})).Label(lang.T("Paper trading")).Children(func() {
			a.tradeRow().Children(func() {
				grip()
				barW := a.chartEl.Size().Get().Width - axisW
				if !a.phone && barW >= 540 {
					ui.Box().Style(mygostyle.Height(20), mygostyle.Padding(0, 6), mygostyle.Radius(4), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(k.chosen), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.45))).Tooltip(lang.T("Virtual demo account — no broker required")).Children(func() {
						ui.Text("DEMO").Style(mygostyle.FontSize(10), mygostyle.FontWeight(700), mygostyle.TextColor(mygostyle.Hex("#60a5fa")), mygostyle.SingleLine(true))
					})
					if barW >= 700 {
						base, _ := a.names(a.symbol)
						spec := a.paperSpecOf(a.symbol)
						ui.Row().Style(mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.NoShrink(true)).Tooltip(spec.Badge + " · " + spec.contractDesc()).Children(func() {
							ui.Text(base).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
							ui.Text(spec.Badge).Style(mygostyle.FontSize(9.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.muted), mygostyle.SingleLine(true), mygostyle.Padding(1, 5), mygostyle.Radius(3), mygostyle.Background(k.chip))
						})
					}
					replayDivider(k, compact)
				}
				tradeRegion(a, func() paperPillState {
					return paperPillState{acct.Cash, a.paperMark(), acct.unrealized(a.symbol, a.paperMark()), acct.holding(), acct.ReportOpen}
				}, func() { a.paperAccountPill(t, k, compact) })
				replayDivider(k, compact)
				a.paperMenuButton(t, k, "paper-lev", leverageText(acct.Leverage), lang.T("Leverage and initial balance"), &f.lev, func() {
					f.capital = strconv.FormatFloat(acct.Initial, 'f', -1, 64)
				}, func() { a.paperSettingsMenu(t, k) })
				replayDivider(k, compact)
				a.paperOrderControls(t, k, compact)
				if len(acct.in(a.symbol)) > 0 {
					replayDivider(k, compact)
					a.paperPositionControls(t, k, compact && !a.phone)
				}
				replayDivider(k, compact)
				a.replayIconButton(t, k, "paper-off", "Close paper trading", "Close paper trading (the account is kept)", clearIcon, false, compact).OnClick(func() {
					a.togglePaper()
				})
			})
			if f.err != "" {
				ui.Text(f.err).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Padding(0, 8, 6, 8), mygostyle.SingleLine(true))
			}
		})
	})
}

type paperPillState struct {
	cash, price, unr float64
	pos              string
	open             bool
}

type paperBarState struct {
	visible        bool
	position       string
	leverage, size float64
	kind, orders   int
	err, symbol    string
	unitMode       bool
	unitText       string
}

// paperAccountPill is the account's equity, or the open position's gain,
// opening the report.
func (a *application) paperAccountPill(t *ui.Theme, k palette, compact bool) {
	acct := &a.set.Paper.Acct
	st := acct.stats(a.symbol, a.paperMark())
	text, col := lang.F("Equity %s", formatWholeUSD(st.Equity)), t.Text
	switch {
	case len(acct.Positions) > 0:
		text, col = holdingText(acct, st.Unrealized, false), k.move(st.Unrealized)
	case compact:
		text = formatWholeUSD(st.Equity)
	}
	b := ui.ButtonBase().Key("paper-stats").Style(mygostyle.Height(28), mygostyle.Padding(0, 8, 0, 8), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer)).
		Label(lang.T("Paper trading report")).Tooltip(lang.T("View paper trading performance and trade history"))
	if acct.ReportOpen {
		b.Style(mygostyle.Background(k.chosen), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.6)))
	} else {
		b.Style(mygostyle.Background(k.bg.Alpha(0.5)), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
		b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	}
	b.Children(func() {
		fixedText(ui.Span{Text: text, Style: mygostyle.Of(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(col), mygostyle.FontFeatures("tnum"))})
	}).OnClick(func() {
		acct.ReportOpen = !acct.ReportOpen
		a.publishUI()
	})
}

// A rebuilt toolbar can briefly have two anchors for the same model flag.
// Each anchor owns its projection until MyGo disposes that mount.
func (a *application) tradePopup(open *bool) *ui.Signal[bool] {
	shown := modelValue(a, func() bool { return *open })
	ui.Watch(shown.Get, func(v, _ bool) { *open = v })
	return shown
}

// paperMenuButton is a button of the bar opening a menu: prepare runs as it
// opens.
func (a *application) paperMenuButton[V ui.StringValue](t *ui.Theme, k palette, key string, text V, tip string, open *bool, prepare, menu func()) {
	b := ui.ButtonBase().Key(key).Style(mygostyle.Height(28), mygostyle.Padding(0, 8, 0, 8), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer)).Label(tip).Tooltip(tip)
	shown := a.tradePopup(open)
	b.Style(mygostyle.Dynamic(func() mygostyle.Attr {
		if shown.Get() {
			return mygostyle.Background(k.chosen)
		}
		return mygostyle.Hover(mygostyle.Background(k.hover))
	}))
	b.Children(func() {
		ui.Text(text).Style(mygostyle.SingleLine(true), mygostyle.NoShrink(true), mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.Text), mygostyle.FontFeatures("tnum"))
	})
	b.OnClick(func() {
		*open = !shown.Peek()
		if *open && prepare != nil {
			prepare()
		}
		shown.Set(*open)
	})
	a.popover(b, shown, func(_ ui.Element, m *menuKeys) { menu() })
}

// paperChoice is a row of a menu of the bar's, checked when chosen.
func paperChoice(t *ui.Theme, k palette, key, text string, chosen, off bool) ui.Element {
	row := ui.ButtonBase().Disabled(off).Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4)).Label(text)
	ink := t.Text
	switch {
	case off:
		ink = t.TextMuted.Alpha(0.5)
	case chosen:
		row.Style(mygostyle.Background(k.chosen))
		ink = k.accent
	default:
		row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	}
	if !off {
		row.Style(mygostyle.Cursor(mygostyle.CursorPointer))
	}
	row.Children(func() {
		ui.Text(text).Style(mygostyle.FontSize(13), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.Grow(1), mygostyle.SingleLine(true))
		if chosen {
			ui.Icon(checkIcon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(ink))
		}
	})
	return row
}

// paperPill is a clean centered toggle pill with no cramped checkmark icon so
// leverage (1x–100x), balance ($1K–$100K), and size presets never truncate.
func paperPill(t *ui.Theme, k palette, key, text string, chosen, off bool) ui.Element {
	row := ui.ButtonBase().Disabled(off).Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.Padding(0, 4), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6)).Label(text)
	ink := k.text
	switch {
	case off:
		ink = k.muted.Alpha(0.45)
		row.Style(mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line.Alpha(0.6)))
	case chosen:
		ink = mygostyle.Hex("#60a5fa")
		row.Style(mygostyle.Background(k.chosen), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.65)))
	default:
		row.Style(mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
		row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	}
	if !off {
		row.Style(mygostyle.Cursor(mygostyle.CursorPointer))
	}
	row.Children(func() {
		ui.Text(text).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
	})
	return row
}

// paperSpecCell renders a compact label/value pair inside symbol spec cards.
func paperSpecCell(k palette, label, value string) {
	ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Gap(1)).Children(func() {
		ui.Text(label).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.muted), mygostyle.SingleLine(true))
		ui.Text(value).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
	})
}

// paperSettingsMenu displays opened-symbol contract specs, leverage pills, and
// virtual balance presets/reset in a spacious, non-truncating popover.
func (a *application) paperSettingsMenu(t *ui.Theme, k palette) {
	acct, f := &a.set.Paper.Acct, &a.paper
	spec := a.paperSpecOf(a.symbol)
	base, _ := a.names(a.symbol)
	price := a.paperMark()
	bp := acct.buyingPower(a.symbol, price)
	maxUnitsText := "—"
	if price > 0 && spec.ContractSize > 0 {
		maxUnitsText = spec.formatUnits(bp / (price * (1 + paperFeeRate)))
	}
	spreadOrFee := spec.spreadText()
	if market.IsPerp(a.symbol) && a.fundingOf == a.symbol {
		spreadOrFee = fmt.Sprintf("Fund %+.4f%%", a.funding.Rate*100)
	}
	ui.Column().Style(mygostyle.Width(316), mygostyle.Padding(12), mygostyle.Gap(10), mygostyle.Background(k.bg)).Children(func() {
		// Opened symbol contract specification card
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10), mygostyle.Gap(8), mygostyle.Radius(7), mygostyle.Background(k.axisBg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Text(base).Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(700), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
				ui.Text(spec.Badge).Style(mygostyle.FontSize(9.5), mygostyle.FontWeight(700), mygostyle.TextColor(mygostyle.Hex("#60a5fa")), mygostyle.Padding(1, 5), mygostyle.Radius(4), mygostyle.Background(k.chosen), mygostyle.SingleLine(true))
				ui.Box().Style(mygostyle.Grow(1))
				if price > 0 {
					ui.Text(a.commaPrice(a.symbol, price)).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
				}
			})
			ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(12), mygostyle.GapY(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
				paperSpecCell(k, "Contract", spec.contractDesc())
				paperSpecCell(k, spec.TickLabel+" value", spec.tickSummary())
				paperSpecCell(k, "Spread / Fee", spreadOrFee)
				paperSpecCell(k, "Buying power", formatWholeUSD(bp))
				paperSpecCell(k, "Max size", maxUnitsText)
				paperSpecCell(k, "Suggested lev.", fmt.Sprintf("%gx (%s)", spec.RecLeverage, spec.Quote))
			})
		})

		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
			ui.Text(lang.T("Leverage")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.muted))
			if acct.busy() {
				ui.Text(lang.T("Close open positions/orders to change leverage")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.amber))
			}
			ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.GapX(6), mygostyle.GapY(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
				for _, l := range paperLeverages {
					paperPill(t, k, "paper-lev-"+leverageText(l), leverageText(l), l == acct.Leverage, acct.busy()).OnClick(func() {
						acct.Leverage = l
						a.save()
					})
				}
			})
		})

		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
			ui.Text(lang.T("Virtual balance")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.muted))
			ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.GapX(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
				for _, preset := range []struct {
					label string
					val   string
				}{{"$1K", "1000"}, {"$10K", "10000"}, {"$50K", "50000"}, {"$100K", "100000"}} {
					paperPill(t, k, "paper-cap-"+preset.val, preset.label, f.capital == preset.val, false).OnClick(func() {
						f.capital = preset.val
						a.resetPaper()
					})
				}
			})
			capitalValue := ui.NewSignal(f.capital)
			ui.TextInput(capitalValue).OnChange(func() { f.capital = capitalValue.Peek() }).Placeholder(lang.T("Custom balance (e.g. 25000)")).Key("paper-capital").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.FontSize(13), mygostyle.FontFeatures("tnum"), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Label(lang.T("Initial balance"))
			if f.err != "" {
				ui.Text(f.err).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.down))
			}
			resetBtn := ui.ButtonBase().Key("paper-reset").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Background(k.chosen), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.55)), mygostyle.Hover(mygostyle.Background(k.accent.Alpha(0.32)))).Label(lang.T("Reset account"))
			resetBtn.Children(func() {
				ui.Text(lang.T("Reset account")).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Hex("#60a5fa")), mygostyle.SingleLine(true))
			}).OnClick(func() {
				a.resetPaper()
			})
		})
	})
}

// paperOrderControls are the order's kind, price and size, and 买入 卖出.
func (a *application) paperOrderControls(t *ui.Theme, k palette, compact bool) {
	f := &a.paper
	a.paperMenuButton(t, k, "paper-kind", lang.T(paperKinds[f.kind]), lang.T("Order type"), &f.kinds, nil, func() {
		ui.Column().Style(mygostyle.Width(150), mygostyle.Padding(4), mygostyle.Gap(2)).Children(func() {
			for i, name := range paperKinds {
				paperChoice(t, k, "paper-kind-"+strconv.Itoa(i), lang.T(name), f.kind == i, false).OnClick(func() {
					defer a.publishUI()
					f.kind = i
					a.setPopup(&f.kinds, false)
					if p, ok := a.livePrice(); ok && f.price == "" {
						f.price = strconv.FormatFloat(p, 'f', -1, 64)
					}
				})
			}
		})
	})
	if f.kind != 0 {
		priceValue := ui.NewSignal(f.price)
		ui.TextInput(priceValue).OnChange(func() { f.price = priceValue.Peek() }).
			Placeholder(lang.T("Price")).Key("paper-price").Style(mygostyle.Width(96), mygostyle.Height(28), mygostyle.FontSize(12.5), mygostyle.FontFeatures("tnum"), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).
			Label(lang.T("Order price"))
	}
	a.paperMenuButton(t, k, "paper-size", a.paperSizeButtonText(), lang.T("Order size (% of buying power or symbol units)"), &f.sizes, func() {
		a.syncPaperSymbol()
	}, func() { a.paperSizeMenu(t, k) })
	padX := float32(9)
	if compact {
		padX = 6
	}
	for _, o := range []struct {
		key, label string
		col        mygostyle.Color
		side       int
	}{{"paper-buy", "Buy", k.up, 1}, {"paper-sell", "Sell", k.down, -1}} {
		b := ui.ButtonBase().Key(o.key).Style(mygostyle.Height(a.orderButtonH()), mygostyle.Padding(0, padX, 0, padX), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.BorderWidth(1), mygostyle.BorderColor(o.col.Alpha(0.45))).Label(lang.T(o.label))
		b.Style(mygostyle.Background(o.col.Alpha(0.16)), mygostyle.Hover(mygostyle.Background(o.col.Alpha(0.28))))
		b.Children(func() {
			fixedText(ui.Span{Text: lang.T(o.label), Style: mygostyle.Of(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(o.col))})
		}).OnClick(func() {
			a.paperOrder(o.side)
		})
	}
	if n := len(a.set.Paper.Acct.Orders); n > 0 {
		a.paperMenuButton(t, k, "paper-orders", lang.F("Orders %d", n), lang.T("Orders"), &f.orders, nil, func() { a.paperOrdersMenu(t, k) })
	}
}

// paperOrdersMenu lists the orders waiting, each to cancel, in the symbol's native units.
func (a *application) paperOrdersMenu(t *ui.Theme, k palette) {
	acct := &a.set.Paper.Acct
	ui.Column().Style(mygostyle.Width(280), mygostyle.Padding(6), mygostyle.Gap(2), mygostyle.Background(k.bg)).Children(func() {
		for _, o := range acct.Orders {
			spec := a.paperSpecOf(o.Symbol)
			ui.Row().Key(fmt.Sprintf("paper-order-%d", o.ID)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.Padding(mygostyle.Pad(0, 4, 0, 10).Logical()), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				text := orderText(o.Kind, o.Side) + " " + spec.formatUnits(o.Qty) + " @ " + a.commaPrice(o.Symbol, o.Price)
				if o.Symbol != a.symbol {
					base, _ := a.names(o.Symbol)
					text = base + " " + text
				}
				ui.Text(text).Style(mygostyle.FontSize(12), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text), mygostyle.Grow(1), mygostyle.SingleLine(true))
				a.replayIconButton(t, k, fmt.Sprintf("paper-cancel-%d", o.ID), "Cancel order", "Cancel order", clearIcon, false, true).OnClick(func() {
					a.changePaper(func(acct *paperAccount) bool { acct.cancel(o.ID); return true })
					a.publishUI()
				})
			})
		}
	})
}

// paperSizeMenu switches between % of buying power and exact symbol units
// (lots, contracts, shares, or coin qty) with a live order preview.
func (a *application) paperSizeMenu(t *ui.Theme, k palette) {
	f := &a.paper
	acct := &a.set.Paper.Acct
	spec := a.paperSpecOf(a.symbol)
	price := a.paperMark()
	unitLabel := "By " + spec.Unit
	ui.Column().Style(mygostyle.Width(272), mygostyle.Padding(12), mygostyle.Gap(10), mygostyle.Background(k.bg)).Children(func() {
		ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
			paperPill(t, k, "paper-mode-pct", "% Power", !f.unitMode, false).OnClick(func() {
				f.unitMode = false
				a.publishUI()
			})
			paperPill(t, k, "paper-mode-unit", unitLabel, f.unitMode, false).OnClick(func() {
				f.unitMode = true
				a.publishUI()
			})
		})
		if !f.unitMode {
			ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.GapX(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
				for _, s := range paperSizes {
					paperPill(t, k, "paper-size-"+sizeText(s), sizeText(s), s == a.orderSize(), false).OnClick(func() {
						a.set.Paper.Size = s
						a.setPopup(&f.sizes, false)
						a.save()
					})
				}
			})
		} else {
			unitVal := ui.NewSignal(f.unitText)
			cols := min(len(spec.Presets), 4)
			if cols > 0 {
				ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(cols, mygostyle.Fr(1))), mygostyle.GapX(6), mygostyle.GapY(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
					for _, pv := range spec.Presets[:min(len(spec.Presets), 4)] {
						lbl := strconv.FormatFloat(pv, 'f', -1, 64)
						paperPill(t, k, "paper-unit-"+lbl, lbl, f.unitText == lbl, false).OnClick(func() {
							f.unitText = lbl
							unitVal.Set(lbl)
							a.setPopup(&f.sizes, false)
							a.publishUI()
						})
					}
				})
			}
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.TextInput(unitVal).OnChange(func() { f.unitText = unitVal.Peek() }).
					Placeholder(strconv.FormatFloat(spec.MinQty, 'f', -1, 64)).Key("paper-unit-input").
					Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(30), mygostyle.FontSize(13), mygostyle.FontFeatures("tnum"), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).
					Label(spec.UnitPlural)
				ui.Text(spec.UnitPlural).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.muted), mygostyle.NoShrink(true))
			})
			// Reactive preview updates as the user types without rebuilding the input.
			ui.DynamicOn(unitVal.Get, func(_ string) {
				paperOrderPreview(k, acct, a.symbol, spec, a.orderSize(), f.unitMode, unitVal.Peek(), price)
			})
			return
		}
		paperOrderPreview(k, acct, a.symbol, spec, a.orderSize(), f.unitMode, f.unitText, price)
	})
}

func paperOrderPreview(k palette, acct *paperAccount, sym string, spec paperSymbolSpec, pctSize float64, unitMode bool, unitText string, price float64) {
	if price <= 0 {
		return
	}
	var baseQty float64
	if !unitMode {
		baseQty = acct.sizeAt(sym, pctSize, price)
	} else {
		u, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(unitText), ",", ""), 64)
		if err != nil || !(u > 0) {
			return
		}
		baseQty = u * spec.ContractSize
	}
	if baseQty <= 0 {
		return
	}
	notional := baseQty * price
	margin := notional / max(acct.Leverage, 1)
	fee := notional * paperFeeRate
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(9), mygostyle.Gap(6), mygostyle.Radius(7), mygostyle.Background(k.axisBg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
		ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(10), mygostyle.GapY(5), mygostyle.Width(mygostyle.Fill)).Children(func() {
			paperSpecCell(k, "Est. size", spec.formatUnits(baseQty))
			paperSpecCell(k, "Notional", formatWholeUSD(notional))
			paperSpecCell(k, "Margin req.", formatUSD(margin))
			paperSpecCell(k, "Est. fee", formatUSD(fee))
		})
		if spec.TickSize > 0 {
			moveVal := baseQty * spec.TickSize
			ui.Text(fmt.Sprintf("%s %s = %s P&L", spec.TickLabel, strconv.FormatFloat(spec.TickSize, 'f', -1, 64), formatUSD(moveVal))).
				Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.muted))
		}
	})
}

// paperPositionControls close the positions in the chart's market, turn
// them the other way when all are on one side, and set the stops of one.
func (a *application) paperPositionControls(t *ui.Theme, k palette, compact bool) {
	acct, f := &a.set.Paper.Acct, &a.paper
	held := acct.in(a.symbol)
	a.replayTextButton(t, k, "paper-close", "Flatten", "Close this market's positions at the price now", clearIcon, compact, a.paperClose)
	if acct.side(a.symbol) != 0 {
		a.replayTextButton(t, k, "paper-reverse", "Reverse", "Close the position and open as much the other way", replayIcon, compact, a.paperReverse)
	}
	if len(held) != 1 { // each position's stops are on its tag on the chart
		return
	}
	pos := held[0]
	spec := a.paperSpecOf(a.symbol)
	stops := lang.T("Stops")
	if pos.SL > 0 || pos.TP > 0 {
		stops += " ✓"
	}
	a.paperMenuButton(t, k, "paper-stops", stops, lang.T("Set the position's stop loss and take profit"), &f.stops, func() {
		f.sl, f.tp = "", ""
		if pos.SL > 0 {
			f.sl = strconv.FormatFloat(pos.SL, 'f', -1, 64)
		}
		if pos.TP > 0 {
			f.tp = strconv.FormatFloat(pos.TP, 'f', -1, 64)
		}
	}, func() {
		ui.Column().Style(mygostyle.Width(256), mygostyle.Padding(12), mygostyle.Gap(8), mygostyle.Background(k.bg)).Children(func() {
			ui.Text(fmt.Sprintf("%s %s @ %s", positionSideText(pos.Side), spec.formatUnits(pos.Qty), a.commaPrice(a.symbol, pos.Entry))).
				Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text))
			for _, in := range []struct {
				key, name string
				text      *string
			}{{"paper-sl", "Stop loss", &f.sl}, {"paper-tp", "Take profit", &f.tp}} {
				ui.Text(lang.T(in.name)).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(k.muted))
				textValue := ui.NewSignal(*in.text)
				ui.TextInput(textValue).OnChange(func() { *in.text = textValue.Peek() }).
					Placeholder(lang.T("None")).Key(in.key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.FontSize(13), mygostyle.FontFeatures("tnum"), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).
					Label(lang.T(in.name))
				ui.DynamicOn(textValue.Get, func(txt string) {
					if v, ok := parsePrice(txt); ok && spec.TickSize > 0 {
						ticks := math.Abs(v-pos.Entry) / spec.TickSize
						pnl := pos.gain(v)
						ui.Text(fmt.Sprintf("%s · %.0f %ss", formatSignedUSD(pnl), ticks, strings.ToLower(spec.TickLabel))).
							Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.move(pnl)))
					}
				})
			}
			applyBtn := ui.ButtonBase().Key("paper-stops-set").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Background(k.chosen), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.55)), mygostyle.Hover(mygostyle.Background(k.accent.Alpha(0.32)))).Label(lang.T("Apply"))
			applyBtn.Children(func() {
				ui.Text(lang.T("Apply")).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Hex("#60a5fa")))
			}).OnClick(func() {
				if a.setStops() {
					f.stops = false
					a.publishUI()
				}
			})
		})
	})
}
