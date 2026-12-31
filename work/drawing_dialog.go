package main

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// A drawing's settings, after TradingView's: its style, its text, where its
// points are, and on which bar sizes it shows. Double-clicking a drawing,
// or the gear on its bar, opens them. As the chart settings, what changes
// shows at once; 确认 keeps it as one step to undo, 取消, Escape or a click
// beside the dialog puts it back. Confirmed styles carry over to the same tool.

const timeLayout = "2006-01-02 15:04"

var (
	fibSizes          = []option{{"10", "10"}, {"11", "11"}, {"12", "12"}, {"14", "14"}, {"16", "16"}}
	riskModes         = []option{{"pct", "% of account"}, {"amt", "Amount"}}
	positionTailModes = []option{{"", "PnL amount"}, {"points", "Points"}}
	vlineTextH        = []option{{"1", "Bottom"}, {"2", "Middle"}, {"3", "Top"}}
	vlineTextV        = []option{{"1", "Left"}, {"2", "On the line"}, {"3", "Right"}}
)

// drawTabs are the tabs of a drawing of kind's settings.
func drawTabs(kind string) []string {
	var tabs []string
	if kind != "text" {
		tabs = append(tabs, "Style")
	}
	if hasText(kind) {
		tabs = append(tabs, "Text")
	}
	if kind != "brush" { // a stroke's points are its samples: it moves whole
		tabs = append(tabs, "Coordinates")
	}
	return append(tabs, "Visibility")
}

// arrowSizes are the heights an arrow marker can take.
var arrowSizes = []option{{"12", "12"}, {"18", "18"}, {"24", "24"}, {"32", "32"}, {"40", "40"}}

func (a *application) drawingByID(id int64) *drawing {
	ds := a.set.Drawings[a.symbol]
	for i := range ds {
		if ds[i].ID == id {
			return &ds[i]
		}
	}
	return nil
}

// openDrawing opens the settings of drawing id, selecting it.
func (a *application) openDrawing(id int64) {
	defer a.publishUI()
	d := a.drawingByID(id)
	if d == nil {
		return
	}
	before := cloneDrawings(a.set.Drawings[a.symbol])
	// What showed by default becomes what the dialog edits.
	if hasLevels(d.Kind) && len(d.Levels) == 0 {
		d.Levels, d.OneColor = slices.Clone(fibLevels(d)), true
	}
	if isPosition(d.Kind) {
		d.Account = account(d)
		if d.RiskAmt {
			d.Risk = riskMoney(d)
		} else {
			d.Risk = riskPct(d)
		}
	}
	a.sel, a.drawEdit, a.drawBefore, a.drawDialog, a.drawEditing, a.drawTab = id, id, before, true, true, 0
	a.drawOpened = cloneDrawings(a.set.Drawings[a.symbol])
	clear(a.ptTimes)
}

// closeDrawing keeps the drawing as set, one step to undo, or puts back the
// market's drawings as they were.
func (a *application) closeDrawing(keep bool) {
	switch {
	case !keep || reflect.DeepEqual(a.drawOpened, a.set.Drawings[a.symbol]): // nothing changed: not even the defaults made plain as it opened
		a.setDrawings(a.drawBefore)
	default:
		a.pushUndo(a.drawBefore)
		a.lastEdit = ""
		d := a.drawingByID(a.drawEdit)
		for _, before := range a.drawOpened {
			if before.ID == d.ID && !reflect.DeepEqual(styleOf(before), styleOf(*d)) {
				a.rememberDrawingStyle(d)
				break
			}
		}
	}
	a.drawDialog, a.drawEditing, a.drawEdit, a.drawBefore, a.drawOpened = false, false, 0, nil, nil
	a.save()
}

