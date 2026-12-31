package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// What the user keeps by name, after TradingView's templates and layouts:
// a template is a chart's indicators, put on any chart from 指标; a
// workspace the layout as it is, each chart's market, bars and indicators,
// the splits and what the charts sync, put back from the layout menu.

type indTemplate struct {
	Name       string
	Indicators []indicator
}

// styleTemplate is a saved chart visual settings preset (candles, colors,
// grid, crosshair, legend, scales, margins, time format). Applying one keeps
// the user's window layout (watchlist placement/size, zoom, tab width).
type styleTemplate struct {
	Name  string
	Style style
}

type workspace struct {
	Name   string
	Layout string `json:",omitempty"`
	Charts []chartSettings
	Active int
	Sync   syncSettings
	Splits [][]float64 `json:",omitempty"` // the layout's, as dragged
}

// cloneChart is cs sharing nothing with it.
func cloneChart(cs chartSettings) chartSettings {
	cs.Indicators = slices.Clone(cs.Indicators)
	for j := range cs.Indicators {
		cs.Indicators[j] = cloneIndicator(cs.Indicators[j])
	}
	cs.Compares = slices.Clone(cs.Compares)
	if cs.Offset != nil {
		o := *cs.Offset
		cs.Offset = &o
	}
	return cs
}

// fixKept fits what a damaged file holds: no name, a name kept twice (the
// last wins, as saving again under it does), charts too few for the
// layout or more than there can be.
func fixKept(s *settings) {
	s.Templates = keepNamed(s.Templates, func(t *indTemplate) string { return t.Name })
	for i := range s.Templates {
		s.Templates[i].Indicators = fixIndicators(s.Templates[i].Indicators)
	}
	s.StyleTemplates = keepNamed(s.StyleTemplates, func(t *styleTemplate) string { return t.Name })
	for i := range s.StyleTemplates {
		s.StyleTemplates[i].Style.fix()
	}
	if s.DefaultStyle != nil {
		s.DefaultStyle.fix()
	}
	s.Workspaces = keepNamed(s.Workspaces, func(w *workspace) string { return w.Name })
	s.Workspaces = slices.DeleteFunc(s.Workspaces, func(w workspace) bool { return len(w.Charts) == 0 })
	for i := range s.Workspaces {
		w := &s.Workspaces[i]
		w.Charts = w.Charts[:min(len(w.Charts), maxCells)]
		for j := range w.Charts {
			w.Charts[j].fix()
		}
		if _, n := layoutOf(w.Layout); n == 1 {
			w.Layout = "" // one chart, or a name this version does not know
		}
		_, n := layoutOf(w.Layout)
		for len(w.Charts) < n {
			w.Charts = append(w.Charts, cloneChart(w.Charts[0]))
		}
		w.Active = min(max(w.Active, 0), n-1)
	}
	if !slices.ContainsFunc(s.Workspaces, func(w workspace) bool { return w.Name == s.Workspace }) {
		s.Workspace = ""
	}
}

// keepNamed drops those with no name and, of those named alike, the earlier.
func keepNamed[T any](list []T, name func(*T) string) []T {
	out := make([]T, 0, len(list))
	for i := range list {
		n := name(&list[i])
		if strings.TrimSpace(n) == "" {
			continue
		}
		out = slices.DeleteFunc(out, func(o T) bool { return name(&o) == n })
		out = append(out, list[i])
	}
	return out
}

// putNamed is list with v in place of the one named alike, else at the end.
func putNamed[T any](list []T, v T, name func(*T) string) []T {
	list = slices.Clone(list)
	if i := slices.IndexFunc(list, func(o T) bool { return name(&o) == name(&v) }); i >= 0 {
		list[i] = v
		return list
	}
	return append(list, v)
}

func templateName(t *indTemplate) string        { return t.Name }
func styleTemplateName(t *styleTemplate) string { return t.Name }
func workspaceName(w *workspace) string         { return w.Name }

