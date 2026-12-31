package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// The MetaTrader 5 terminal's market data is read through mt5_bridge.py
// (tools/mt5_bridge), which runs on the same computer and answers on
// localhost. The bridge URL defaults to http://127.0.0.1:<MT5Port> (8765)
// unless TIKO_MT5_URL (or legacy OPENBAR_MT5_URL) overrides it.

// mt5Feed is the feed of the MT5: markets.
func (a *application) mt5Feed() market.MT5 {
	base := fmt.Sprintf("http://127.0.0.1:%d", a.mt5Port())
	return market.MT5{Base: cmp.Or(os.Getenv("TIKO_MT5_URL"), os.Getenv("OPENBAR_MT5_URL"), base)}
}

// wantsMT5 is whether the user has an MT5 terminal to search: MT5 is the
// exchange picked in the search, or one of its markets is followed.
func (a *application) wantsMT5() bool {
	return a.set.SearchExchange == "MT5" || slices.ContainsFunc(a.quotedSymbols(), market.IsMT5)
}

// loadMT5 reads the terminal's symbols, for the search. It asks each time
// the search opens, as the terminal may be on another account by then.
func (a *application) loadMT5() {
	a.loadMT5WithForce(false)
}

func (a *application) loadMT5WithForce(force bool) {
	if (!force && a.mt5Loading) || (!force && !a.wantsMT5()) {
		return
	}
	feed := a.mt5Feed()
	a.mt5.loadGen++
	loadGen := a.mt5.loadGen
	a.mt5Loading, a.mt5Err = true, ""
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		list, err := market.MT5List(ctx, feed)
		var st market.MT5Status
		var stErr error
		if err == nil {
			st, stErr = feed.Status(ctx)
		}
		cancel()
		a.post(func() {
			if a.mt5.loadGen != loadGen {
				return
			}
			defer a.publishUI()
			a.mt5Loading = false
			if stErr == nil {
				a.mt5.status = st
			}
			if err != nil {
				a.mt5Err = shorten(errText(err), 160)
				return
			}
			changedList := !slices.Equal(list, a.mt5List)
			if changedList {
				byID := make(map[string]int, len(list))
				for i, in := range list {
					byID[in.ID] = i
				}
				a.mt5List, a.mt5ByID = list, byID
				a.searchGen++
			}
			pruned := 0
			if len(a.mt5ByID) > 0 && stErr == nil && st.Connected {
				pruned = a.pruneMT5Watch(a.mt5ByID)
			}
			if (force && changedList) || pruned > 0 {
				a.watchQuotes()
				if force && changedList {
					for _, cl := range a.allCells() {
						if market.IsMT5(cl.symbol) {
							a.on(cl, func() { a.open(cl.symbol, cl.interval) })
						}
					}
				}
			}
		})
	})
}

// pruneMT5Watch removes MT5:* symbols absent from the currently connected
// broker's symbol catalog (e.g. XAUUSD when connected to XM Global where gold
// is named GOLD). Drawings and chart history are left untouched.
func (a *application) pruneMT5Watch(byID map[string]int) int {
	if len(byID) == 0 {
		return 0
	}
	missing := func(sym string) bool {
		if !market.IsMT5(sym) {
			return false
		}
		_, ok := byID[sym]
		return !ok
	}
	var removed []string
	keep := func(sym string) bool {
		if missing(sym) {
			if !slices.Contains(removed, sym) {
				removed = append(removed, sym)
			}
			return false
		}
		return true
	}
	watch := make([]string, 0, len(a.set.Watch))
	for _, sym := range a.set.Watch {
		if keep(sym) {
			watch = append(watch, sym)
		}
	}
	deckChanged := false
	for di := range a.set.WatchDecks {
		for gi := range a.set.WatchDecks[di].Groups {
			src := a.set.WatchDecks[di].Groups[gi].Symbols
			dst := make([]string, 0, len(src))
			for _, sym := range src {
				if keep(sym) {
					dst = append(dst, sym)
				}
			}
			if len(dst) != len(src) {
				a.set.WatchDecks[di].Groups[gi].Symbols = dst
				deckChanged = true
			}
		}
	}
	if len(removed) == 0 {
		return 0
	}
	a.set.Watch = watch
	for _, sym := range removed {
		delete(a.quotes, sym)
	}
	if deckChanged || len(removed) > 0 {
		a.save()
	}
	a.refreshWatch()
	who := cmp.Or(a.mt5.status.Company, a.mt5.status.Name, "MT5")
	a.notify(lang.F("Removed %d unavailable MT5 symbol(s) not offered by %s", len(removed), who), "")
	return len(removed)
}

