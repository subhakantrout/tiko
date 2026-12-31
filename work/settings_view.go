package main

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The settings dialog, after TradingView's: its pages on the left, a page's
// rows on the right. What changes shows on the chart at once; 确认 keeps it,
// 取消, Escape or a click beside the dialog puts it back as it was.

var (
	gearIcon    = svg("<path d='M4.5 1.938h7L15 8l-3.5 6.062h-7L1 8z'/><circle cx='8' cy='8' r='2.5'/>")
	lookIcon    = svg("<circle cx='8' cy='8' r='5.5'/><path d='M8 2.5a5.5 5.5 0 0 1 0 11z' fill='currentColor'/>")
	scaleIcon   = svg("<path d='M2.5 2v11.5H14'/><path d='m5 10 3-3 2 2 3.5-4.5'/>")
	chartIcon   = svg("<rect x='2.5' y='2.5' width='11' height='11' rx='1.5'/><path d='M2.5 8h11M8 2.5v11'/>")
	dataIcon    = svg("<path d='M3 4.5c0-1.2 2.5-2 5-2s5 .8 5 2-2.5 2-5 2-5-.8-5-2z'/><path d='M3 4.5v3c0 1.2 2.5 2 5 2s5-.8 5-2v-3'/><path d='M3 7.5v3c0 1.2 2.5 2 5 2s5-.8 5-2v-3'/>")
	cacheIcon   = svg("<rect x='2' y='3' width='12' height='3.5' rx='1'/><path d='M3 6.5V12a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1V6.5M6.5 9.5h3'/>")
	syncIcon    = svg("<path d='M13 6.5A5 5 0 0 0 3.6 5M3 9.5A5 5 0 0 0 12.4 11'/><path d='M3.5 2.5V5H6M12.5 13.5V11H10'/>")
	aboutIcon   = svg("<circle cx='8' cy='8' r='6'/><path d='M8 7.3v3.9'/><circle cx='8' cy='5.1' r='.5' fill='currentColor'/>")
	networkIcon = svg("<circle cx='8' cy='8' r='6'/><path d='M2 8h12M8 2c2 1.8 2.8 3.8 2.8 6S10 12.2 8 14c-2-1.8-2.8-3.8-2.8-6S6 3.8 8 2z'/>")
	tradeIcon   = svg("<path d='M2.5 12.5 6 8.5l2.8 2.2L13.5 4.5'/><path d='M10.5 4.5h3v3'/><path d='M2.5 14.5h11'/>")
)

// settingsPages are the settings' pages; reset is what the page's 恢复默认
// puts back, nil for a page without it.
var settingsPages = []struct {
	label string
	icon  *ui.SVG
	build func(a *application, t *ui.Theme, k palette)
	reset func(a *application)
}{
	{"Appearance", lookIcon, (*application).lookPage, (*application).resetStyle},
	{"Candles", candleIcon, (*application).candlesPage, (*application).resetStyle},
	{"Chart", chartIcon, (*application).chartPage, (*application).resetStyle},
	{"Scales", scaleIcon, (*application).scalesPage, (*application).resetStyle},
	{"Data source", dataIcon, (*application).dataPage, nil},
	{"Network", networkIcon, (*application).networkPage, nil},
	{"Cache manager", cacheIcon, (*application).klineCachePage, nil},
	{"Local API", apiIcon, (*application).apiPage, nil},
	{"Sync", syncIcon, (*application).syncPage, nil},
	{"Trade", tradeIcon, (*application).tradePage, nil},
	{"Shortcuts", keysIcon, (*application).keysPage, func(a *application) { a.set.Keys = nil }},
	{"About", aboutIcon, (*application).aboutPage, nil},
}

// resetStyle puts the chart's style back to the user's saved default (or
// TradingView's defaultStyle), keeping the canvas theme.
func (a *application) resetStyle() {
	a.applyDefaultStyle(true)
}

// choice is the field handle retained by the position model.
type choice[T comparable] struct{}

func (a *application) openSettings() {
	a.refreshKlineCache()
	defer a.publishUI()
	a.before, a.editing, a.dialog = a.set.Chart, true, true
	a.styleTplMenu, a.styleTplNaming = false, false
	a.oandaBefore = a.set.Oanda
	a.goldProxyBefore = a.set.GoldProxy
	a.goldProxyVenueBefore = a.set.GoldProxyVenue
	a.mt5PathBefore, a.mt5PortBefore, a.mt5NoAutoBefore = a.set.MT5Path, a.set.MT5Port, a.set.MT5NoAutoStart
	a.mt5AutoStart = !a.set.MT5NoAutoStart
	a.mt5PortInput = strconv.Itoa(a.mt5Port())
	a.refreshMT5Terminals()
	a.proxyBefore, a.proxyTest = a.set.Proxy, proxyTest{gen: a.proxyTest.gen + 1}
	a.mailBefore, a.mailTest = a.set.Mail, mailTest{gen: a.mailTest.gen + 1}
	a.beforeTq = [2]string{a.set.TqUser, a.set.TqPass}
	a.twelveBefore, a.twelveCheck = a.set.TwelveData, twelveCheck{}
	a.ashareBefore = a.set.AShareSource
	a.beforeAPI, a.beforeAPIPort, a.aiScriptsBefore = a.set.LocalAPI, a.set.LocalAPIPort, a.set.AIScripts
	a.apiPortInput = strconv.Itoa(localAPIPort(a.set.LocalAPIPort))
	a.klineCacheInput = strconv.Itoa(normalizedKlineCacheMB(a.set.KlineCacheMB))
	c := a.set.OrderConfirm
	a.confirmAll, a.confirmBuy, a.confirmSell = !c.SkipAll, !c.SkipBuy, !c.SkipSell
	a.confirmClose, a.confirmStop, a.confirmCancel = !c.SkipClose, !c.SkipStop, !c.SkipCancel
	a.signalHookBefore, a.signalWebhookBefore, a.signalMessageBefore = a.set.AutoTrade.SignalHook, a.set.AutoTrade.SignalWebhook, a.set.AutoTrade.SignalMessage
	a.langBefore = a.lang.chosen()
	a.keysBefore = maps.Clone(a.set.Keys)
}

// openSettingsPage opens the settings on the page labeled label.
func (a *application) openSettingsPage(label string) {
	defer a.publishUI()
	a.openSettings()
	for i, pg := range settingsPages {
		if pg.label == label {
			a.page = i
			return
		}
	}
}