// applyChartStyle copies visual chart preferences from src into dst while
// preserving window layout geometry (watchlist placement/width/height/detail,
// zoom, tab width) and optionally the canvas theme.
func applyChartStyle(dst *style, src style, keepTheme bool) {
	theme := dst.Theme
	watch, watchH, watchW := dst.Watchlist, dst.WatchH, dst.WatchW
	watchDetail, watchDetailH, watchFolded := dst.WatchDetail, dst.WatchDetailH, dst.WatchFolded
	zoom, tabW := dst.Zoom, dst.TabWidth
	*dst = src
	dst.Watchlist, dst.WatchH, dst.WatchW = watch, watchH, watchW
	dst.WatchDetail, dst.WatchDetailH, dst.WatchFolded = watchDetail, watchDetailH, watchFolded
	dst.Zoom, dst.TabWidth = zoom, tabW
	if keepTheme {
		dst.Theme = theme
	}
	dst.fix()
}

// builtinStyleTemplates are curated TradingView-style presets available from
// the Settings modal Template menu.
func builtinStyleTemplates() []styleTemplate {
	tvDark := defaultStyle()
	tvDark.Theme = "dark"
	tvDark.RightBars = 10
	tvDark.VertGrid, tvDark.HorzGrid = true, true
	tvDark.Background = hexColor(mygostyle.Hex("#0f1218"))
	tvDark.VertColor = hexColor(mygostyle.RGBA(255, 255, 255, 0.045))
	tvDark.HorzColor = hexColor(mygostyle.RGBA(255, 255, 255, 0.045))

	tvLight := defaultStyle()
	tvLight.Theme = "light"
	tvLight.RightBars = 10
	tvLight.VertGrid, tvLight.HorzGrid = true, true
	tvLight.Background = hexColor(mygostyle.Hex("#ffffff"))
	tvLight.VertColor = hexColor(mygostyle.RGBA(15, 23, 42, 0.055))
	tvLight.HorzColor = hexColor(mygostyle.RGBA(15, 23, 42, 0.055))

	mono := defaultStyle()
	mono.Theme = "dark"
	mono.RightBars = 10
	mono.VertGrid = false
	mono.Background = hexColor(mygostyle.Hex("#0b0c0e"))
	mono.HorzColor = hexColor(mygostyle.RGBA(255, 255, 255, 0.04))
	mono.Up = hexColor(mygostyle.Hex("#f3f4f6"))
	mono.Down = hexColor(mygostyle.Hex("#262932"))
	mono.BorderUp = hexColor(mygostyle.Hex("#f3f4f6"))
	mono.BorderDown = hexColor(mygostyle.Hex("#6b7280"))
	mono.WickUp = hexColor(mygostyle.Hex("#d1d5db"))
	mono.WickDown = hexColor(mygostyle.Hex("#6b7280"))
	mono.Ink = "custom"
	mono.InkUp = hexColor(mygostyle.Hex("#089981"))
	mono.InkDown = hexColor(mygostyle.Hex("#f23645"))

	clean := defaultStyle()
	clean.Theme = "dark"
	clean.RightBars = 12
	clean.VertGrid, clean.HorzGrid = false, false
	clean.Watermark = false
	clean.Background = hexColor(mygostyle.Hex("#111318"))

	return []styleTemplate{
		{Name: "TradingView Dark", Style: tvDark},
		{Name: "TradingView Light", Style: tvLight},
		{Name: "Monochrome Pro", Style: mono},
		{Name: "Clean Canvas", Style: clean},
	}
}

func (a *application) saveStyleTemplate(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	tp := styleTemplate{Name: name, Style: a.set.Chart}
	a.set.StyleTemplates = putNamed(a.set.StyleTemplates, tp, styleTemplateName)
	a.save()
}

func (a *application) applyStyleTemplate(st style, keepTheme bool) {
	prevTheme := a.set.Chart.Theme
	applyChartStyle(&a.set.Chart, st, keepTheme)
	if a.set.Chart.Theme != prevTheme {
		applyTheme(a.set.Chart.Theme)
	}
	a.settingsRevision++
	a.publishUI()
	a.cell.repaintData()
}

func (a *application) saveDefaultStyle() {
	def := a.set.Chart
	a.set.DefaultStyle = &def
	a.save()
	a.notify(lang.T("Saved current chart settings as default"), "")
}

func (a *application) applyDefaultStyle(keepTheme bool) {
	if a.set.DefaultStyle != nil {
		a.applyStyleTemplate(*a.set.DefaultStyle, keepTheme)
		return
	}
	a.applyStyleTemplate(defaultStyle(), keepTheme)
}