func (a *application) drawingDialog(t *ui.Theme, k palette) {
	c := ui.Current()
	if a.drawEditing && !a.drawDialog { // closed by Escape or a click beside it
		a.closeDrawing(false)
	}
	if !a.drawDialog {
		return
	}
	d := a.drawingByID(a.drawEdit)
	if d == nil {
		a.drawDialog, a.drawEditing = false, false
		return
	}
	tool, _ := toolOf(d.Kind)
	tabs := drawTabs(d.Kind)
	a.drawTab = min(max(a.drawTab, 0), len(tabs)-1)
	size := c.Size()
	dialogBase(&a.drawDialog, func(backdrop, panel ui.Element) {
		backdrop.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.45)))
		const headerH, tabsH, footerH = 56, 40, 64
		height := func() float32 { return min(600, size.Get().Height-48) }

		panel.Style(mygostyle.Width(540), mygostyle.MaxHeight(height), mygostyle.Radius(10), mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 40, Color: mygostyle.RGBA(0, 0, 0, 0.35)})).Label(lang.F("%s settings", lang.T(tool.label)))
		if a.phone {
			panel.Style(mygostyle.Width(func() float32 { return size.Get().Width - 16 }))
		}
		drawTabValue := ui.NewSignal(a.drawTab)
		reset := ui.NewSignal(0)
		type pageShape struct {
			levels               *fibLevel
			count                int
			oneColor, riskAmount bool
			width                float64
		}
		shape := modelValue(a, func() pageShape {
			var first *fibLevel
			if len(d.Levels) > 0 {
				first = &d.Levels[0]
			}
			return pageShape{first, len(d.Levels), d.OneColor, d.RiskAmt, d.Width}
		})
		ui.Column().Style(mygostyle.Width(mygostyle.Fill)).Children(func() {
			dialogHeader(t, k, tool.label, "Close drawing settings", func() { a.closeDrawing(false) })
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(tabsH), mygostyle.NoShrink(true), mygostyle.Padding(0, 24, 6, 24)).Children(func() {
				shown := make([]string, len(tabs))
				for i, tab := range tabs {
					shown[i] = lang.T(tab)
				}

				ui.Tabs(drawTabValue, shown...).OnChange(func() { a.drawTab = drawTabValue.Peek() }).Key("drawing-tabs")
			})
			ui.Dynamic(func() {
				shape.Get()
				reset.Get()
				tab := tabs[drawTabValue.Get()]
				ui.ScrollView().Key("drawing-tab-"+tab).Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0), mygostyle.MaxHeight(func() float32 { return max(0, height()-headerH-tabsH-footerH-2) })).Children(func() {
					ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(mygostyle.Pad(4, 28, 20, 24).Logical())).Children(func() {
						switch tab {
						case "Style":
							a.drawStylePage(t, k, d)
						case "Text":
							a.drawTextPage(t, k, d)
						case "Coordinates":
							a.drawPointsPage(t, d)
						case "Visibility":
							a.drawVisibilityPage(t, d)
						}
					})
				})
			})
			a.drawDialogButtons(k, d, func() { reset.Set(reset.Peek() + 1) })
		})
	}, func() { a.closeDrawing(false) })
}

func (a *application) drawDialogButtons(k palette, d *drawing, reset func()) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(64), mygostyle.NoShrink(true), mygostyle.Padding(0, 20), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.BorderColor(k.line), mygostyle.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Button(lang.T("Reset to defaults")).Key("drawing-reset").Tooltip(lang.T("Back to the default style, keeping the position")).OnClick(func() {
			fresh := builtinDrawing(d.Kind) // the style kept is this one's, as last confirmed
			fresh.ID, fresh.Pts, fresh.Locked, fresh.Text = d.ID, d.Pts, d.Locked, d.Text
			*d = fresh
			reset()
			a.previewDrawing()
		})
		ui.Box().Style(mygostyle.Grow(1))
		ui.Button(lang.T("Cancel")).OnClick(func() {
			a.closeDrawing(false)
		})
		ui.PrimaryButton(lang.T("OK")).OnClick(func() {
			a.closeDrawing(true)
		})
	})
}

func (a *application) previewDrawing() {
	a.cell.chartEl.Repaint()
	a.publishUI()
}

// triCheck is a check box for a switch whose default is def.
func (a *application) triCheck(key, name string, v *tri, def bool) {
	on := v.on(def)
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(36), mygostyle.Align(mygostyle.Center)).Children(func() {
		onValue := ui.NewSignal(on)
		ui.Checkbox(onValue, lang.T(name)).OnChange(func() { *v = triOf(onValue.Peek()) }).OnChange(a.previewDrawing).Key(key).Label(lang.T(name))
	})
}

func (a *application) boolCheck(key, name string, v *bool) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(36), mygostyle.Align(mygostyle.Center)).Children(func() {
		vValue := ui.NewSignal(*v)
		ui.Checkbox(vValue, lang.T(name)).OnChange(func() { *v = vValue.Peek() }).OnChange(a.previewDrawing).Key(key).Label(lang.T(name))
	})
}