// closeSettings keeps the settings, or puts back what they were.
func (a *application) closeSettings(keep bool) {
	defer a.publishUI()
	a.editing, a.dialog = false, false
	a.styleTplMenu, a.styleTplNaming = false, false
	if keep {
		if limit, ok := validateKlineCacheInput(a.klineCacheInput); ok {
			a.set.KlineCacheMB = limit
			a.klines.setLimitMB(a.set.KlineCacheMB)
		} else {
			a.notify(lang.T("Invalid cache limit; kept previous value"), "")
		}
		if port, ok := validatePortInput(a.apiPortInput); ok {
			if port == defaultLocalAPIPort && a.beforeAPIPort == 0 {
				a.set.LocalAPIPort = 0
			} else {
				a.set.LocalAPIPort = port
			}
		} else {
			a.set.LocalAPIPort = a.beforeAPIPort
			a.apiPortInput = strconv.Itoa(localAPIPort(a.beforeAPIPort))
			a.notify(lang.T("Invalid API port (must be 1024–65535); kept previous port"), "")
		}
		if a.set.Chart.Scale != a.before.Scale {
			a.clearCompareAutoPct()
		}
		a.set.OrderConfirm = orderConfirmSettings{
			SkipAll: !a.confirmAll, SkipBuy: !a.confirmBuy, SkipSell: !a.confirmSell,
			SkipClose: !a.confirmClose, SkipStop: !a.confirmStop, SkipCancel: !a.confirmCancel,
		}
		a.applyAShareSource(a.set.AShareSource)
		if a.set.Proxy != a.proxyBefore {
			if _, err := a.set.Proxy.url(); err != nil {
				a.notify(lang.F("Invalid proxy settings, keeping the previous ones: %s", err.Error()), "")
				a.set.Proxy = a.proxyBefore
			} else {
				a.applyProxy()
				a.reconnect()
			}
		}
		if port, ok := validateMT5PortInput(a.mt5PortInput); ok {
			if port == defaultMT5Port && a.mt5PortBefore == 0 {
				a.set.MT5Port = 0
			} else {
				a.set.MT5Port = port
			}
		} else {
			a.set.MT5Port = a.mt5PortBefore
			a.mt5PortInput = strconv.Itoa(a.mt5Port())
			a.notify(lang.T("Invalid MT5 port (must be 1024–65535); kept previous port"), "")
		}
		a.set.MT5NoAutoStart = !a.mt5AutoStart
		a.save()
		if a.set.MT5Path != a.mt5PathBefore || a.set.MT5Port != a.mt5PortBefore {
			a.restartMT5Bridge()
		}
		if a.set.GoldProxy != a.goldProxyBefore || a.set.GoldProxyVenue != a.goldProxyVenueBefore {
			a.goldProxyIdx.Store(0)
			a.restartGoldFeeds()
		}
		if a.set.Oanda != a.oandaBefore {
			a.applyOanda()
		}
		a.syncLocalAPI()
		if a.set.TwelveData != a.twelveBefore {
			a.applyTwelve()
		}
		if [2]string{a.set.TqUser, a.set.TqPass} != a.beforeTq {
			a.applyTq()
		}
	} else {
		if a.set.Chart.Theme != a.before.Theme {
			applyTheme(a.before.Theme)
		}
		a.set.Chart = a.before
		a.set.Oanda = a.oandaBefore
		a.set.GoldProxy = a.goldProxyBefore
		a.set.GoldProxyVenue = a.goldProxyVenueBefore
		a.set.MT5Path, a.set.MT5Port, a.set.MT5NoAutoStart = a.mt5PathBefore, a.mt5PortBefore, a.mt5NoAutoBefore
		a.mt5AutoStart = !a.set.MT5NoAutoStart
		a.mt5PortInput = strconv.Itoa(a.mt5Port())
		a.set.Proxy, a.set.Mail = a.proxyBefore, a.mailBefore
		a.set.TqUser, a.set.TqPass = a.beforeTq[0], a.beforeTq[1]
		a.set.TwelveData = a.twelveBefore
		a.set.AShareSource = a.ashareBefore
		a.set.LocalAPI, a.set.LocalAPIPort, a.set.AIScripts = a.beforeAPI, a.beforeAPIPort, a.aiScriptsBefore
		a.apiPortInput = strconv.Itoa(localAPIPort(a.set.LocalAPIPort))
		a.set.AutoTrade.SignalHook, a.set.AutoTrade.SignalWebhook, a.set.AutoTrade.SignalMessage = a.signalHookBefore, a.signalWebhookBefore, a.signalMessageBefore
		if a.lang.chosen() != a.langBefore {
			a.lang.choose(a.langBefore)
		}
		a.set.Keys = a.keysBefore
	}
}

// language is the language Tiko shows, as the user chose it: "" follows
// the system's, else "zh-Hans", "zh-Hant", "en", "es" or "ar". The app's is MyGo's, which keeps
// the choice for the next launches; ownLanguage stands in for it in tests.
type language struct {
	chosen func() string
	choose func(tag string)
}

func ownLanguage() language {
	var tag string
	return language{
		chosen: func() string { return tag },
		choose: func(t string) { tag = t; lang.Set(cmp.Or(t, "en")) },
	}
}

// languages are those Tiko speaks.
var languages = []option{{"", "System"}, {"en", "English"}}

// gearButton opens the settings.
func (a *application) gearButton(t *ui.Theme, k palette) {
	b := ui.ButtonBase().Key("gear").Style(s.Width(32), s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.Cursor(s.CursorPointer)).Label(lang.T("Chart settings")).Tooltip(lang.T("Chart settings"))
	b.Style(s.Hover(s.Background(k.hover)))
	b.Children(func() {
		ui.Icon(gearIcon).Style(s.Width(19), s.Height(19), s.TextColor(t.TextMuted))
	}).OnClick(func() {
		a.openSettings()
	})
}