func (a *application) deleteStyleTemplate(name string) {
	a.set.StyleTemplates = slices.DeleteFunc(slices.Clone(a.set.StyleTemplates), func(o styleTemplate) bool { return o.Name == name })
	a.save()
	a.settingsRevision++
	a.publishUI()
}

// settingsTemplateButton is the TradingView-style bottom-left "Template ⌄"
// dropdown inside the Settings modal footer.
func (a *application) settingsTemplateButton(t *ui.Theme, k palette) {
	open := a.popup(&a.styleTplMenu)
	b := ui.ButtonBase().Key("settings-template").Label(lang.T("Template")).Tooltip(lang.T("Chart settings templates and defaults")).Style(
		mygostyle.Height(34), mygostyle.Padding(0, 12, 0, 14), mygostyle.Gap(8), mygostyle.NoShrink(true),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
		mygostyle.Radius(7), mygostyle.Background(mygostyle.Transparent),
		mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.RGBA(255, 255, 255, 0.16)),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Hover(mygostyle.Background(mygostyle.RGBA(255, 255, 255, 0.08)), mygostyle.BorderColor(mygostyle.RGBA(255, 255, 255, 0.28))),
		mygostyle.When(open, mygostyle.Background(mygostyle.RGBA(255, 255, 255, 0.10)), mygostyle.BorderColor(mygostyle.RGBA(255, 255, 255, 0.30))),
	)
	b.Children(func() {
		ui.Text(lang.T("Template")).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
		ui.Icon(chevronIcon).Style(mygostyle.Width(10), mygostyle.Height(10), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(90))
	}).OnClick(func() {
		a.styleTplNaming = false
		a.setPopup(&a.styleTplMenu, !a.styleTplMenu)
	})
	a.popover(b, open, func(_ ui.Element, m *menuKeys) {
		type tplState struct {
			naming, hasDef bool
			count          int
		}
		state := modelValue(a, func() tplState { return tplState{a.styleTplNaming, a.set.DefaultStyle != nil, len(a.set.StyleTemplates)} })
		ui.DynamicOn(state.Get, func(st tplState) {
			ui.Column().Style(mygostyle.Width(264), mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
				item := func(key, label string, onClick func()) {
					r := m.row(ui.Row().Key(key).Label(lang.T(label)).Style(
						mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Padding(0, 10),
						mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(5),
						mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)),
					))
					r.Children(func() {
						ui.Text(lang.T(label)).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
					}).OnClick(onClick)
				}
				if st.naming {
					taken := func(name string) bool {
						return slices.ContainsFunc(a.set.StyleTemplates, func(o styleTemplate) bool { return o.Name == strings.TrimSpace(name) })
					}
					nameRow(k, "style-tpl-name", &a.styleTplName, &a.styleTplFocus, "Template name", taken, func(keep bool) {
						if keep {
							a.saveStyleTemplate(a.styleTplName)
							a.setPopup(&a.styleTplMenu, false)
						}
						a.styleTplNaming = false
						a.publishUI()
					})
				} else {
					item("style-tpl-save", "Save as…", func() {
						a.styleTplNaming = true
						a.styleTplFocus = true
						a.styleTplName = lang.F("My style %d", len(a.set.StyleTemplates)+1)
						a.publishUI()
					})
				}
				item("style-tpl-apply-default", "Apply defaults", func() {
					a.applyDefaultStyle(true)
					a.setPopup(&a.styleTplMenu, false)
				})
				item("style-tpl-save-default", "Save as default", func() {
					a.saveDefaultStyle()
					a.setPopup(&a.styleTplMenu, false)
				})
				if st.hasDef {
					item("style-tpl-factory", "Reset to TradingView defaults", func() {
						a.set.DefaultStyle = nil
						a.applyStyleTemplate(defaultStyle(), true)
						a.save()
						a.setPopup(&a.styleTplMenu, false)
					})
				}
				ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Margin(4, 0), mygostyle.Background(k.line))
				ui.Text(strings.ToUpper(lang.T("Presets"))).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 10, 2, 10))
				for i, tp := range builtinStyleTemplates() {
					preset := tp
					item(fmt.Sprintf("style-preset-%d", i), preset.Name, func() {
						a.applyStyleTemplate(preset.Style, false)
						a.setPopup(&a.styleTplMenu, false)
					})
				}
				if len(a.set.StyleTemplates) > 0 {
					ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Margin(4, 0), mygostyle.Background(k.line))
					ui.Text(strings.ToUpper(lang.T("Saved templates"))).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 10, 2, 10))
					for i, tp := range a.set.StyleTemplates {
						saved := tp
						row := m.row(ui.Row().Key(fmt.Sprintf("style-saved-%d", i)).Label(lang.F("Apply template %s", saved.Name)).Style(
							mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Padding(0, 6, 0, 10),
							mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.Radius(5),
							mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)),
						))
						row.Children(func() {
							ui.Text(saved.Name).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
							legendButton(t, k, fmt.Sprintf("style-saved-del-%d", i), lang.F("Delete template %s", saved.Name), trashIcon).OnClick(func() {
								a.deleteStyleTemplate(saved.Name)
							})
						}).OnClick(func() {
							a.applyStyleTemplate(saved.Style, false)
							a.setPopup(&a.styleTplMenu, false)
						})
					}
				}
			})
		})
	})
}