// mt5Note says, with MT5 picked in the search, that its symbols are on their
// way or why they did not come.
func (a *application) mt5Note(t *ui.Theme) {
	ui.Column().Style(mygostyle.Padding(4, 28, 12, 28), mygostyle.Gap(8)).Children(func() {
		if a.mt5Err == "" {
			msg := lang.T("Connecting to MT5…")
			if a.mt5.starting {
				msg = lang.T("Starting MT5 bridge…")
			}
			ui.Text(msg).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
			return
		}
		ui.Text(a.mt5Err).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
		ui.Row().Style(mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Button(lang.T("Start / Reconnect")).OnClick(func() {
				a.restartMT5Bridge()
			})
			ui.Button(lang.T("Retry")).OnClick(func() {
				a.loadMT5WithForce(true)
				a.publishUI()
			})
		})
	})
}

func (a *application) openMT5Search() {
	a.set.SearchKind = ""
	a.set.SearchExchange = "MT5"
	a.save()
	a.loadMT5()
	a.openSymSearch("")
}

func (a *application) mt5BarButton(t *ui.Theme, k palette) {
	n := len(a.mt5List)
	dotCol := k.muted
	label := "MT5"
	who := cmp.Or(a.mt5.status.Company, a.mt5.status.Name)
	tip := lang.F("Browse MetaTrader 5 symbols (%s)", a.mt5Feed().Base)
	switch {
	case n > 0:
		dotCol = k.up
		label = lang.F("MT5 · %d", n)
		if who != "" {
			tip = lang.F("MT5 connected: %s · %d symbols (%s)", who, n, a.mt5Feed().Base)
		} else {
			tip = lang.F("MT5 connected: %d symbols (%s)", n, a.mt5Feed().Base)
		}
	case a.mt5.starting:
		dotCol = k.amber
		tip = lang.T("Starting MT5 bridge…")
	case a.mt5Loading:
		dotCol = k.amber
		tip = lang.T("Connecting to MT5…")
	case a.mt5Err != "":
		dotCol = k.down
		tip = a.mt5Err
	}
	btn := ui.ButtonBase().Key("mt5-status-btn").Label(label).Tooltip(tip).
		Style(mygostyle.Height(22), mygostyle.Padding(0, 7), mygostyle.Gap(5), mygostyle.NoShrink(true),
			mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4),
			mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
	btn.Children(func() {
		ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.NoShrink(true), mygostyle.Background(dotCol))
		ui.Text(label).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(500), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
	}).OnClick(a.openMT5Search)
}

func (a *application) mt5TerminalOptions() []option {
	opts := []option{{"", "Auto (running / default MT5)"}}
	have := map[string]bool{"": true}
	for _, tm := range a.mt5.terminals {
		label := tm.Name
		if tm.Running {
			label = lang.F("%s (Running)", tm.Name)
		}
		opts = append(opts, option{tm.Path, label})
		have[tm.Path] = true
	}
	if a.set.MT5Path != "" && !have[a.set.MT5Path] {
		opts = append(opts, option{a.set.MT5Path, filepath.Base(filepath.Dir(a.set.MT5Path))})
	}
	return opts
}