func (a *application) settingsDialog(t *ui.Theme, k palette) {
	c := ui.Current()
	if a.editing && !a.dialog { // closed by Escape or a click beside it
		a.closeSettings(false)
	}
	if !a.dialog {
		return
	}
	page := modelValue(a, func() int { return a.page })
	revision := modelValue(a, func() int { return a.settingsRevision })
	wh := func() float32 { return min(680, c.Size().Get().Height-48) }
	dialogBase(&a.dialog, func(backdrop, panel ui.Element) {
		dialogBackdrop(backdrop)

		panel.Style(s.Width(760), s.Height(wh))
		if a.phone {
			a.dialogSize(panel, c.Size(), 760, 680, 12)
		}
		dialogCard(panel, 12).Label(lang.T("Chart settings"))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			dialogHeader(t, k, "Settings", "Close settings", func() { a.closeSettings(false) })
			// A phone has the pages over what they set, not beside it.
			body := ui.Row()
			if a.phone {
				body = ui.Column()
			}
			body.Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				if a.phone {
					ui.DynamicOn(page.Get, func(i int) {
						labels := make([]string, len(settingsPages))
						for j, pg := range settingsPages {
							labels[j] = pg.label
						}
						phoneChips(t, k, "set-pages", labels, i, func(j int) {
							a.page = j
							a.publishUI()
						})
					})
				} else {
					ui.Column().Style(s.Width(188), s.NoShrink(true), s.Height(s.Fill), s.Padding(s.Pad(4, 12, 12, 12).Logical()), s.Gap(2), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.RGBA(255, 255, 255, 0.06))).Children(func() {
						ui.DynamicOn(page.Get, func(int) {
							for i, pg := range settingsPages {
								a.pageButton(t, k, i, pg.label, pg.icon)
							}
						})
					})
				}
				ui.DynamicOn(func() [2]int { return [2]int{page.Get(), revision.Get()} }, func(state [2]int) {
					i := state[0]
					pg := settingsPages[i]
					view := ui.ScrollView().Key("settings-"+pg.label).Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0))
					pad := s.Padding(s.Pad(0, 32, 24, 24).Logical())
					if a.phone {
						view.Style(s.Width(s.Fill), s.MinHeight(0))
						pad = s.Padding(0, 14, 24, 14)
					}
					view.Children(func() {
						ui.Column().Style(s.Width(s.Fill), pad).Children(func() {
							pg.build(a, t, k)
						})
					})
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Height(64), s.NoShrink(true), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.BorderColor(s.RGBA(255, 255, 255, 0.08)), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.DynamicOn(page.Get, func(i int) {
					switch {
					case i < 4:
						a.settingsTemplateButton(t, k)
					case settingsPages[i].reset != nil:
						ui.Button(lang.T("Reset to defaults")).OnClick(func() {
							settingsPages[a.page].reset(a)
							a.settingsRevision++
							a.publishUI()
						})
					}
				})
				ui.Box().Style(s.Grow(1))
				modalCancelButton(lang.T("Cancel"), func() {
					a.closeSettings(false)
				})
				modalOkButton(lang.T("OK"), func() {
					a.closeSettings(true)
				})
			})
		})
	}, func() { a.closeSettings(false) })
}

func (a *application) pageButton(t *ui.Theme, k palette, i int, label string, icon *ui.SVG) {
	key, label := label, lang.T(label)
	b := ui.Row().Key("page-"+key).Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Gap(11), s.Align(s.Center), s.Radius(8), s.Cursor(s.CursorPointer)).Label(label)
	col, iconCol, weight := s.Hex("#b2b5be"), s.Hex("#9598a1"), 400
	switch {
	case i == a.page:
		b.Style(s.Background(k.sel))
		col, iconCol, weight = s.Hex("#f3f4f6"), s.Hex("#f3f4f6"), 600
	default:
		b.Style(s.Hover(s.Background(k.hover)))
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(iconCol))
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(col), s.SingleLine(true))
	})
	b.OnClick(func() {
		a.page = i
		a.publishUI()
	})
}

// The helpers below take English strings as their keys and display them in the
// active language.

func section(t *ui.Theme, title string) {
	microSection(t, title)
}

// sectionNote says what a section is for, under its title.
func sectionNote(t *ui.Theme, title string) {
	ui.Text(lang.T(title)).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(0, 0, 8, 0))
}

// buttonsRight is a row of buttons at the dialog's right edge, as its own 取消
// and 确认 are: the main one last.
func buttonsRight(buttons func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(6, 0, 0, 0), s.Align(s.Center), s.Justify(s.End)).Children(buttons)
}

// checkW is how far a dependent check box sits under the one that controls it.
const checkW = 24

// row is a setting: its name, and the controls beside it, which wrap where
// they are too long for the dialog.
func row(name string, controls func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(lang.T(name)).Style(s.FontSize(13), s.Width(150), s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(controls)
	})
}

// rowHint is what is said of the row above it, under its controls.
func rowHint(build func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(4, 0, 8, 162).Logical()), s.Gap(6)).Children(build)
}

// checkRow is a setting switched by a check box, with what else it takes
// beside it; with nothing else its name takes the row.
func (a *application) checkRow(on *bool, name string, controls func(), changed ...func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Gap(12), s.Align(s.Center)).Children(func() {
		onValue := ui.NewSignal(*on)
		box := ui.Checkbox(onValue, lang.T(name)).OnChange(func() {
			*on = onValue.Peek()
			for _, fn := range changed {
				fn()
			}
			a.publishUI()
			a.cell.repaintData()
		}).Key("check-" + name)
		if controls != nil {
			box.Style(s.Width(150), s.Shrink(0))
			ui.Row().Style(s.Grow(1), s.Gap(8), s.Align(s.Center)).Children(controls)
		}
	})
}

// dropdown is a drop-down of opts showing the one keyed cur; set takes what the
// user picks.
func (a *application) dropdown(key string, opts []option, cur string, set func(string)) ui.Element {
	selected := ui.NewSignal(lang.T(labelOf(opts, cur)))
	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = lang.T(o.label)
	}
	sel := ui.Select(selected, labels).OnChange(func() {
		if i := slices.Index(labels, selected.Peek()); i >= 0 {
			set(opts[i].key)
			a.publishUI()
			a.cell.repaintData()
		}
	}).Key(key).Style(s.Width(240)).Label(lang.T(key))
	if narrow() { // a phone's row is narrower than the list's least width
		sel.Style(s.Shrink(1), s.MinWidth(0))
	}
	return sel
}

// well follows the effective color, including inherited defaults.
func (a *application) well(key string, read func() (s.Color, hexColor), set func(hexColor)) ui.Element {
	theme := ui.Current().Theme()
	current, _ := read()
	return a.drawingColorControl(theme, chromePalette(), key, current, set, false, read)
}

// upDown is a pair of color wells, for rising and for falling bars.
func (a *application) upDown(key string, up, down *hexColor, defaults func() (s.Color, s.Color)) {
	a.well(key+"Up", func() (s.Color, hexColor) { def, _ := defaults(); return up.or(def), *up }, func(h hexColor) { *up = h }).Label(lang.F("%s %s color", lang.T(key), lang.T("Up"))).Tooltip(lang.T("Up"))
	a.well(key+"Down", func() (s.Color, hexColor) { _, def := defaults(); return down.or(def), *down }, func(h hexColor) { *down = h }).Label(lang.F("%s %s color", lang.T(key), lang.T("Down"))).Tooltip(lang.T("Down"))
}