// saveTemplate keeps the active chart's indicators as name.
func (a *application) saveTemplate(name string) {
	name = strings.TrimSpace(name)
	if name == "" || len(a.indicators) == 0 {
		return
	}
	tp := indTemplate{Name: name, Indicators: cloneChart(chartSettings{Indicators: a.indicators}).Indicators}
	a.set.Templates = putNamed(a.set.Templates, tp, templateName)
	a.save()
}

// applyTemplate puts tp's indicators on the chart in place of its own, as
// TradingView's templates do; adding, after its own.
func (a *application) applyTemplate(tp indTemplate, adding bool) {
	add := cloneChart(chartSettings{Indicators: tp.Indicators}).Indicators
	if !adding {
		a.indicators = fixIndicators(add)
		clear(a.series)
		clear(a.paneViews)
		a.save()
		return
	}
	for i := range add {
		add[i].ID = 0 // numbered after the chart's own
	}
	a.indicators = fixIndicators(append(slices.Clone(a.indicators), add...))
	a.save()
}

// saveWorkspace keeps the layout as name: the charts it shows and how.
func (a *application) saveWorkspace(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	n := a.shownCells()
	w := workspace{Name: name, Layout: a.set.Layout, Active: min(a.active, n-1), Sync: a.set.Sync,
		Splits: slices.Clone(a.set.Splits[a.layoutID()])}
	for _, c := range a.cells[:n] {
		cs := cloneChart(c.saved())
		cs.Spacing, cs.Offset = 0, nil // kept layouts sync, and the zoom fits this machine's screen
		w.Charts = append(w.Charts, cs)
	}
	a.set.Workspaces = putNamed(a.set.Workspaces, w, workspaceName)
	a.set.Workspace = name
	a.save()
}

// loadWorkspace shows the charts w keeps in place of those there: the
// layout's charts stop asking for their bars and w's start.
func (a *application) loadWorkspace(w workspace) {
	for _, c := range a.cells[:a.shownCells()] {
		a.on(c, a.park)
	}
	a.cells = a.cells[:0:0]
	for _, cs := range w.Charts {
		a.cells = append(a.cells, newCell(cloneChart(cs), a.set.Chart))
	}
	a.set.Layout, a.set.Sync, a.set.Workspace, a.maxed = w.Layout, w.Sync, w.Name, -1
	a.setSplitsOf(a.layoutID(), w.Splits)
	a.active = w.Active
	a.cell = a.activeCell()
	for _, c := range a.cells[:a.shownCells()] {
		a.on(c, func() { a.open(c.symbol, c.interval) })
	}
	a.save()
}

func (a *application) setSplitsOf(id string, all [][]float64) {
	splits := maps.Clone(a.set.Splits)
	if splits == nil {
		splits = map[string][][]float64{}
	}
	if all == nil {
		delete(splits, id)
	} else {
		splits[id] = slices.Clone(all)
	}
	a.set.Splits = splits
}