// intChoice is a drop-down of opts keyed by numbers, for *v.
func (a *application) intChoice(key string, opts []option, v *int, def int) ui.Element {
	cur := *v
	if cur == 0 {
		cur = def
	}
	return a.dropdown(key, opts, strconv.Itoa(cur), func(s string) { *v, _ = strconv.Atoi(s) }).Style(mygostyle.Width(120), mygostyle.MinWidth(120))
}

func (a *application) drawStylePage(t *ui.Theme, k palette, d *drawing) {
	id := strconv.FormatInt(d.ID, 10)
	key := func(s string) string { return "drawing-settings " + s + " " + id }
	lineRow := func(name string) {
		row(name, func() {
			a.well(key("Color"), func() (mygostyle.Color, hexColor) { return drawColor(d, k), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.F("%s color", lang.T(name))).Tooltip(lang.T("Color"))
			widthButtons(t, k, key("Line width"), d.Width, func(w float64) { d.Width = w; a.previewDrawing() })
			a.dropdown("Line style", lineStyles, strconv.Itoa(d.Style), func(v string) { d.Style, _ = strconv.Atoi(v) }).Style(mygostyle.Width(96), mygostyle.MinWidth(96))
		})
	}
	_, arrow := arrowKind(d.Kind)
	switch {
	case arrow:
		row("Color", func() {
			a.well(key("Color"), func() (mygostyle.Color, hexColor) { return drawColor(d, k), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Arrow color")).Tooltip(lang.T("Color"))
		})
		row("Size", func() {
			a.dropdown("Arrow size", arrowSizes, strconv.Itoa(int(arrowSize(d))), func(v string) { d.Size, _ = strconv.ParseFloat(v, 64) }).Style(mygostyle.Width(96), mygostyle.MinWidth(96))
		})
		return
	case d.Kind == "callout":
		row("Border", func() {
			a.well(key("Color"), func() (mygostyle.Color, hexColor) { return drawColor(d, k), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Border color")).Tooltip(lang.T("Color"))
		})
	case isRange(d.Kind):
		price, date := rangeAxes(d.Kind)
		row("Color", func() {
			if !price {
				a.well(key("Color"), func() (mygostyle.Color, hexColor) { return drawColor(d, k), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Drawing color")).Tooltip(lang.T("Color"))
				return
			}
			a.well(key("Up"), func() (mygostyle.Color, hexColor) { return d.Color.or(mygostyle.Hex(barUp)), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Up color")).Tooltip(lang.T("Up"))
			a.well(key("Down"), func() (mygostyle.Color, hexColor) { return d.Color2.or(mygostyle.Hex(barDown)), d.Color2 }, func(h hexColor) { d.Color2 = h }).Label(lang.T("Down color")).Tooltip(lang.T("Down"))
		})
		row("Arrow", func() {
			widthButtons(t, k, key("Line width"), d.Width, func(w float64) { d.Width = w; a.previewDrawing() })
		})
		a.triCheck(key("Background"), "Background", &d.Back, true)
		readout := "Show the readout (change, bars, duration)"
		switch {
		case !price:
			readout = "Show the readout (bars, duration, volume)"
		case date:
			readout = "Show the readout (change, bars, duration, volume)"
		}
		a.triCheck(key("Readout"), readout, &d.Stats, true)
		row("Readout font size", func() {
			size := 12
			if d.Size > 0 {
				size = int(d.Size)
			}
			a.dropdown("Readout font size", drawTextSizes, strconv.Itoa(size), func(v string) { d.Size, _ = strconv.ParseFloat(v, 64) }).Style(mygostyle.Width(96), mygostyle.MinWidth(96))
		})
		return
	case isPosition(d.Kind):
		row("Color", func() {
			a.well(key("Take profit"), func() (mygostyle.Color, hexColor) { return d.Color.or(mygostyle.Hex(barUp)), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Take profit color")).Tooltip(lang.T("Take profit"))
			a.well(key("Stop loss"), func() (mygostyle.Color, hexColor) { return d.Color2.or(mygostyle.Hex(barDown)), d.Color2 }, func(h hexColor) { d.Color2 = h }).Label(lang.T("Stop loss color")).Tooltip(lang.T("Stop loss"))
		})
		row("Account size", func() {
			accountValue := ui.NewSignal(d.Account)
			ui.NumberInput(accountValue, 1, 1e12, 100, preciseInput).OnChange(func() { d.Account = accountValue.Peek() }).OnChange(a.previewDrawing).Key(key("Account")).Style(mygostyle.Width(170), mygostyle.NoShrink(true)).Label(lang.T("Account size"))
		})
		row("Risk", func() {
			step, hi := 0.5, 100.0
			if d.RiskAmt {
				step, hi = 10, 1e12
			}

			riskValue := ui.NewSignal(d.Risk)
			ui.NumberInput(riskValue, 0.01, hi, step, preciseInput).OnChange(func() { d.Risk = riskValue.Peek() }).OnChange(a.previewDrawing).Key(key("Risk")).Style(mygostyle.Width(170), mygostyle.NoShrink(true)).Label(lang.T("Risk"))
			mode := map[bool]string{false: "pct", true: "amt"}[d.RiskAmt]
			a.dropdown("Risk unit", riskModes, mode, func(v string) {
				if amt := v == "amt"; amt != d.RiskAmt {
					money := riskMoney(d)
					d.RiskAmt = amt
					if amt {
						d.Risk = money
					} else {
						d.Risk = money / account(d) * 100
					}
				}
			}).Style(mygostyle.Width(110), mygostyle.MinWidth(110))
		})
		quantity := modelValue(a, func() string {
			if q, ok := positionSize(d); ok {
				return qtyText(q)
			}
			return ""
		})
		ui.Show(func() bool { return quantity.Get() != "" }, func() {
			row("Qty", func() { ui.Text(quantity.Get).Style(mygostyle.FontSize(13)) })
		})
		row("Trailing number", func() {
			mode := map[bool]string{false: "", true: "points"}[d.Points]
			a.dropdown("Trailing number format", positionTailModes, mode, func(v string) {
				d.Points = v == "points"
				a.previewDrawing()
			}).Style(mygostyle.Width(110), mygostyle.MinWidth(110))
		})
		a.triCheck(key("Readout"), "Show the readout (price, change, P&L, R:R)", &d.Stats, true)
		return
	case hasLevels(d.Kind):
		if d.Kind == "fib" || d.Kind == "fib_time" {
			a.triCheck(key("Trend line"), "Trend line (dashed, between the two points)", &d.Trend, true)
		} else if d.Kind == "fib_ext" || d.Kind == "fib_time_ext" {
			a.triCheck(key("Trend line"), "Trend line (dashed, through the three points)", &d.Trend, true)
		}
		lineRow("Levels line")
	default:
		lineRow("Line")
	}
	if d.Kind == "path" {
		row("Endpoints", func() {
			a.drawingEndpoint(t, k, key("Start point"), "Start point", &d.StartHead, false, true, func(on bool) { d.StartHead = triOf(on); a.previewDrawing() })
			a.drawingEndpoint(t, k, key("End point"), "End point", &d.EndHead, true, false, func(on bool) { d.EndHead = triOf(on); a.previewDrawing() })
		})
	}
	if d.Kind == "avwap" {
		row("Std dev bands", func() {
			cur := strconv.FormatFloat(d.BandMult, 'f', -1, 64)
			a.dropdown("Standard deviation multiplier", avwapBands, cur, func(v string) {
				d.BandMult, _ = strconv.ParseFloat(v, 64)
			}).Style(mygostyle.Width(104), mygostyle.MinWidth(104))
			a.well(key("Std dev band color"), func() (mygostyle.Color, hexColor) { return d.Color2.or(drawColor(d, k)), d.Color2 }, func(h hexColor) { d.Color2 = h }).Label(lang.T("Std dev band color")).Tooltip(lang.T("Std dev bands"))
		})
	}
	if hasExtend(d.Kind) {
		row("Extend", func() {
			extLValue := ui.NewSignal(d.ExtL)
			ui.Checkbox(extLValue, lang.T("Left")).OnChange(func() { d.ExtL = extLValue.Peek() }).OnChange(a.previewDrawing).Key(key("Left")).Label(lang.T("Extend left"))
			if d.Kind == "ray" {
				on := true

				onValue := ui.NewSignal(on)
				ui.Checkbox(onValue, lang.T("Right")).OnChange(func() { on = onValue.Peek() }).Key(key("Right")).Label(lang.T("Extend right")).Disabled(true)
			} else {
				extRValue := ui.NewSignal(d.ExtR)
				ui.Checkbox(extRValue, lang.T("Right")).OnChange(func() { d.ExtR = extRValue.Peek() }).OnChange(a.previewDrawing).Key(key("Right")).Label(lang.T("Extend right"))
			}
		})
	}
	if hasBack(d.Kind) {
		on := backOn(d)
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(40), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			onValue := ui.NewSignal(on)
			ui.Checkbox(onValue, lang.T("Background")).OnChange(func() { d.Back = triOf(onValue.Peek()) }).OnChange(a.previewDrawing).Key(key("Background")).Label(lang.T("Background")).Style(mygostyle.Width(150), mygostyle.NoShrink(true))
			if d.Kind == "fib" || d.Kind == "fib_ext" || d.Kind == "fib_channel" || isFibTime(d.Kind) || d.Kind == "avwap" {
				o := strconv.FormatFloat(float64(fibOpacity(d)), 'f', -1, 32)
				a.dropdown("Background opacity", opacities, o, func(v string) { d.Opacity, _ = strconv.ParseFloat(v, 64) }).Style(mygostyle.Width(96), mygostyle.MinWidth(96)).Tooltip(lang.T("Opacity"))
			} else {
				a.well(key("Background color"), func() (mygostyle.Color, hexColor) { return backColor(d, drawColor(d, k)), d.Fill }, func(h hexColor) { d.Fill = h }).Label(lang.T("Background color")).Tooltip(lang.T("Background color (with transparency)"))
			}
		})
	}
	if hasMid(d.Kind) {
		a.triCheck(key("Middle line"), "Middle line", &d.Mid, d.Kind == "channel")
	}
	if hasLabels(d.Kind) {
		name := map[string]string{"hline": "Price label (on the price scale)", "hray": "Price label (on the price scale)", "vline": "Time label (on the time scale)", "cross": "Price and time labels (on the axes)", "avwap": "Price label (on the price scale)"}[d.Kind]
		if name == "" {
			name = "Scale labels (each point's price and time)"
		}
		a.triCheck(key("Labels"), name, &d.Labels, labelsOn(&drawing{Kind: d.Kind}))
	}
	if d.Kind == "trend" || d.Kind == "ray" {
		a.triCheck(key("Stats"), "Show stats (change, bars, duration, angle)", &d.Stats, false)
	}
	if hasLevels(d.Kind) {
		a.fibSettings(t, k, d, key)
	}
}

// fibSettings are a retracement's, an extension's, a Fibonacci channel's, a
// time tool's and a Gann box's: their levels, how they read, and which way they run.
func (a *application) fibSettings(t *ui.Theme, k palette, d *drawing, key func(string) string) {
	a.boolCheck(key("Reverse"), "Reverse (swap 0 and 1)", &d.Reverse)
	if !isFibTime(d.Kind) {
		a.triCheck(key("Price"), "Show prices", &d.Stats, true)
	}
	row("Level labels", func() {
		a.dropdown("Level labels", levelTexts, strconv.Itoa(d.LevelText), func(v string) { d.LevelText, _ = strconv.Atoi(v) }).Style(mygostyle.Width(110), mygostyle.MinWidth(110))
		a.dropdown("Label side", labelSides, strconv.Itoa(d.LabelSide), func(v string) { d.LabelSide, _ = strconv.Atoi(v) }).Style(mygostyle.Width(96), mygostyle.MinWidth(96)).Tooltip(lang.T("Labels on the left or the right"))
		a.dropdown("Label font size", fibSizes, strconv.Itoa(int(fibSize(d))), func(v string) { d.Size, _ = strconv.ParseFloat(v, 64) }).Style(mygostyle.Width(80), mygostyle.MinWidth(80)).Tooltip(lang.T("Font size"))
	})
	a.boolCheck(key("One color"), "All levels in the line's color", &d.OneColor)
	if d.Kind == "gann_box" {
		a.triCheck(key("Price levels"), "Price levels (lines across and prices)", &d.PriceLevels, true)
		a.triCheck(key("Time levels"), "Time levels (lines down and times)", &d.TimeLevels, true)
		a.triCheck(key("Diagonals"), "Diagonals", &d.Diagonals, true)
	}
	section(t, "Levels")
	id := d.ID
	cols := 2
	if a.phone {
		cols = 1
	}
	half := (len(d.Levels) + cols - 1) / cols
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(18), mygostyle.Align(mygostyle.Start)).Children(func() {
		for col0 := range cols {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
				for i := col0 * half; i < min((col0+1)*half, len(d.Levels)); i++ {
					lv := &d.Levels[i]
					lvKey, name := "level "+strconv.Itoa(i+1), lang.F("Level %d", i+1)
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(34), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
						on := !lv.Off

						onValue := ui.NewSignal(on)
						ui.Checkbox(onValue, "").OnChange(func() { lv.Off = !onValue.Peek() }).OnChange(a.previewDrawing).Key(key(lvKey + " visible")).Label(lang.F("%s visible", name)).Style(mygostyle.NoShrink(true))

						vValue := ui.NewSignal(lv.V)
						ui.NumberInput(vValue, -100, 100, 0.001, preciseInput).OnChange(func() { lv.V = vValue.Peek() }).OnChange(a.previewDrawing).Key(key(lvKey+" value")).Style(mygostyle.Grow(1), mygostyle.MinWidth(96)).Label(lang.F("%s value", name))
						if !d.OneColor {
							a.well(key(lvKey+" color"), func() (mygostyle.Color, hexColor) { h := d.Levels[i].C; return h.or(drawColor(d, k)), h }, func(h hexColor) {
								if dd := a.drawingByID(id); dd != nil && i < len(dd.Levels) {
									dd.Levels[i].C = h
								}
							}).Label(lang.F("%s color", name))
						}
						legendButton(t, k, key(lvKey+" remove"), lang.F("Remove %s", name), clearIcon).OnClick(func() {
							if dd := a.drawingByID(id); dd != nil && i < len(dd.Levels) {
								dd.Levels = slices.Delete(dd.Levels, i, i+1)
								a.previewDrawing()
							}
						})
					})
				}
			})
		}
	})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 0, 0, 0), mygostyle.Gap(8)).Children(func() {
		ui.Button(lang.T("Add level")).Key(key("Add level")).OnClick(func() {
			if dd := a.drawingByID(id); dd != nil {
				next := 1.0
				for _, l := range dd.Levels {
					next = max(next, l.V+0.5)
				}
				dd.Levels = append(dd.Levels, fibLevel{V: next, C: hx("#787b86")})
				a.previewDrawing()
			}
		})
		ui.Button(lang.T("Reset levels")).Key(key("Default levels")).Tooltip(lang.T("TradingView's levels and colors")).OnClick(func() {
			if dd := a.drawingByID(id); dd != nil {
				dd.Levels, dd.OneColor = builtinDrawing(dd.Kind).Levels, false
				a.previewDrawing()
			}
		})
	})
}

func (a *application) drawTextPage(t *ui.Theme, k palette, d *drawing) {
	id := strconv.FormatInt(d.ID, 10)
	key := func(s string) string { return "drawing-settings " + s + " " + id }
	if _, arrow := arrowKind(d.Kind); arrow { // a short label past its tail, the arrow sets its size

		textValue := ui.NewSignal(d.Text)
		ui.TextInput(textValue).OnChange(func() { d.Text = textValue.Peek() }).OnChange(a.previewDrawing).Placeholder(lang.T("Text beside the arrow, optional")).Key(key("Text")).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(13)).Label(lang.T("Text"))
		ui.Box().Style(mygostyle.Height(8))
		row("Style", func() {
			a.well(key("Text color"), func() (mygostyle.Color, hexColor) { return textColor(d, drawColor(d, k)), d.TextColor }, func(h hexColor) { d.TextColor = h }).Label(lang.T("Text color")).Tooltip(lang.T("Color"))

			italicValue := ui.NewSignal(d.Italic)
			ui.Checkbox(italicValue, lang.T("Italic")).OnChange(func() { d.Italic = italicValue.Peek() }).OnChange(a.previewDrawing).Key(key("Italic")).Label(lang.T("Italic"))
		})
		return
	}

	textValue := ui.NewSignal(d.Text)
	ui.TextArea(textValue).OnChange(func() { d.Text = textValue.Peek() }).OnChange(a.previewDrawing).Placeholder(lang.T("Write something beside the drawing")).Key(key("Text")).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(84), mygostyle.FontSize(13)).Label(lang.T("Text"))
	ui.Box().Style(mygostyle.Height(8))
	row("Style", func() {
		if d.Kind == "text" {
			a.well(key("Text color"), func() (mygostyle.Color, hexColor) { return drawColor(d, k), d.Color }, func(h hexColor) { d.Color = h }).Label(lang.T("Text color")).Tooltip(lang.T("Color"))
		} else {
			a.well(key("Text color"), func() (mygostyle.Color, hexColor) {
				ink := drawColor(d, k)
				if d.Kind == "callout" {
					ink = k.text
				}
				return textColor(d, ink), d.TextColor
			}, func(h hexColor) { d.TextColor = h }).Label(lang.T("Text color")).Tooltip(lang.T("Color"))
		}
		a.dropdown("Text font size", drawTextSizes, strconv.Itoa(int(textSize(d))), func(v string) { d.Size, _ = strconv.ParseFloat(v, 64) }).Style(mygostyle.Width(80), mygostyle.MinWidth(80)).Tooltip(lang.T("Font size"))

		boldValue := ui.NewSignal(d.Bold)
		ui.Checkbox(boldValue, lang.T("Bold")).OnChange(func() { d.Bold = boldValue.Peek() }).OnChange(a.previewDrawing).Key(key("Bold")).Label(lang.T("Bold"))

		italicValue := ui.NewSignal(d.Italic)
		ui.Checkbox(italicValue, lang.T("Italic")).OnChange(func() { d.Italic = italicValue.Peek() }).OnChange(a.previewDrawing).Key(key("Italic")).Label(lang.T("Italic"))
	})
	switch d.Kind {
	case "text":
		on := backOn(d)
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(40), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			onValue := ui.NewSignal(on)
			ui.Checkbox(onValue, lang.T("Background")).OnChange(func() { d.Back = triOf(onValue.Peek()) }).OnChange(a.previewDrawing).Key(key("Background")).Label(lang.T("Text background")).Style(mygostyle.Width(150), mygostyle.NoShrink(true))
			a.well(key("Background color"), func() (mygostyle.Color, hexColor) { return backColor(d, drawColor(d, k)), d.Fill }, func(h hexColor) { d.Fill = h }).Label(lang.T("Background color"))
		})
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(40), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			borderValue := ui.NewSignal(d.Border)
			ui.Checkbox(borderValue, lang.T("Border")).OnChange(func() { d.Border = borderValue.Peek() }).OnChange(a.previewDrawing).Key(key("Border")).Label(lang.T("Text border")).Style(mygostyle.Width(150), mygostyle.NoShrink(true))
			a.well(key("Border color"), func() (mygostyle.Color, hexColor) { return d.Color2.or(drawColor(d, k)), d.Color2 }, func(h hexColor) { d.Color2 = h }).Label(lang.T("Border color"))
		})
	case "callout": // its text is the bubble's, centered
		ui.Text(lang.T("The callout's border and background are on the Style tab.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8, 0))
	case "vline":
		row("Position", func() {
			a.intChoice("Text position", vlineTextH, &d.TextH, textH(d))
			a.intChoice("Which side of the line the text is on", vlineTextV, &d.TextV, textV(d))
		})
	case "rect":
		row("Position", func() {
			a.intChoice("Text horizontal position", textHs, &d.TextH, textH(d))
			a.intChoice("Text vertical position", textBoxVs, &d.TextV, textV(d))
		})
	default:
		row("Position", func() {
			a.intChoice("Text horizontal position", textHs, &d.TextH, textH(d))
			a.intChoice("Text vertical position", textVs, &d.TextV, textV(d))
		})
	}
}