// lookPage is what the window looks like and speaks, the things looked for
// first: the theme, the language, the zoom and where the watchlist goes.
func (a *application) lookPage(t *ui.Theme, k palette) {
	st := &a.set.Chart
	section(t, "Window")
	row("Theme", func() {
		a.dropdown("Theme", themes, st.Theme, func(v string) {
			st.Theme = v
			applyTheme(v)
		})
	})
	rowHint(func() {
		ui.Text(lang.T("Applies to the chart canvas; sidebars, bars, window controls, and dialogs stay dark slate.")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
	})
	row("Interface zoom", func() {
		a.dropdown("Interface zoom", zooms, strconv.FormatFloat(a.uiZoom(), 'f', -1, 64), func(v string) { st.Zoom, _ = strconv.ParseFloat(v, 64) }).
			Tooltip(lang.F("Zooms the whole window, its text, icons and charts; %s and %s do too, and %s goes back to actual size", keyZoomIn.keys[0], keyZoomOut.keys[0], keyZoomReset.keys[0]))
	})
	row("Tab width", func() {
		cur := ""
		if st.TabWidth != 0 {
			cur = strconv.FormatFloat(st.TabWidth, 'f', -1, 64)
		}
		a.dropdown("Tab width", tabWidths, cur, func(v string) { st.TabWidth, _ = strconv.ParseFloat(v, 64) }).
			Tooltip(lang.T("Width of each tab at the top; tabs narrow together when the strip is full, and text that does not fit ends with an ellipsis"))
	})
	row("Watchlist", func() {
		a.dropdown("Watchlist", watchPlaces, st.Watchlist, func(v string) { st.Watchlist = v }).
			Tooltip(lang.T("Where the search and the watchlist go. The button at the top right switches it too; under the chart, drag its top edge to resize it"))
	})
}

// candlesPage is how the bars are drawn: their type, their colors, and what
// else goes with them.
func (a *application) candlesPage(t *ui.Theme, k palette) {
	st := &a.set.Chart
	section(t, "Type")
	row("Chart type", func() { a.dropdown("Chart type", chartTypes, st.Type, func(v string) { st.Type = v }) })
	ui.Show(modelValue(a, func() bool { return st.Type == "renko" }), func() {
		step := 0.01
		if len(a.bars) > 0 {
			step = max(math.Pow(10, -float64(a.chartDecimals(a.bars[len(a.bars)-1].C))), 1e-8)
		}
		row("Box size", func() {
			renkoBoxValue := ui.NewSignal(st.RenkoBox)
			ui.NumberInput(renkoBoxValue, 0, 1e12, step, preciseInput).OnChange(func() { st.RenkoBox = renkoBoxValue.Peek() }).Key("renko-box").Style(s.NoShrink(true)).Label(lang.T("Box size"))
			ui.Text(lang.T("0 for Auto (ATR)")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0))
		})
		a.checkRow(&st.RenkoWicks, "Show wicks", func() {
			ui.Text(lang.T("Highs and lows then include the wicks, which changes indicators, backtests and automatic trading that is running")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0))
		})
	})
	ui.Show(modelValue(a, func() bool { return st.Type == "footprint" }), func() {
		tier, detail := a.orderflowTier(a.symbol)
		row("Data tier", func() {
			pill(tier, k.accent, 20)
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0))
		})
		row("Footprint mode", func() {
			a.dropdown("Footprint mode", fpModes, st.FPMode, func(v string) { st.FPMode = v })
		})
		row("Imbalance ratio", func() {
			ratio := st.FPImbRatio
			if ratio <= 0 {
				ratio = fpImbalance
			}
			rv := ui.NewSignal(ratio)
			ui.NumberInput(rv, 1.5, 20, 0.5, preciseInput).OnChange(func() { st.FPImbRatio = rv.Peek(); a.cell.repaintData() }).Key("fp-imb-ratio").Style(s.NoShrink(true)).Label(lang.T("Imbalance ratio"))
			ui.Text(lang.T("× diagonal opposite")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		})
		row("Min imbalance vol", func() {
			mv := ui.NewSignal(st.FPImbMin)
			ui.NumberInput(mv, 0, 1e9, 1, preciseInput).OnChange(func() { st.FPImbMin = mv.Peek(); a.cell.repaintData() }).Key("fp-imb-min").Style(s.NoShrink(true)).Label(lang.T("Min imbalance vol"))
			ui.Text(lang.T("0 for Auto")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		})
		va, stacked, unf, stats := !st.FPNoVA, !st.FPNoStacked, !st.FPNoUnfinished, !st.FPNoStats
		a.checkRow(&va, "Value Area (70%)", nil, func() { st.FPNoVA = !va })
		a.checkRow(&stacked, "Stacked imbalances (3+)", nil, func() { st.FPNoStacked = !stacked })
		a.checkRow(&unf, "Unfinished auctions", nil, func() { st.FPNoUnfinished = !unf })
		a.checkRow(&stats, "Bar stats (Δ / Δ% / Vol)", nil, func() { st.FPNoStats = !stats })
	})
	section(t, "Color")
	row("Quick colors", func() {
		dark := a.chartDark()
		def := paletteFor(dark)
		ui.Button(lang.T("Green up, red down")).OnClick(func() {
			st.colors(hexColor{}, hexColor{}, hexColor{})
			a.settingsRevision++
			a.publishUI()
			a.cell.repaintData()
		})
		ui.Button(lang.T("Red up, green down")).OnClick(func() {
			st.colors(hexColor(def.down), hexColor(def.up), hexColor{})
			a.settingsRevision++
			a.publishUI()
			a.cell.repaintData()
		})
		ui.Button(lang.T("White up, black down")).OnClick(func() {
			st.mono(dark)
			a.settingsRevision++
			a.publishUI()
			a.cell.repaintData()
		})
	})
	def := st.palette(a.chartDark())
	bodyColors := func() (s.Color, s.Color) { return def.up, def.down }
	barColors := func() (s.Color, s.Color) { return st.Up.or(def.up), st.Down.or(def.down) }
	a.checkRow(&st.Body, "Body", func() { a.upDown("Body", &st.Up, &st.Down, bodyColors) })
	a.checkRow(&st.Borders, "Border", func() { a.upDown("Border", &st.BorderUp, &st.BorderDown, barColors) })
	a.checkRow(&st.Wick, "Wick", func() { a.upDown("Wick", &st.WickUp, &st.WickDown, barColors) })
	row("Line and area", func() {
		a.well("Line", func() (s.Color, hexColor) { return st.Line.or(k.accent), st.Line }, func(h hexColor) { st.Line = h })
	})
	// What reads on the chart in the up and down colors: the last price's
	// label and line, the legend, the top bar's price, the watchlist's moves.
	row("Labels and text", func() {
		a.dropdown("Labels and text", inkModes, st.Ink, func(v string) { st.Ink = v }).
			Tooltip(lang.T("The colors of the price labels, the legend and the changes; when the body color is too close to the background, the border color instead"))
	})
	ui.Show(modelValue(a, func() bool { return st.Ink == "custom" }), func() {
		row("Text color", func() {
			a.upDown("Text", &st.InkUp, &st.InkDown, func() (s.Color, s.Color) {
				auto := *st
				auto.Ink = ""
				colors := def
				colors.bodyUp, colors.bodyDown = barColors()
				colors = colors.withInk(&auto, st.Background.or(colors.bg))
				return colors.up, colors.down
			})
		})
	})
	a.checkRow(&st.PrevClose, "Color bars by the previous close", nil)

	section(t, "View")
	a.checkRow(&st.Volume, "Volume", nil)
	row("Precision", func() {
		a.dropdown("Precision", precisions, strconv.Itoa(st.Precision), func(v string) { st.Precision, _ = strconv.Atoi(v) })
	})
	row("Double-click chart", func() {
		a.dropdown("Double-click chart", dblClicks, st.DoubleClick, func(v string) { st.DoubleClick = v })
	})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Align(s.Center)).Children(func() {
		clickIntradayValue := ui.NewSignal(st.ClickIntraday)
		ui.Checkbox(clickIntradayValue, lang.T("Click opens intraday")).OnChange(func() { st.ClickIntraday = clickIntradayValue.Peek() }).Key("check-Click opens intraday").
			Tooltip(lang.T("On a daily chart, right-click to open that day's intraday chart; enable this to open it with a single click too"))
	})
}