// defaultTemplateName is the indicators' short names, as a name to start from.
func (a *application) defaultTemplateName() string {
	var parts []string
	for _, ind := range a.indicators {
		if k, ok := kindOf(ind.Kind); ok {
			parts = append(parts, k.short)
		}
	}
	name := strings.Join(parts, " + ")
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40]) + "…"
	}
	return name
}

// templates, at the top of the list of indicators, are those kept: a
// click puts one on the chart; 存为模板 names the chart's to keep.
func (a *application) templates(t *ui.Theme, k palette) {
	type templateState struct {
		naming, empty bool
		count         int
	}
	state := modelValue(a, func() templateState { return templateState{a.tplNaming, len(a.indicators) == 0, len(a.set.Templates)} })
	ui.DynamicOn(state.Get, func(templateState) { a.templateRows(t, k) })
}

func (a *application) templateRows(t *ui.Theme, k palette) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(28), mygostyle.Padding(mygostyle.Pad(16, 12, 6, 0).Logical()), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(strings.ToUpper(lang.T("Indicator templates"))).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1))
		if !a.tplNaming && len(a.indicators) > 0 {
			ui.Button(lang.T("Save as template")).Label(lang.T("Save the chart's indicators as a template")).OnClick(func() {
				a.tplNaming, a.tplName, a.tplFocus = true, a.defaultTemplateName(), true
				a.publishUI()
			})
		}
	})
	if a.tplNaming {
		taken := func(name string) bool {
			return slices.ContainsFunc(a.set.Templates, func(o indTemplate) bool { return o.Name == strings.TrimSpace(name) })
		}
		nameRow(k, "tpl-name", &a.tplName, &a.tplFocus, "Template name", taken, func(keep bool) {
			if keep {
				a.saveTemplate(a.tplName)
			}
			a.tplNaming = false
			a.publishUI()
		})
	}
	if len(a.set.Templates) == 0 && !a.tplNaming {
		ui.Text(lang.T("Save the chart's indicators, then put them all on another chart in one click.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 12), mygostyle.Width(mygostyle.Fill))
	}
	for i, tp := range a.set.Templates {
		row := ui.Row().Key(fmt.Sprintf("tpl-%d", i)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(40), mygostyle.NoShrink(true), mygostyle.Padding(0, 12), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.F("Apply template %s", tp.Name))
		row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		row.Children(func() {
			ui.Text(tp.Name).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.NoShrink(true), mygostyle.MaxWidth(200), mygostyle.SingleLine(true))
			var parts []string
			for _, ind := range tp.Indicators {
				if kind, ok := kindOf(ind.Kind); ok {
					parts = append(parts, kind.short)
				}
			}
			ui.Text(strings.Join(parts, " · ")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
			legendButton(t, k, fmt.Sprintf("tpl-add-%d", i), lang.F("Add template %s to the chart", tp.Name), plusIcon).OnClick(func() {
				a.applyTemplate(tp, true)
			})
			legendButton(t, k, fmt.Sprintf("tpl-del-%d", i), lang.F("Delete template %s", tp.Name), trashIcon).OnClick(func() {
				name := tp.Name
				a.set.Templates = slices.DeleteFunc(slices.Clone(a.set.Templates), func(o indTemplate) bool { return o.Name == name })
				a.save()
			})
		})
		row.OnClick(func() {
			a.applyTemplate(tp, false)
		})
	}
}

// workspaces, in the layout menu, are the layouts kept: a click shows one,
// the + beside it opens a new tab with it, and 保存当前布局 names the one
// shown to keep.
func (a *application) workspaces(t *ui.Theme, k palette, m *menuKeys) {
	type workspaceState struct {
		naming  bool
		current string
		count   int
	}
	state := modelValue(a, func() workspaceState { return workspaceState{a.wsNaming, a.set.Workspace, len(a.set.Workspaces)} })
	ui.DynamicOn(state.Get, func(workspaceState) { a.workspaceRows(t, k, m) })
}

func (a *application) workspaceRows(t *ui.Theme, k palette, m *menuKeys) {
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Margin(6, 0), mygostyle.Background(k.line))
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 6, 4, 6), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(strings.ToUpper(lang.T("Saved layouts"))).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted))
		ui.Box().Style(mygostyle.Grow(1)) // the button at the end, level with each layout's + and ×
		if !a.wsNaming {
			ui.Button(lang.T("Save layout")).Label(lang.T("Save the layout and each chart in it")).OnClick(func() {
				// The one opened last, to save it again as it is now; else a new one.
				name := a.set.Workspace
				if name == "" {
					name = lang.F("My layout %d", len(a.set.Workspaces)+1)
				}
				a.wsNaming, a.wsName, a.wsFocus = true, name, true
				a.publishUI()
			})
		}
	})
	if a.wsNaming {
		taken := func(name string) bool {
			return slices.ContainsFunc(a.set.Workspaces, func(o workspace) bool { return o.Name == strings.TrimSpace(name) })
		}
		nameRow(k, "ws-name", &a.wsName, &a.wsFocus, "Layout name", taken, func(keep bool) {
			if keep {
				a.saveWorkspace(a.wsName)
			}
			a.wsNaming = false
			a.publishUI()
		})
	}
	if len(a.set.Workspaces) == 0 && !a.wsNaming {
		ui.Text(lang.T("Save the layout with each chart's symbol, interval and indicators, and bring it back in one click.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(0, 6, 4, 6), mygostyle.MaxWidth(300))
	}
	for i, w := range a.set.Workspaces {
		root, _ := layoutOf(w.Layout)
		current := w.Name == a.set.Workspace
		row := m.row(ui.Row().Key(fmt.Sprintf("ws-%d", i)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.Padding(0, 6), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.F("Open layout %s", w.Name)))
		switch {
		case current:
			row.Style(mygostyle.Background(k.chosen))
		default:
			row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		}
		row.Children(func() {
			col := t.TextMuted
			if current {
				col = k.accent
			}
			layoutIcon(root, col)
			ui.Text(w.Name).Style(mygostyle.FontSize(13), mygostyle.MinWidth(0), mygostyle.MaxWidth(190), mygostyle.SingleLine(true))
			ui.Box().Style(mygostyle.Grow(1)) // the action icons sit at the row's end, however long the name
			if current {
				legendButton(t, k, fmt.Sprintf("ws-update-%d", i), lang.F("Update layout %s", w.Name), saveIcon).OnClick(func() {
					a.saveWorkspace(w.Name)
					a.notify(lang.F("Updated layout %s", w.Name), "")
				})
			}
			// A new tab from this layout, as the strip's + asks; the row itself
			// opens it here.
			legendButton(t, k, fmt.Sprintf("ws-new-%d", i), lang.F("New tab from layout %s", w.Name), plusIcon).OnClick(func() {
				saved := w
				a.setPopup(&a.layoutMenu, false)
				a.tabAddAs(saved)
			})
			legendButton(t, k, fmt.Sprintf("ws-del-%d", i), lang.F("Delete layout %s", w.Name), trashIcon).OnClick(func() {
				name := w.Name
				a.set.Workspaces = slices.DeleteFunc(slices.Clone(a.set.Workspaces), func(o workspace) bool { return o.Name == name })
				if a.set.Workspace == name {
					a.set.Workspace = ""
				}
				a.save()
			})
		})
		row.OnClick(func() {
			a.setPopup(&a.layoutMenu, false)
			a.loadWorkspace(w)
		})
	}
}

// nameRow is a name being typed for what is kept, with 保存 and 取消;
// Enter keeps it, Escape does not. A name taken already is saved over:
// the button says 覆盖.
func nameRow(k palette, key string, name *string, focus *bool, label string, taken func(string) bool, done func(keep bool)) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 6, 6, 6), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		nameValue := ui.NewSignal(*name)
		in := ui.TextInput(nameValue).OnChange(func() { *name = nameValue.Peek() })
		in.Key(key).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(30), mygostyle.FontSize(13), mygostyle.Background(k.field)).Label(lang.T(label))
		if *focus {
			in.Focus()
			*focus = false
		}
		keep := func() {
			if strings.TrimSpace(*name) != "" {
				done(true)
			}
		}
		in.OnSubmit(keep)
		saveLabel := func() string {
			if taken(nameValue.Get()) {
				return lang.T("Replace")
			}
			return lang.T("Save")
		}
		ui.Button(saveLabel).Key(key + "-save").OnClick(keep)
		ui.Button(lang.T("Cancel")).OnClick(func() { done(false) })
	})
}