// pointNames are what d's points are called, in the language shown, and whether each has a
// price and a time to set.
func pointNames(d *drawing) (names []string, price, when []bool) {
	switch d.Kind {
	case "long", "short":
		return []string{lang.T("Entry"), lang.T("Take profit"), lang.T("Stop loss"), lang.T("Right edge")}, []bool{true, true, true, false}, []bool{true, false, false, true}
	case "hline":
		return []string{lang.T("Price")}, []bool{true}, []bool{false}
	case "vline":
		return []string{lang.T("Time")}, []bool{false}, []bool{true}
	case "avwap":
		return []string{lang.T("Anchor")}, []bool{false}, []bool{true}
	case "hray", "cross", "text", "arrow_up", "arrow_down":
		return []string{lang.T("Position")}, []bool{true}, []bool{true}
	case "callout":
		return []string{lang.T("Points at"), lang.T("Text box")}, []bool{true, true}, []bool{true, true}
	}
	for i := range d.Pts {
		names = append(names, lang.F("Point %d", i+1))
		price, when = append(price, true), append(when, true)
	}
	return names, price, when
}

func (a *application) drawPointsPage(t *ui.Theme, d *drawing) {
	if d.Locked {
		ui.Text(lang.T("The drawing is locked: unlock it to move it.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8, 0))
	}
	names, price, when := pointNames(d)
	for i := range min(len(names), len(d.Pts)) {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(40), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(names[i]).Style(mygostyle.FontSize(13), mygostyle.Width(56), mygostyle.NoShrink(true))
			if price[i] {
				a.priceInput(d, i, names[i])
			}
			if when[i] {
				a.timeInput(d, i, names[i])
			}
		})
	}
	if isPosition(d.Kind) {
		fixPosition(d)
	}
	ui.Text(lang.T("Times are in the chart's time zone, written as 2026-11-15 09:30, and land on the nearest bar.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(10, 0, 0, 0))
}

// pointText is the text typed for a point's key, from what it is until the
// dialog closes: kept as typed while it reads as nothing yet.
func (a *application) pointText(key, now string) *string {
	text := a.ptTimes[key]
	if text == nil {
		text = &now
		a.ptTimes[key] = text
	}
	return text
}

// priceInput sets the price of d's point i, as typed. A text input, not a
// NumberInput, whose field is too narrow for prices of eight digits.
func (a *application) priceInput(d *drawing, i int, name string) {
	key := "drawing-coord price " + strconv.FormatInt(d.ID, 10) + " " + strconv.Itoa(i)
	now := formatPrice(d.Pts[i].P, a.drawingDecimals(d, d.Pts[i].P))
	text := a.pointText(key, now)
	textValue := ui.NewSignal(*text)
	ui.TextInput(textValue).OnChange(func() {
		*text = textValue.Peek()

		if *text == now { // as it is: not rounded to what shows
			return
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(*text), 64); err == nil && !d.Locked && !math.IsInf(v, 0) {
			d.Pts[i].P = v
		}
		if isPosition(d.Kind) {
			fixPosition(d)
		}
		a.previewDrawing()
	}).Key(key).Style(mygostyle.Width(170), mygostyle.NoShrink(true)).ReadOnly(d.Locked).Label(lang.F("%s price", name)).Tooltip(lang.T("Price"))
}

// timeInput sets the time of d's point i, as typed in the chart's zone: on
// the bar nearest it, once it reads as a time.
func (a *application) timeInput(d *drawing, i int, name string) {
	key := "drawing-coord time " + strconv.FormatInt(d.ID, 10) + " " + strconv.Itoa(i)
	loc := a.set.Chart.loc()
	now := time.UnixMilli(d.Pts[i].T).In(loc).Format(timeLayout)
	text := a.pointText(key, now)
	textValue := ui.NewSignal(*text)
	ui.TextInput(textValue).OnChange(func() {
		*text = textValue.Peek()

		tm, err := time.ParseInLocation(timeLayout, strings.TrimSpace(*text), loc)
		if *text == now || err != nil || d.Locked {
			return
		}
		ms := tm.UnixMilli()
		if m, ok := a.mapperOf(d); ok {
			ms = m.timeAt(math.Round(m.idx(ms)))
		}
		d.Pts[i].T = ms
		if d.Kind == "avwap" && a.mapReady() {
			clampAVWAPAnchor(d, a.mapper().bars)
		}
		if isPosition(d.Kind) {
			fixPosition(d)
		}
		a.previewDrawing()
	}).Key(key).Style(mygostyle.Width(170), mygostyle.NoShrink(true)).ReadOnly(d.Locked).Label(lang.F("%s time", name)).Tooltip(lang.T("Time, as 2026-11-15 09:30"))
}

func (a *application) drawVisibilityPage(t *ui.Theme, d *drawing) {
	ui.Text(lang.T("Show on these intervals:")).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.Padding(8, 0, 10, 0))
	ivs := a.allIntervals()
	const cols = 3
	for start := 0; start < len(ivs); start += cols {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(34), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			for j := range cols {
				if start+j >= len(ivs) {
					ui.Box().Style(mygostyle.Grow(1))
					continue
				}
				iv := ivs[start+j]
				on := !hiddenOn(d, iv.key)
				ui.Box().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					onValue := ui.NewSignal(on)
					ui.Checkbox(onValue, iv.name()).OnChange(func() {
						on = onValue.Peek()
						switch {
						case on && hiddenOn(d, iv.key):
							d.HideOn = slices.DeleteFunc(d.HideOn, func(s string) bool { return s == iv.key })
						case !on && !hiddenOn(d, iv.key):
							d.HideOn = append(d.HideOn, iv.key)
						}
						if len(d.HideOn) == 0 {
							d.HideOn = nil
						}
						a.previewDrawing()
					}).Key("drawing-visible " + iv.key).Label(lang.F("%s visible", iv.name()))
				})

			}
		})
	}
	if len(d.HideOn) == 0 {
		d.HideOn = nil
	}
	ui.Text(lang.T("On the intervals not ticked it neither shows nor takes clicks.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(10, 0, 0, 0))
}