// chartPage is the chart's own face: its background, lines, legend and
// margins.
func (a *application) chartPage(t *ui.Theme, _ palette) {
	st := &a.set.Chart
	k := chartPalette(a.chartDark(), st)
	section(t, "Background and grid")
	row("Background", func() {
		a.well("Background", func() (s.Color, hexColor) { return st.Background.or(k.bg), st.Background }, func(h hexColor) { st.Background = h })
	})
	a.checkRow(&st.VertGrid, "Vertical grid lines", func() {
		a.well("Vertical grid color", func() (s.Color, hexColor) { return st.VertColor.or(k.grid), st.VertColor }, func(h hexColor) { st.VertColor = h })
	})
	a.checkRow(&st.HorzGrid, "Horizontal grid lines", func() {
		a.well("Horizontal grid color", func() (s.Color, hexColor) { return st.HorzColor.or(k.grid), st.HorzColor }, func(h hexColor) { st.HorzColor = h })
	})
	a.checkRow(&st.Breaks, "Session breaks", func() {
		a.well("Session break color", func() (s.Color, hexColor) { return st.BreakColor.or(k.breaks()), st.BreakColor }, func(h hexColor) { st.BreakColor = h })
		a.dropdown("Session break style", crossStyles, st.BreakStyle, func(v string) { st.BreakStyle = v }).Style(s.Width(120))
		a.dropdown("Session break width", lineWidths, strconv.Itoa(st.BreakWidth), func(v string) { st.BreakWidth, _ = strconv.Atoi(v) }).Style(s.Width(96))
	})
	row("Crosshair", func() {
		a.well("Crosshair color", func() (s.Color, hexColor) { return st.Cross.or(k.cross), st.Cross }, func(h hexColor) { st.Cross = h })
		a.dropdown("Crosshair style", crossStyles, st.CrossStyle, func(v string) { st.CrossStyle = v }).Style(s.Width(120))
	})
	a.checkRow(&st.Watermark, "Watermark", func() {
		a.well("Watermark color", func() (s.Color, hexColor) { return st.WatermarkColor.or(k.text.Alpha(0.07)), st.WatermarkColor }, func(h hexColor) { st.WatermarkColor = h })
		cur := ""
		if st.WatermarkSize != 0 {
			cur = strconv.FormatFloat(st.WatermarkSize, 'f', -1, 64)
		}
		a.dropdown("Watermark size", watermarkSizes, cur, func(v string) { st.WatermarkSize, _ = strconv.ParseFloat(v, 64) }).Style(s.Width(96))
	})

	section(t, "Legend")
	a.checkRow(&st.Title, "Symbol name and interval", nil)
	if st.Title {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(s.Pad(0, 0, 0, checkW).Logical()), s.Align(s.Center)).Children(func() {
			logoValue := ui.NewSignal(st.Logo)
			ui.Checkbox(logoValue, lang.T("Symbol logo")).OnChange(func() { st.Logo = logoValue.Peek() }).Key("check-Symbol logo")
		})
	}
	a.checkRow(&st.Values, "Open, high, low, close", nil)
	a.checkRow(&st.Change, "Bar change", nil)
	a.checkRow(&st.VolumeValue, "Volume", nil)
	a.checkRow(&st.IndTitles, "Indicator titles", nil)
	if st.IndTitles {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(s.Pad(0, 0, 0, checkW).Logical()), s.Align(s.Center)).Children(func() {
			inputsValue := ui.NewSignal(st.IndInputs)
			ui.Checkbox(inputsValue, lang.T("Indicator inputs")).OnChange(func() { st.IndInputs = inputsValue.Peek() }).Key("check-Indicator inputs")
		})
	}
	a.checkRow(&st.IndLegendValues, "Indicator values", nil)

	section(t, "Margins")
	margin := func(name string, v *float64, hi float64, unit string) {
		row(name, func() {
			vValue := ui.NewSignal(*v)
			ui.NumberInput(vValue, 0, hi, 1).OnChange(func() { *v = vValue.Peek() }).Key("margin-" + name).Style(s.NoShrink(true)).Label(lang.T(name))
			ui.Text(lang.T(unit)).Style(s.FontSize(13), s.TextColor(t.TextMuted))
		})
	}
	margin("Top", &st.TopMargin, 40, "%")
	margin("Bottom", &st.BottomMargin, 60, "%")
	margin("Right", &st.RightBars, 200, "bars")
	a.checkRow(&st.LockEdges, "Keep scrolling and zooming within the first and last bars", nil)
}

