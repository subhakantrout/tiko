package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// rightRailW is the width of the TradingView-style vertical icon utility rail
// anchored along the right edge of the desktop window.
const rightRailW = 42

// ecoCalIcon is a crisp flag icon for the Economic calendar so it is visually
// distinct from the bottom bar's Go to date calendar icon.
var ecoCalIcon = svg("<path d='M3.5 13.5V2.5'/><path d='M3.5 3h9l-2 3.2 2 3.3h-9'/>")

func (a *application) railButton(t *ui.Theme, k palette, key, label, tip string, icon *ui.SVG, active bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Key(key).Label(lang.T(label)).Tooltip(tip).Style(
		s.Width(32), s.Height(32), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(6), s.Cursor(s.CursorPointer),
	)
	ink := t.TextMuted
	if active {
		ink = k.accent
		b.Style(
			s.Background(k.chosen),
			s.BorderWidth(1), s.BorderColor(k.accent.Alpha(0.45)),
		)
	} else {
		b.Style(s.Hover(s.Background(k.hover)))
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(ink))
	}).OnClick(onClick)
	return b
}

func railDivider(k palette) {
	ui.Box().Style(s.Width(20), s.Height(1), s.NoShrink(true), s.Margin(4, 0), s.Background(k.line.Alpha(0.85)))
}

// rightRail renders a compact, non-duplicating vertical utility rail along the
// right edge of desktop windows for side panels and analysis views. Actions
// that already live on the top bar (Alerts, Settings), left rail (drawing
// tools), or bottom bar (Go to date, Pine Editor) are intentionally kept in
// one place only.
func (a *application) rightRail(t *ui.Theme, k palette) {
	type railState struct {
		watch     string
		folded    bool
		book, gex bool
		tree      bool
		notes     bool
		cal       bool
		news      bool
		mkt       bool
		scr       bool
	}
	state := modelValue(a, func() railState {
		return railState{
			watch:  a.set.Chart.Watchlist,
			folded: a.set.Chart.WatchFolded,
			book:   a.set.OrderBook,
			gex:    a.set.GEX,
			tree:   a.treeOpen,
			notes:  a.notesOpen,
			cal:    a.cal.Open,
			news:   a.news.Open,
			mkt:    a.mkt.Open,
			scr:    a.scr.Open,
		}
	})
	panel(ui.Column().Key("right-rail"), k).Style(
		s.Width(rightRailW), s.Height(s.Fill), s.NoShrink(true),
		s.Padding(6, 0, 8, 0), s.Gap(3), s.Align(s.Center),
	).Label(lang.T("Utility rail")).Children(func() {
		ui.DynamicOn(state.Get, func(st railState) {
			watchOn := st.watch == "" && !st.folded
			wb := a.railButton(t, k, "rail-watchlist", "Toggle watchlist", lang.T("Watchlist (right-click for position)"), watchRightIcon, watchOn, func() {
				if a.set.Chart.Watchlist != "" {
					a.set.Chart.Watchlist = ""
					a.set.Chart.WatchFolded = false
					a.save()
					return
				}
				a.foldWatch(!a.set.Chart.WatchFolded)
			})
			wb.ContextMenu(a.menu(func(m *ui.Menu) {
				for _, o := range watchPlaces {
					key := o.key
					m.Item(lang.T(o.label)).Checked(a.set.Chart.Watchlist == key).OnClick(func() {
						a.set.Chart.Watchlist = key
						a.set.Chart.WatchFolded = false
						a.save()
					})
				}
			}))
			a.railButton(t, k, "rail-orderbook", "Toggle order book", lang.T("Order book (Alt+D)"), orderBookIcon, st.book, a.toggleOrderBook)
			a.railButton(t, k, "rail-gex", "Toggle options GEX", lang.T("Options gamma (GEX)"), gexIcon, st.gex, a.toggleGEX)
			railDivider(k)
			a.railButton(t, k, "rail-tree", "Object tree", a.tip(lang.T("Object tree: the chart's indicators, drawings and alerts"), cmdTree), layersIcon, st.tree, func() {
				if a.treeOpen {
					a.treeOpen = false
					a.publishUI()
					return
				}
				a.openTree()
			})
			a.railButton(t, k, "rail-notes", "Toggle chart notes", lang.T("Chart notes"), notesIcon, st.notes, func() {
				if a.notesOpen {
					a.notesOpen = false
					a.publishUI()
					return
				}
				a.openNotes()
			})
			a.railButton(t, k, "rail-calendar", "Toggle economic calendar", lang.T("Economic calendar"), ecoCalIcon, st.cal, func() {
				if a.cal.Open {
					a.cal.Open = false
					a.publishUI()
					return
				}
				a.openCalendar()
			})
			a.railButton(t, k, "rail-news", "Toggle symbol news", lang.T("Symbol news"), newsIcon, st.news, func() {
				if a.news.Open {
					a.news.Open = false
					a.publishUI()
					return
				}
				a.openNews()
			})
			railDivider(k)
			a.railButton(t, k, "rail-heatmap", "Toggle market heatmap", lang.T("Market heatmap"), marketMapIcon, st.mkt, func() {
				if a.mkt.Open {
					a.closeMarketMap()
					return
				}
				a.openMarketMap()
			})
			a.railButton(t, k, "rail-screener", "Toggle technical screener", lang.T("Technical screener"), screenerIcon, st.scr, func() {
				if a.scr.Open {
					a.closeScreener()
					return
				}
				a.openScreener()
			})
		})
	})
}