func (a *application) mt5Settings(t *ui.Theme, k palette) {
	if len(a.mt5.terminals) == 0 {
		a.refreshMT5Terminals()
	}
	section(t, "MetaTrader 5")
	sectionNote(t, "Works with any MetaTrader 5 terminal installed on this PC (XM, IC Markets, Exness, FTMO, etc.). Open and sign in to your MT5 terminal and Tiko automatically connects for symbols, candles, ticks, and DOM.")
	row("MT5 Terminal", func() {
		a.dropdown("MT5 Terminal", a.mt5TerminalOptions(), a.set.MT5Path, func(v string) {
			a.set.MT5Path = v
			a.settingsRevision++
		}).Tooltip(lang.T("Auto attaches to whichever MT5 terminal is running; pick a specific terminal when multiple are installed."))
		ui.Button(lang.T("Refresh")).Key("mt5-refresh-terms").OnClick(func() {
			a.refreshMT5Terminals()
			a.settingsRevision++
			a.publishUI()
		})
		if a.openMT5Exe != nil {
			ui.Button(lang.T("Browse…")).Key("mt5-browse-exe").OnClick(func() {
				p, err := a.openMT5Exe()
				if err == nil && p != "" {
					a.set.MT5Path = p
					a.settingsRevision++
					a.publishUI()
				}
			})
		}
	})
	if a.set.MT5Path != "" {
		rowHint(func() {
			ui.Text(a.set.MT5Path).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted))
		})
	}
	row("Bridge port", func() {
		portVal := ui.NewSignal(a.mt5PortInput)
		ui.TextInput(portVal).OnChange(func() { a.mt5PortInput = portVal.Peek() }).
			Placeholder(strconv.Itoa(defaultMT5Port)).Key("mt5-port").
			Style(mygostyle.Width(100), mygostyle.Height(32), mygostyle.FontSize(13), mygostyle.FontFeatures("tnum"), mygostyle.Background(k.field)).
			Label(lang.T("Bridge port"))
		ui.Show(func() bool { _, ok := validateMT5PortInput(portVal.Get()); return !ok }, func() {
			ui.Text(lang.T("Port must be an integer between 1024 and 65535")).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Grow(1), mygostyle.MinWidth(0))
		}, func() {
			ui.Text(a.mt5Feed().Base).Style(mygostyle.FontSize(12), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(0))
		})
	})
	a.checkRow(&a.mt5AutoStart, "Auto-start MT5 bridge when Tiko launches", nil, func() {
		a.set.MT5NoAutoStart = !a.mt5AutoStart
	})
	row("Status", func() {
		dotCol, statusText := k.muted, lang.T("Not connected (open MT5, then click Start / Reconnect)")
		who := cmp.Or(a.mt5.status.Company, a.mt5.status.Name)
		switch {
		case len(a.mt5List) > 0 && who != "":
			dotCol = paletteFor(t.Dark).up
			statusText = lang.F("Connected · %s · %d symbols", who, len(a.mt5List))
		case len(a.mt5List) > 0:
			dotCol = paletteFor(t.Dark).up
			statusText = lang.F("Connected · %d symbols", len(a.mt5List))
		case a.mt5.starting:
			dotCol = k.amber
			statusText = lang.T("Starting MT5 bridge…")
		case a.mt5Loading:
			dotCol = k.amber
			statusText = lang.T("Connecting to MT5…")
		case a.mt5Err != "":
			dotCol = k.down
			statusText = a.mt5Err
		}
		ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(4), mygostyle.NoShrink(true), mygostyle.Background(dotCol))
		ui.Text(statusText).Style(mygostyle.FontSize(12.5), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0))
	})
	row("Actions", func() {
		ui.Button(lang.T("Start / Reconnect")).Key("mt5-reconnect").OnClick(func() {
			if port, ok := validateMT5PortInput(a.mt5PortInput); ok {
				if port == defaultMT5Port {
					a.set.MT5Port = 0
				} else {
					a.set.MT5Port = port
				}
			}
			a.set.MT5NoAutoStart = !a.mt5AutoStart
			a.set.SearchExchange = "MT5"
			a.save()
			a.restartMT5Bridge()
		})
		if a.mt5OwnsBridge() {
			ui.Button(lang.T("Stop bridge")).Key("mt5-stop").OnClick(func() {
				a.stopMT5Bridge()
				a.mt5List, a.mt5ByID = nil, nil
				a.mt5.status = market.MT5Status{}
				a.mt5Err = ""
				a.searchGen++
				a.publishUI()
			})
		}
		ui.PrimaryButton(lang.T("Browse MT5")).Key("mt5-browse").OnClick(func() {
			a.closeSettings(false)
			a.openMT5Search()
		})
	})
	a.checkRow(&a.set.GoldProxy, "Use perpetual Gold proxy for L2 book, OI, liquidations & LIQMAP", nil, func() {
		a.goldProxyIdx.Store(0)
		a.settingsRevision++
	})
	if a.set.GoldProxy {
		row("Gold proxy venue", func() {
			a.dropdown("Gold proxy venue", []option{
				{"", "Auto (Binance → Gate)"},
				{goldProxyFallback, "Gate (GATE:XAU_USDT.P)"},
				{goldProxyVenue, "Binance (XAUUSDT.P)"},
			}, a.set.GoldProxyVenue, func(v string) {
				a.set.GoldProxyVenue = v
				a.goldProxyIdx.Store(0)
				a.settingsRevision++
			}).Tooltip(lang.T("Auto tries Binance XAUUSDT.P first and fails over to Gate XAU_USDT.P when Binance is unreachable. Basis spread may differ slightly from MT5 spot."))
		})
		rowHint(func() {
			ui.Text(lang.F("Active proxy: %s", a.effectiveGoldProxy())).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted))
		})
	}
}