// scalesPage is the price and time axes: how they scale, what they label,
// and the time they tell.
func (a *application) scalesPage(t *ui.Theme, _ palette) {
	st := &a.set.Chart
	k := chartPalette(a.chartDark(), st)
	section(t, "Price scale")
	row("Scale mode", func() { a.dropdown("Scale mode", scaleModes, st.Scale, func(v string) { st.Scale = v }) })
	row("Auto scale", func() {
		autoValue := ui.NewSignal(!st.HoldScale)
		ui.Checkbox(autoValue, lang.T("On for new charts")).OnChange(func() { st.HoldScale = !autoValue.Peek() }).Key("check-On for new charts").
			Tooltip(lang.T("Unchecked, a new chart, or one switched to another market or interval, keeps its price scale at the range it first shows instead of fitting the bars; turn on Auto-scale prices from the right-click menu at any time"))

		priceOnlyValue := ui.NewSignal(st.PriceOnly)
		ui.Checkbox(priceOnlyValue, lang.T("Scale price chart only")).OnChange(func() { st.PriceOnly = priceOnlyValue.Peek(); a.publishUI(); a.cell.repaintData() }).Key("check-Scale price chart only").Style(s.Margin(s.Pad(0, 0, 0, 12).Logical()))
	})
	row("Auto and log buttons", func() {
		a.dropdown("Auto and log buttons", buttonModes, st.Buttons, func(v string) { st.Buttons = v })
	})
	row("Axis text", func() {
		a.well("Scale text color", func() (s.Color, hexColor) { return st.TextColor.or(k.muted), st.TextColor }, func(h hexColor) { st.TextColor = h })
		a.dropdown("Scale text size", textSizes, strconv.Itoa(int(st.TextSize)), func(v string) { st.TextSize, _ = strconv.ParseFloat(v, 64) }).Style(s.Width(120))
	})
	a.checkRow(&st.NoOverlap, "No overlapping labels", nil)

	section(t, "Price labels and lines")
	row("Last price", func() { a.dropdown("Last price", lastPrices, st.LastPrice, func(v string) { st.LastPrice = v }) })
	row("High and low of the visible range", func() {
		highLowMarksValue := ui.NewSignal(st.HighLowMarks)
		ui.Checkbox(highLowMarksValue, lang.T("Beside the bars")).OnChange(func() { st.HighLowMarks = highLowMarksValue.Peek() }).Key("check-HighLowBesideBars").
			Tooltip(lang.T("Label the prices at the tip of the highest bar's wick and of the lowest bar's, moving with the bars"))

		highLowValue := ui.NewSignal(st.HighLow)
		ui.Checkbox(highLowValue, lang.T("On the price axis")).OnChange(func() { st.HighLow = highLowValue.Peek() }).Key("check-HighLowPriceAxis").Style(s.Margin(s.Pad(0, 0, 0, 12).Logical()))
	})
	a.checkRow(&st.Countdown, "Countdown to bar close", nil)
	a.checkRow(&st.IndValues, "Indicators' last values", nil)

	section(t, "Time")
	row("Time zone", func() { a.dropdown("Time zone", timeZones, st.Zone, func(v string) { st.Zone = v }) })
	row("Day starts at", func() {
		a.dropdown("Day starts at", dayStarts(st), st.BreakZone, func(v string) { st.BreakZone = v }).
			Tooltip(lang.T("00:00 UTC aligns daily candles and session breaks for crypto. Commodities, Forex, Indian market, and MT5 symbols follow their own exchange or broker day boundaries."))
	})
	row("Date format", func() {
		a.dropdown("Date format", dateFormats, st.DateFormat, func(v string) { st.DateFormat = v })
	})
	clock := ""
	if st.Clock12 {
		clock = "12"
	}
	row("Time format", func() { a.dropdown("Time format", clocks, clock, func(v string) { st.Clock12 = v == "12" }) })
	a.checkRow(&st.Weekday, "Day of the week on labels", nil)
}

// dayStarts are when a day may begin for the day lines. UTC's midnight
// reads in the chart's time too, unless the chart tells time in UTC.
func dayStarts(st *style) []option {
	utc := lang.T("00:00 UTC")
	now := time.Now().UTC()
	if at := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).In(st.loc()); at.Hour() != 0 || at.Minute() != 0 {
		utc = lang.F("00:00 UTC (%s chart time)", at.Format("15:04"))
	}
	return []option{{"", "00:00 in the chart's time zone"}, {"utc", utc}}
}

func validateKlineCacheInput(input string) (int, bool) {
	input = strings.TrimSpace(input)
	if input == "" {
		return defaultKlineCacheMB, true
	}
	limit, err := strconv.Atoi(input)
	return limit, err == nil && limit >= 1 && limit <= maxKlineCacheMB
}

// dataPage configures MetaTrader 5 and summarizes the built-in keyless feeds
// for crypto, perpetuals, commodities, forex, and the Indian market.
func (a *application) dataPage(t *ui.Theme, k palette) {
	a.mt5Settings(t, k)
	section(t, "Built-in Live Feeds")
	sectionNote(t, "Active automatically with no API keys required:")
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(6), s.Background(k.field)).Children(func() {
		for _, g := range []struct{ market, source string }{
			{"MT5", "Local MetaTrader 5 terminal (any broker, read-only)"},
			{"Crypto", "Bybit spot & Gate / Binance / MEXC / Bitget / Hyperliquid"},
			{"Commodities", "Yahoo Finance CME metals & energy (GC, MGC, SI, CL, MCL, NG, HG)"},
			{"Forex", "Yahoo Finance FX pairs & DXY"},
			{"Indian market", "Yahoo Finance NSE & BSE indices and equities"},
		} {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(lang.T(g.market)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.accent), s.Width(104), s.NoShrink(true))
				ui.Text(lang.T(g.source)).Style(s.FontSize(12), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0))
			})
		}
	})
}

// oandaEnvs are the two accounts OANDA takes: the practice one, and the live.
var oandaEnvs = []option{{"practice", "Demo"}, {"live", "Live"}}

// oandaSettings is the OANDA account the bars and prices come from: its
// environment, token and account. 确认 reads its markets again.
func (a *application) oandaSettings(t *ui.Theme, k palette) {
	o := &a.set.Oanda
	env := "practice"
	if o.Live {
		env = "live"
	}
	section(t, "OANDA")
	sectionNote(t, "OANDA account forex, metals and CFDs; bars and prices are OANDA's mid prices. Once the token and account are filled in and confirmed, all of that account's markets appear in the search.")
	row("Environment", func() { a.dropdown("Environment", oandaEnvs, env, func(v string) { o.Live = v == "live" }) })
	row("Account", func() {
		account := ui.NewSignal(o.Account)
		ui.TextInput(account).OnChange(func() { o.Account = account.Peek() }).Key("oanda-account").
			Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.FontFeatures("tnum"), s.Background(k.field)).Label(lang.T("Account"))
	})
	row("API Token", func() {
		token := ui.NewSignal(o.Token)
		ui.TextInput(token).OnChange(func() { o.Token = token.Peek() }).Password(true).Key("oanda-token").
			Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T("API Token"))
	})
	rowHint(func() {
		ui.Text(lang.T("The token is created under Manage API Access in OANDA's back office and stays in this computer's credential store, or in the settings file where there is none.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		if o.Account != "" && !oandaAccountOK(o.Account) {
			ui.Text(lang.T("The account is digits and dashes, as 101-001-1234567-001 reads; a malformed one loads none of its markets.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		}
	})
}

// apiPage is the local HTTP API that AI assistants and scripts on this
// machine drive the charts through.
func (a *application) apiPage(t *ui.Theme, k palette) {
	c := ui.Current()
	section(t, "Local AI / Agent API")
	sectionNote(t, "Let local AI assistants or scripts read chart state, bars, and PNG snapshots, or switch symbols, add alerts, draw levels, and log notes. Listens strictly on 127.0.0.1 loopback only.")
	a.checkRow(&a.set.LocalAPI, "Enable local HTTP API (127.0.0.1 only)", nil)

	row("API port", func() {
		apiPortInputValue := ui.NewSignal(a.apiPortInput)
		ui.TextInput(apiPortInputValue).OnChange(func() { a.apiPortInput = apiPortInputValue.Peek() }).
			Placeholder("19836").Key("local-api-port").Style(s.Width(120), s.Height(32), s.FontSize(13), s.FontFeatures("tnum"), s.Background(k.field)).Label(lang.T("API port"))
		ui.Show(func() bool { _, ok := validatePortInput(apiPortInputValue.Get()); return !ok }, func() {
			ui.Text(lang.T("Port must be 1024–65535 (blank uses 19836)")).Style(s.FontSize(12), s.TextColor(k.down), s.Grow(1), s.MinWidth(0))
		}, func() {
			ui.Text(lang.T("Default 19836; click OK to apply")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0))
		})
	})
	row("Status", func() {
		dotCol, statusText := k.muted, lang.T("Disabled")
		switch {
		case a.api != nil && a.apiAddr != "":
			dotCol = paletteFor(t.Dark).up
			statusText = lang.F("Running: http://%s", a.apiAddr)
		case a.apiErr != "":
			dotCol = k.down
			statusText = lang.F("Failed to start: %s", a.apiErr)
		}
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(dotCol))
		ui.Text(statusText).Style(s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0))
	})
	section(t, "MCP")
	sectionNote(t, "HTTP and MCP provide the same chart, market data, Pine script, and drawing operations. Both can discover and use every UI drawing tool. HTTP lists tools at /api/tools; MCP uses the connection command below.")
	cmd := func(key string) string {
		return "claude mcp add --transport http tiko http://127.0.0.1:" + strconv.Itoa(localAPIPort(a.set.LocalAPIPort)) + "/mcp --header \"Authorization: Bearer " + key + "\""
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(10), s.Align(s.Center), s.Radius(6), s.Background(k.field)).Children(func() {
		ui.Text(cmd("••••••")).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0))
		ui.Button(lang.T("Copy")).Key("mcp-copy").OnClick(func() {
			a.ensureLocalAPIKey()
			c.WriteClipboard(cmd(a.set.LocalAPIKey))
			a.notify(lang.T("Copied"), "")
		})
	})
	a.checkRow(&a.set.AIScripts, "Let AI change scripts", nil)
	ui.Text(lang.T("AI can then create and rewrite your Pine scripts. The version before a change stays in the backup folder of your scripts folder. A script that does not compile is not saved, and one that is auto-trading or sending signals to a webhook cannot be changed. If you added Tiko before, remove it and add it again with the command above.")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(s.Pad(0, 0, 8, checkW).Logical()))
	ui.Text(lang.F("Tools: %s", mcpToolNames())).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(6, 0, 0, 0))
	section(t, "Endpoints")
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Radius(6), s.Background(k.field)).Children(func() {
		for _, g := range []struct{ method, paths string }{
			{"GET", "/api/state  /api/bars  /api/export.csv  /api/snapshot.png  /api/notes"},
			{"GET", "/api/drawing/tools  /api/drawing"},
			{"GET", "/api/tools  /api/pine  /api/drawing/defaults"},
			{"POST", "/api/chart  /api/alert  /api/drawing  /api/notes"},
			{"POST", "/api/tools/{name}  /api/pine  /api/drawing/{operation}"},
			{"PATCH", "/api/drawing"},
			{"DELETE", "/api/drawing"},
			{"MCP", "POST /mcp"},
		} {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(g.method).Style(s.FontSize(11.5), s.FontWeight(700), s.TextColor(k.accent), s.Width(40), s.NoShrink(true))
				ui.Text(g.paths).Style(s.FontSize(12), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0))
			})
		}
	})
}

// syncPage carries the setup to other machines: in a file exported and
// imported, or through a folder they all sync.
func (a *application) syncPage(t *ui.Theme, k palette) {
	type folderStatus struct {
		dir, message   string
		at             time.Time
		lock           syncLock
		form, deriving bool
		keyErr, note   string
		login          bool
		googleErr      string
		waits          bool
	}
	status := modelValue(a, func() folderStatus {
		return folderStatus{a.syncTarget(), a.syncer.err, a.set.SyncAt, a.syncLockNow(), a.syncer.keyForm, a.syncer.deriving, a.syncer.keyErr, a.syncer.keyNote, a.syncer.login != nil, a.syncer.googleErr, a.syncer.waits}
	})
	ui.DynamicOn(status.Get, func(folderStatus) { a.syncFolderControls(t, k) })
}

func (a *application) syncFolderControls(t *ui.Theme, k palette) {
	section(t, "Config file")
	sectionNote(t, "Save watchlists, workspaces, indicator templates, drawings, alerts, notes and your own indicator scripts in one file to import on another computer. Accounts, keys, the proxy, webhook addresses and the local API stay on this computer.")
	buttonsRight(func() {
		ui.Button(lang.T("Export config…")).OnClick(func() {
			a.exportBundle()
			a.publishUI()
		})
		ui.Button(lang.T("Import config…")).OnClick(func() {
			a.importBundle()
			a.publishUI()
		})
	})

	if a.phone && a.hasGoogleAccount() {
		section(t, "Google account")
		a.googlePanel(t, k, a.googleStatusNow(), func() {})
	}
	if !a.mobile && a.set.SyncTo == "" { // a phone has no folder a cloud drive syncs
		section(t, "Sync folder")
		sectionNote(t, "Pick the same folder synced by iCloud Drive, OneDrive, Dropbox or Syncthing on every computer. From then on they are all one setup: watchlists, charts, indicators, drawings, alerts, notes and scripts, whichever you change. The first time, if the folder and this computer each have one, you are asked which to use. No sign-up, no server.")
		row("Folder", func() {
			dir := a.set.SyncDir
			if dir == "" {
				dir = lang.T("Not set")
			}
			ui.Text(dir).Style(s.FontSize(12.5), s.TextColor(t.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(dir)
			ui.Button(lang.T("Choose…")).Label(lang.T("Choose sync folder")).OnClick(func() {
				defer a.publishUI()
				if a.syncer.pickDir != nil {
					switch dir, err := a.syncer.pickDir(); {
					case err != nil:
						a.syncer.err = err.Error()
					case dir != "":
						a.chooseSyncDir(dir)
					}
				}
			})
			if a.set.SyncDir != "" {
				ui.Button(lang.T("Stop syncing")).OnClick(func() {
					a.stopSync()
				})
			}
		})
	}
	folder := a.set.SyncTo != googleTarget // the account's panel says how it goes there
	if folder && a.syncTarget() != "" && a.syncer.err == "" && !a.set.SyncAt.IsZero() {
		row("Last synced", func() {
			ui.Text(a.set.SyncAt.Local().Format("2006-01-02 15:04:05")).Style(s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(t.TextMuted))
		})
	}
	if folder && a.syncer.waits {
		a.syncWaits(t)
	}
	if folder && a.syncer.err != "" {
		ui.Text(a.syncer.err).Style(s.FontSize(12), s.TextColor(k.down), s.Padding(0, 0, 8, 0))
	}
	if a.syncTarget() != "" && !a.syncer.signedOut {
		a.syncSecretsSection(t, k)
	}
}

// syncWaits says that the charts here are not the other devices' for now.
func (a *application) syncWaits(t *ui.Theme) {
	ui.Text(lang.T("The order bar, a replay or auto trading is on; the charts sync once it is closed")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(6, 0, 0, 0))
}

// syncPickDialog asks which setup every device is to have from now on, the
// first time one with its own joins. Closed, nothing syncs.
func (a *application) syncPickDialog(t *ui.Theme, k palette) {
	if !a.syncer.asks {
		return
	}
	c := ui.Current()
	dialogBase(&a.syncer.asks, func(backdrop, panel ui.Element) {
		dialogBackdrop(backdrop)
		panel.Style(s.Width(func() float32 { return min(440, c.Size().Get().Width-32) }))
		dialogCard(panel, 12).Label(lang.T("Which setup to use?"))
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			dialogHeader(t, k, "Which setup to use?", "Do not sync", a.stopSync)
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 24, 24, 24)).Children(func() {
				ui.Text(lang.F("There is already a synced setup, saved %s, and it differs from the one here. Pick one: from then on every device shows it, whichever you change. The other is backed up first.", a.syncer.asksSaved.Local().Format("2006-01-02 15:04"))).Style(s.FontSize(13), s.TextColor(t.Text), s.Padding(0, 0, 12, 0))
				buttonsRight(func() {
					modalCancelButton(lang.T("Use this one"), func() { a.pickSync(pickHere) })
					modalOkButton(lang.T("Use the synced one"), func() { a.pickSync(pickTheirs) })
				})
			})
		})
	}, a.stopSync)
}

// tradePage configures live trading's review dialogs and the strategy
// signal webhook. Both are kept in this machine's settings.
func (a *application) tradePage(t *ui.Theme, k palette) {
	section(t, "Order confirmation")
	sectionNote(t, "When off, that action skips the review dialog and submits at once; the master switch skips all.")
	enabled := ui.NewSignal(a.confirmAll)
	a.checkRow(&a.confirmAll, "Enable order confirmation", nil, func() { enabled.Set(a.confirmAll) })
	// Each action's own, under the switch that skips them all.
	for _, it := range []struct {
		on   *bool
		name string
	}{{&a.confirmBuy, "Confirm buys"}, {&a.confirmSell, "Confirm sells"}, {&a.confirmClose, "Confirm closes"}, {&a.confirmStop, "Confirm stop / target"}, {&a.confirmCancel, "Confirm cancellations"}} {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(s.Pad(0, 0, 0, checkW).Logical()), s.Align(s.Center)).Children(func() {
			onValue := ui.NewSignal(*it.on)
			ui.Checkbox(onValue, lang.T(it.name)).OnChange(func() { *it.on = onValue.Peek() }).Key("check-" + it.name).Disabled(func() bool { return !enabled.Get() })
		})
	}

	section(t, "Strategy signal alerts")
	sectionNote(t, "When the active strategy signals on a newly closed bar, POST a TradingView-style JSON alert to this URL.")
	a.checkRow(&a.set.AutoTrade.SignalHook, "Enable signal webhook", nil)
	row("Signal webhook", func() {
		signalWebhookValue := ui.NewSignal(a.set.AutoTrade.SignalWebhook)
		ui.TextInput(signalWebhookValue).OnChange(func() { a.set.AutoTrade.SignalWebhook = signalWebhookValue.Peek() }).
			Placeholder("https://").Key("signal-webhook").
			Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).
			Label(lang.T("Signal webhook"))
	})
	rowHint(func() {
		ui.Text(lang.T("A failed POST never blocks trading.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
	})
	row("Message", func() {
		messageValue := ui.NewSignal(a.set.AutoTrade.SignalMessage)
		ui.TextArea(messageValue).OnChange(func() { a.set.AutoTrade.SignalMessage = messageValue.Peek() }).
			Placeholder(defaultSignalMessage).Key("signal-message").
			Style(s.Grow(1), s.MinWidth(0), s.Height(78), s.FontSize(12), s.Background(k.field)).
			Label(lang.T("Message"))
	})
	rowHint(func() {
		ui.Text(lang.F("Available placeholders: %s", signalPlaceholders)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
	})
}
