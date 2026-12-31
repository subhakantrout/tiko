package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"candle/lang"
	"candle/pine"
)

// scriptTemplate is a starter Pine Script offered in the editor's New menu.
type scriptTemplate struct {
	id    string
	label string
	en    string
}

var pineTemplates = []scriptTemplate{
	{
		id:    "overlay",
		label: "Blank Overlay Indicator",
		en: `//@version=6
indicator("My indicator", overlay = true)
length = input.int(20, "Length", minval = 1)
src = input.source(close, "Source")
plot(ta.sma(src, length), "MA", color = color.orange, linewidth = 2)
`,
	},
	{
		id:    "oscillator",
		label: "Blank Oscillator",
		en: `//@version=6
indicator("My oscillator", overlay = false, precision = 2)
length = input.int(14, "Length", minval = 1)
val = ta.rsi(close, length)
plot(val, "RSI", color = #7e57c2, linewidth = 2)
upper = hline(70, "Overbought", color = color.gray, linestyle = hline.style_dashed)
lower = hline(30, "Oversold", color = color.gray, linestyle = hline.style_dashed)
fill(upper, lower, color = color.new(#7e57c2, 90))
`,
	},
	{
		id:    "strategy",
		label: "Blank Strategy",
		en: `//@version=6
strategy("My strategy", overlay = true, initial_capital = 10000, default_qty_type = strategy.percent_of_equity, default_qty_value = 100)
fastLen = input.int(9, "Fast length", minval = 1)
slowLen = input.int(21, "Slow length", minval = 1)
slPct = input.float(2.0, "Stop loss %", minval = 0.1, step = 0.1)
tpPct = input.float(4.0, "Take profit %", minval = 0.1, step = 0.1)

fast = ta.ema(close, fastLen)
slow = ta.ema(close, slowLen)
plot(fast, "Fast", color = color.orange)
plot(slow, "Slow", color = color.blue)

if ta.crossover(fast, slow)
    strategy.entry("Long", strategy.long)
    strategy.exit("Long SL/TP", "Long", stop = close * (1 - slPct / 100), limit = close * (1 + tpPct / 100))
if ta.crossunder(fast, slow)
    strategy.close("Long")
`,
	},
	{
		id:    "ma_cross",
		label: "EMA Cross Signals",
		en: `//@version=6
indicator("EMA Cross Signals", overlay = true)
fastLen = input.int(9, "Fast", minval = 1)
slowLen = input.int(21, "Slow", minval = 1)
fast = ta.ema(close, fastLen)
slow = ta.ema(close, slowLen)
bull = ta.crossover(fast, slow)
bear = ta.crossunder(fast, slow)

plot(fast, "Fast", color = #26a69a, linewidth = 2)
plot(slow, "Slow", color = #ef5350, linewidth = 2)
plotshape(bull, "Bullish Cross", shape.triangleup, location.belowbar, color.green, size = size.small)
plotshape(bear, "Bearish Cross", shape.triangledown, location.abovebar, color.red, size = size.small)
alertcondition(bull, "Bullish Cross", "Fast EMA crossed above Slow EMA")
alertcondition(bear, "Bearish Cross", "Fast EMA crossed below Slow EMA")
if bull and barstate.isconfirmed
    log.info("Bullish cross @ {0}", close)
if bear and barstate.isconfirmed
    log.warning("Bearish cross @ {0}", close)
`,
	},
	{
		id:    "supertrend",
		label: "SuperTrend Trend",
		en: `//@version=6
indicator("Custom SuperTrend", overlay = true)
factor = input.float(3.0, "Factor", minval = 0.1, step = 0.1)
atrLen = input.int(10, "ATR Length", minval = 1)
[st, dir] = ta.supertrend(factor, atrLen)
up = plot(dir < 0 ? st : na, "Up Trend", color = #26a69a, style = plot.style_linebr, linewidth = 2)
dn = plot(dir > 0 ? st : na, "Down Trend", color = #ef5350, style = plot.style_linebr, linewidth = 2)
body = plot(hl2, "Mid", display = display.none)
fill(body, up, color = color.new(#26a69a, 88))
fill(body, dn, color = color.new(#ef5350, 88))
`,
	},
	{
		id:    "dashboard",
		label: "Info Dashboard Table",
		en: `//@version=6
indicator("Market Dashboard", overlay = true)
rsiLen = input.int(14, "RSI Length", minval = 1)
emaLen = input.int(50, "EMA Length", minval = 1)
rsiVal = ta.rsi(close, rsiLen)
emaVal = ta.ema(close, emaLen)

var table dash = table.new(position.top_right, 2, 4, bgcolor = color.new(#1e222d, 15), border_color = #363a45, border_width = 1)
if barstate.islast
    table.cell(dash, 0, 0, "Symbol", text_color = color.gray, text_size = size.small)
    table.cell(dash, 1, 0, syminfo.ticker, text_color = color.white, text_size = size.small)
    table.cell(dash, 0, 1, "Price", text_color = color.gray, text_size = size.small)
    table.cell(dash, 1, 1, str.tostring(close, format.mintick), text_color = color.white, text_size = size.small)
    table.cell(dash, 0, 2, "RSI", text_color = color.gray, text_size = size.small)
    table.cell(dash, 1, 2, str.tostring(rsiVal, "#.##"), text_color = rsiVal > 70 ? #ef5350 : rsiVal < 30 ? #26a69a : color.white, text_size = size.small)
    table.cell(dash, 0, 3, "Trend", text_color = color.gray, text_size = size.small)
    table.cell(dash, 1, 3, close >= emaVal ? "Bullish" : "Bearish", text_color = close >= emaVal ? #26a69a : #ef5350, text_size = size.small)
`,
	},
}

func (tpl scriptTemplate) source() string {
	return tpl.en
}

func builtinScriptSource(file string) (string, error) {
	data, err := shipped.ReadFile(path.Join("indicators", file+".pine"))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// pineRefItem describes one built-in Pine symbol in autocomplete, hover, and
// the Reference drawer.
type pineRefItem struct {
	name   string
	insert string
	ns     string
	isFunc bool
	sig    string
}

var pineExtraBuiltins = []string{
	"indicator(", "strategy(", "study(",
	"plot(", "plotshape(", "plotchar(", "plotarrow(", "plotbar(", "plotcandle(",
	"hline(", "fill(", "bgcolor(", "barcolor(",
	"alert(", "alertcondition(",
	"log.info(", "log.warning(", "log.error(",
	"runtime.error(",
}

var pineSignatures = map[string]string{
	"indicator(":                "indicator(title, shorttitle, overlay, format, precision, max_labels_count, max_lines_count, max_boxes_count)",
	"strategy(":                 "strategy(title, shorttitle, overlay, initial_capital, default_qty_type, default_qty_value, commission_value, pyramiding)",
	"plot(":                     "plot(series, title, color, linewidth, style, offset, display)",
	"plotshape(":                "plotshape(series, title, style, location, color, offset, text, textcolor, size)",
	"plotchar(":                 "plotchar(series, title, char, location, color, offset, text, textcolor, size)",
	"plotarrow(":                "plotarrow(series, title, colorup, colordown, offset)",
	"plotcandle(":               "plotcandle(open, high, low, close, title, color, wickcolor, bordercolor)",
	"plotbar(":                  "plotbar(open, high, low, close, title, color)",
	"hline(":                    "hline(price, title, color, linestyle, linewidth)",
	"fill(":                     "fill(plot1, plot2, color, title)",
	"bgcolor(":                  "bgcolor(color, offset, title)",
	"barcolor(":                 "barcolor(color, offset, title)",
	"alert(":                    "alert(message, freq)",
	"alertcondition(":           "alertcondition(condition, title, message)",
	"log.info(":                 "log.info(message, ...args)",
	"log.warning(":              "log.warning(message, ...args)",
	"log.error(":                "log.error(message, ...args)",
	"runtime.error(":            "runtime.error(message)",
	"ta.sma(":                   "ta.sma(source, length) -> float",
	"ta.ema(":                   "ta.ema(source, length) -> float",
	"ta.rma(":                   "ta.rma(source, length) -> float",
	"ta.wma(":                   "ta.wma(source, length) -> float",
	"ta.hma(":                   "ta.hma(source, length) -> float",
	"ta.vwma(":                  "ta.vwma(source, length) -> float",
	"ta.rsi(":                   "ta.rsi(source, length) -> float",
	"ta.macd(":                  "ta.macd(source, fastlen, slowlen, siglen) -> [macd, signal, hist]",
	"ta.bb(":                    "ta.bb(series, length, mult) -> [middle, upper, lower]",
	"ta.kc(":                    "ta.kc(series, length, mult, useTrueRange) -> [middle, upper, lower]",
	"ta.atr(":                   "ta.atr(length) -> float",
	"ta.supertrend(":            "ta.supertrend(factor, atrPeriod) -> [supertrend, direction]",
	"ta.dmi(":                   "ta.dmi(diLength, adxSmoothing) -> [plusDI, minusDI, adx]",
	"ta.stoch(":                 "ta.stoch(source, high, low, length) -> float",
	"ta.crossover(":             "ta.crossover(source1, source2) -> bool",
	"ta.crossunder(":            "ta.crossunder(source1, source2) -> bool",
	"ta.cross(":                 "ta.cross(source1, source2) -> bool",
	"ta.pivothigh(":             "ta.pivothigh(source, leftbars, rightbars) -> float",
	"ta.pivotlow(":              "ta.pivotlow(source, leftbars, rightbars) -> float",
	"ta.highest(":               "ta.highest(source, length) -> float",
	"ta.lowest(":                "ta.lowest(source, length) -> float",
	"ta.valuewhen(":             "ta.valuewhen(condition, source, occurrence) -> float",
	"ta.barssince(":             "ta.barssince(condition) -> int",
	"ta.stdev(":                 "ta.stdev(source, length) -> float",
	"ta.linreg(":                "ta.linreg(source, length, offset) -> float",
	"ta.sar(":                   "ta.sar(start, inc, max) -> float",
	"ta.vwap(":                  "ta.vwap(source, anchor) -> float",
	"request.security(":         "request.security(symbol, timeframe, expression, gaps, lookahead)",
	"request.security_lower_tf(": "request.security_lower_tf(symbol, timeframe, expression, ignore_invalid_symbol, ignore_invalid_timeframe)",
	"strategy.entry(":           "strategy.entry(id, direction, qty, limit, stop, comment)",
	"strategy.exit(":            "strategy.exit(id, from_entry, qty, profit, limit, loss, stop, trail_price, trail_offset)",
	"strategy.close(":           "strategy.close(id, comment, qty, qty_percent)",
	"strategy.close_all(":       "strategy.close_all(comment)",
	"strategy.cancel(":          "strategy.cancel(id)",
	"strategy.cancel_all(":      "strategy.cancel_all()",
	"input.int(":                "input.int(defval, title, minval, maxval, step, options, tooltip, group, inline)",
	"input.float(":              "input.float(defval, title, minval, maxval, step, options, tooltip, group, inline)",
	"input.bool(":               "input.bool(defval, title, tooltip, group, inline)",
	"input.source(":             "input.source(defval, title, tooltip, group, inline)",
	"input.string(":             "input.string(defval, title, options, tooltip, group, inline)",
	"input.color(":              "input.color(defval, title, tooltip, group, inline)",
	"input.timeframe(":          "input.timeframe(defval, title, options, tooltip, group, inline)",
	"input.enum(":               "input.enum(defval, title, tooltip, group, inline)",
	"line.new(":                "line.new(x1, y1, x2, y2, xloc, extend, color, style, width)",
	"box.new(":                 "box.new(left, top, right, bottom, border_color, border_width, border_style, extend, xloc, bgcolor, text)",
	"label.new(":               "label.new(x, y, text, xloc, yloc, color, style, textcolor, size)",
	"table.new(":               "table.new(position, columns, rows, bgcolor, frame_color, frame_width, border_color, border_width)",
	"table.cell(":              "table.cell(table_id, column, row, text, width, height, text_color, text_halign, text_valign, text_size, bgcolor)",
	"polyline.new(":            "polyline.new(points, curved, closed, xloc, line_color, fill_color, line_style, line_width)",
	"linefill.new(":            "linefill.new(line1, line2, color)",
	"color.new(":               "color.new(color, transp)",
	"color.rgb(":               "color.rgb(red, green, blue, transp)",
	"color.from_gradient(":     "color.from_gradient(value, bottom_value, top_value, bottom_color, top_color)",
	"str.tostring(":            "str.tostring(value, format)",
	"str.format(":              "str.format(formatString, ...args)",
	"str.format_time(":         "str.format_time(time, format, timezone)",
}

var pineRefNamespaces = []string{
	"", "core", "ta", "math", "str", "array", "matrix", "map",
	"line", "box", "label", "table", "polyline", "linefill",
	"strategy", "request", "input", "timeframe", "ticker", "syminfo", "barstate", "color", "log",
}

var pineCatalogOnce = func() func() []pineRefItem {
	var cached []pineRefItem
	return func() []pineRefItem {
		if cached != nil {
			return cached
		}
		seen := map[string]bool{}
		add := func(raw string) {
			if raw == "" || seen[raw] {
				return
			}
			seen[raw] = true
			isFunc := strings.HasSuffix(raw, "(")
			name := strings.TrimSuffix(raw, "(")
			ns := "core"
			if i := strings.IndexByte(name, '.'); i > 0 {
				ns = name[:i]
			}
			cached = append(cached, pineRefItem{
				name:   name,
				insert: raw,
				ns:     ns,
				isFunc: isFunc,
				sig:    pineSignatures[raw],
			})
		}
		for _, n := range pineExtraBuiltins {
			add(n)
		}
		for _, n := range pine.Names() {
			add(n)
		}
		sort.Slice(cached, func(i, j int) bool { return cached[i].name < cached[j].name })
		return cached
	}
}()

var pineRefMapOnce = func() func() map[string]pineRefItem {
	var m map[string]pineRefItem
	return func() map[string]pineRefItem {
		if m != nil {
			return m
		}
		m = map[string]pineRefItem{}
		for _, it := range pineCatalogOnce() {
			m[it.name] = it
		}
		return m
	}
}()

// wordAtOffset returns the Pine identifier (including dots) surrounding off.
func wordAtOffset(src string, off int) (start, end int, word string) {
	if off < 0 || len(src) == 0 {
		return 0, 0, ""
	}
	if off > len(src) {
		off = len(src)
	}
	isWord := func(c byte) bool {
		return c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	if off == len(src) && off > 0 && isWord(src[off-1]) {
		off--
	}
	if !isWord(src[off]) {
		if off > 0 && isWord(src[off-1]) {
			off--
		} else {
			return off, off, ""
		}
	}
	start, end = off, off+1
	for start > 0 && isWord(src[start-1]) {
		start--
	}
	for end < len(src) && isWord(src[end]) {
		end++
	}
	return start, end, strings.Trim(src[start:end], ".")
}

var (
	reLocalFunc   = regexp.MustCompile(`(?m)^([a-zA-Z_][a-zA-Z0-9_]*)\s*\([^)]*\)\s*=>`)
	reLocalMethod = regexp.MustCompile(`(?m)^method\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*\(`)
	reLocalType   = regexp.MustCompile(`(?m)^(?:type|enum)\s+([a-zA-Z_][a-zA-Z0-9_]*)`)
	reLocalVar    = regexp.MustCompile(`(?m)^(?:(?:var|varip)\s+)?(?:(?:int|float|bool|color|string|line|label|box|table|linefill|polyline|array<[^>]+>|matrix<[^>]+>|map<[^>]+>)\s+)?([a-zA-Z_][a-zA-Z0-9_]*)\s*=(?:[^=]|$)`)
)

// localPineCompletions collects functions, methods, types, enums, and
// top-level variables declared in src so autocomplete knows the user's code.
func localPineCompletions(src, prefix string) []editor.Completion {
	seen := map[string]bool{}
	var out []editor.Completion
	add := func(label, insert string, kind editor.CompletionKind) {
		if label == "" || seen[label] || !strings.HasPrefix(label, prefix) {
			return
		}
		if pineKeywords[label] || pineTypes[label] || pineConsts[label] {
			return
		}
		seen[label] = true
		out = append(out, editor.Completion{Label: label, Insert: insert, Kind: kind})
	}
	for _, m := range reLocalType.FindAllStringSubmatch(src, -1) {
		add(m[1], m[1], editor.CompletionType)
	}
	for _, m := range reLocalMethod.FindAllStringSubmatch(src, -1) {
		add(m[1], m[1]+"(", editor.CompletionMethod)
	}
	for _, m := range reLocalFunc.FindAllStringSubmatch(src, -1) {
		add(m[1], m[1]+"(", editor.CompletionFunction)
	}
	for _, m := range reLocalVar.FindAllStringSubmatch(src, -1) {
		add(m[1], m[1], editor.CompletionVariable)
	}
	return out
}

// formatPine safely normalizes line endings, leading tabs, trailing spaces,
// excessive blank lines, and the trailing newline without altering Pine's
// significant indentation structure.
func formatPine(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	lines := strings.Split(src, "\n")
	var out []string
	blanks := 0
	for _, line := range lines {
		// Expand leading tabs to 4 spaces.
		i := 0
		var lead strings.Builder
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			if line[i] == '\t' {
				lead.WriteString("    ")
			} else {
				lead.WriteByte(' ')
			}
			i++
		}
		body := strings.TrimRight(line[i:], " \t")
		if body == "" {
			blanks++
			if blanks <= 2 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blanks = 0
		out = append(out, lead.String()+body)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// editorProblem is one clickable diagnostic in the Problems drawer.
type editorProblem struct {
	severity editor.Severity
	line     int // 1-based; 0 for runtime errors not tied to a source line
	col      int // 1-based
	bar      int // >= 0 for runtime errors
	msg      string
}

// liveScriptInfo returns the runtime error and log entries of the active
// chart's running instance of key, if any.
func (a *application) liveScriptInfo(key string) (runErr *pine.RunError, errText string, logs []pine.LogEntry) {
	if key == "" || strings.HasPrefix(key, "builtin:") {
		return nil, "", nil
	}
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != key {
			continue
		}
		s := a.seriesFor(ind)
		if s == nil || s.vm == nil {
			continue
		}
		if s.vm.Err != nil {
			if re, ok := s.vm.Err.(*pine.RunError); ok {
				runErr = re
			}
			errText = s.vm.Err.Error()
		}
		logs = s.vm.Logs
		return runErr, errText, logs
	}
	return nil, "", nil
}

func (tab *scriptTab) problems(a *application) []editorProblem {
	var out []editorProblem
	src := tab.st.Buffer.String()
	if tab.compileErr != nil {
		if e, ok := tab.compileErr.(*pine.Error); ok {
			ln := pine.Line(src, e.Start)
			col := e.Start - strings.LastIndexByte(src[:min(e.Start, len(src))], '\n')
			out = append(out, editorProblem{severity: editor.SeverityError, line: ln, col: max(col, 1), bar: -1, msg: e.Msg})
		} else {
			out = append(out, editorProblem{severity: editor.SeverityError, bar: -1, msg: tab.compileErr.Error()})
		}
	}
	if tab.script != nil {
		for _, w := range tab.script.Warnings {
			ln := pine.Line(src, w.Start)
			col := w.Start - strings.LastIndexByte(src[:min(w.Start, len(src))], '\n')
			out = append(out, editorProblem{severity: editor.SeverityWarning, line: ln, col: max(col, 1), bar: -1, msg: w.Msg})
		}
	}
	if re, errText, _ := a.liveScriptInfo(tab.key); errText != "" {
		bar := -1
		if re != nil {
			bar = re.Bar
		}
		out = append(out, editorProblem{severity: editor.SeverityError, bar: bar, msg: lang.F("Stopped: %s", errText)})
	}
	return out
}

func (a *application) ideDrawer(t *ui.Theme, k palette, ed *scriptEditor, tab *scriptTab) {
	_, _, allLogs := a.liveScriptInfo(tab.key)
	if ed.logCleared > len(allLogs) {
		ed.logCleared = 0
	}
	logs := allLogs[ed.logCleared:]
	probs := tab.problems(a)
	errCount, warnCount := 0, 0
	for _, p := range probs {
		if p.severity == editor.SeverityError {
			errCount++
		} else {
			warnCount++
		}
	}

	ui.Column().Key("pine-drawer").Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line), mygostyle.Background(k.bg)).Children(func() {
		// Drawer tab strip.
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 12), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center)).Children(func() {
			tabBtn := func(id, label string, count int, badge mygostyle.Color) {
				active := ed.drawerOpen && ed.drawerTab == id
				b := ui.ButtonBase().Key("pine-drawer-"+id).Label(label).Style(mygostyle.Height(22), mygostyle.Padding(0, 8), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
				if active {
					b.Style(mygostyle.Background(k.chosen))
				}
				ink := t.TextMuted
				if active {
					ink = k.accent
				}
				b.Children(func() {
					ui.Text(label).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
					if count > 0 {
						ui.Text(itoa(count)).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(badge), mygostyle.SingleLine(true))
					}
				}).OnClick(func() {
					if ed.drawerOpen && ed.drawerTab == id {
						ed.drawerOpen = false
					} else {
						ed.drawerOpen = true
						ed.drawerTab = id
					}
					ed.rev++
					a.publishUI()
				})
			}
			probColor := t.TextMuted
			if errCount > 0 {
				probColor = k.down
			} else if warnCount > 0 {
				probColor = mygostyle.RGB(240, 173, 78)
			}
			tabBtn("problems", lang.T("Problems"), len(probs), probColor)
			tabBtn("console", lang.T("Console"), len(logs), k.accent)
			tabBtn("reference", lang.T("Reference"), 0, t.TextMuted)
			ui.Box().Style(mygostyle.Grow(1))
			if ed.drawerOpen && ed.drawerTab == "console" && len(allLogs) > ed.logCleared {
				ui.ButtonBase().Key("pine-console-clear").Label(lang.T("Clear console")).Style(mygostyle.Height(20), mygostyle.Padding(0, 6), mygostyle.Radius(3), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
					ui.Text(lang.T("Clear")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
				}).OnClick(func() {
					ed.logCleared = len(allLogs)
					ed.rev++
					a.publishUI()
				})
			}
			toggleLabel := lang.T("Expand panel")
			if ed.drawerOpen {
				toggleLabel = lang.T("Collapse panel")
			}
			ui.ButtonBase().Key("pine-drawer-toggle").Label(toggleLabel).Style(mygostyle.Width(22), mygostyle.Height(20), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(3), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
				glyph := "▴"
				if ed.drawerOpen {
					glyph = "▾"
				}
				ui.Text(glyph).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
			}).OnClick(func() {
				ed.drawerOpen = !ed.drawerOpen
				ed.rev++
				a.publishUI()
			})
		})

		if !ed.drawerOpen {
			return
		}
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(ed.drawerH), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line), mygostyle.Overflow(mygostyle.Clip)).Children(func() {
			switch ed.drawerTab {
			case "console":
				a.ideConsoleBody(t, k, ed, logs)
			case "reference":
				a.ideReferenceBody(t, k, ed, tab)
			default:
				a.ideProblemsBody(t, k, tab, probs)
			}
		})
	})
}

func (a *application) ideProblemsBody(t *ui.Theme, k palette, tab *scriptTab, probs []editorProblem) {
	if len(probs) == 0 {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14)).Children(func() {
			ui.Text(lang.T("No compile or runtime problems.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
		})
		return
	}
	ui.ScrollView().Key("pine-problems-scroll").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 6), mygostyle.Gap(2)).Children(func() {
			for i, p := range probs {
				dot := mygostyle.RGB(240, 173, 78)
				loc := ""
				if p.severity == editor.SeverityError {
					dot = k.down
				}
				if p.line > 0 {
					loc = lang.F("Line %d", p.line)
				} else if p.bar >= 0 {
					loc = lang.F("Bar #%d", p.bar)
				}
				row := ui.ButtonBase().Key(fmt.Sprintf("pine-prob-%d", i)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 8), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
				row.Children(func() {
					ui.Box().Style(mygostyle.Width(7), mygostyle.Height(7), mygostyle.Radius(3.5), mygostyle.NoShrink(true), mygostyle.Background(dot))
					if loc != "" {
						ui.Text(loc).Style(mygostyle.FontSize(11.5), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
					}
					ui.Text(p.msg).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0))
				})
				if p.line > 0 {
					ln, col := p.line-1, max(p.col-1, 0)
					row.OnClick(func() {
						tab.st.GoTo(editor.Pos{Line: ln, Col: col})
						tab.wantFocus = true
						a.ed.rev++
						a.publishUI()
					})
				}
			}
		})
	})
}

func (a *application) ideConsoleBody(t *ui.Theme, k palette, ed *scriptEditor, logs []pine.LogEntry) {
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 10), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
			for _, lv := range []struct{ id, label string }{
				{"", lang.T("All")},
				{"info", "INFO"},
				{"warning", "WARN"},
				{"error", "ERROR"},
			} {
				active := ed.logLevel == lv.id
				b := ui.ButtonBase().Key("pine-log-lv-"+lv.id).Label(lv.label).Style(mygostyle.Height(20), mygostyle.Padding(0, 7), mygostyle.Radius(3), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
				if active {
					b.Style(mygostyle.Background(k.chosen))
				}
				ink := t.TextMuted
				if active {
					ink = k.accent
				}
				b.Children(func() { ui.Text(lv.label).Style(mygostyle.FontSize(11), mygostyle.TextColor(ink), mygostyle.SingleLine(true)) }).OnClick(func() {
					ed.logLevel = lv.id
					ed.rev++
					a.publishUI()
				})
			}
			q := ui.NewSignal(ed.logFilter)
			ui.TextInput(q).OnChange(func() {
				ed.logFilter = q.Peek()
				ed.rev++
				a.publishUI()
			}).Placeholder(lang.T("Filter logs…")).Key("pine-log-filter").Style(mygostyle.Width(180), mygostyle.Height(20), mygostyle.FontSize(11.5), mygostyle.Background(k.field), mygostyle.Margin(mygostyle.Pad(0, 0, 0, 8).Logical()))
		})
		filter := strings.ToLower(strings.TrimSpace(ed.logFilter))
		var shown []pine.LogEntry
		for _, entry := range logs {
			if ed.logLevel != "" && entry.Level != ed.logLevel {
				continue
			}
			if filter != "" && !strings.Contains(strings.ToLower(entry.Msg), filter) {
				continue
			}
			shown = append(shown, entry)
		}
		if len(shown) == 0 {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14)).Children(func() {
				ui.Text(lang.T("No log output yet. Calls to log.info(...) appear here once the script runs on the chart.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
			})
			return
		}
		ui.ScrollView().Key("pine-console-scroll").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 10), mygostyle.Gap(2)).Children(func() {
				for _, entry := range slices.Backward(shown) {
					ink := t.TextMuted
					tag := "INFO"
					switch entry.Level {
					case "warning":
						ink, tag = mygostyle.RGB(240, 173, 78), "WARN"
					case "error":
						ink, tag = k.down, "ERROR"
					}
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						ui.Text(tag).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(ink), mygostyle.Width(42), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
						ui.Text(lang.F("#%d", entry.Bar)).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.Width(48), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
						ui.Text(entry.Msg).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0))
					})
				}
			})
		})
	})
}

func (a *application) ideReferenceBody(t *ui.Theme, k palette, ed *scriptEditor, tab *scriptTab) {
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 10), mygostyle.Gap(4), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
			q := ui.NewSignal(ed.refQuery)
			ui.TextInput(q).OnChange(func() {
				ed.refQuery = q.Peek()
				ed.rev++
				a.publishUI()
			}).Placeholder(lang.T("Search Pine functions or variables…")).Key("pine-ref-query").Style(mygostyle.Width(220), mygostyle.Height(22), mygostyle.FontSize(11.5), mygostyle.Background(k.field))
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(3), mygostyle.Align(mygostyle.Center)).Children(func() {
				for _, ns := range pineRefNamespaces {
					label := ns
					if label == "" {
						label = lang.T("All")
					}
					active := ed.refNS == ns
					b := ui.ButtonBase().Key("pine-ref-ns-"+ns).Label(label).Style(mygostyle.Height(20), mygostyle.Padding(0, 6), mygostyle.Radius(3), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
					if active {
						b.Style(mygostyle.Background(k.chosen))
					}
					ink := t.TextMuted
					if active {
						ink = k.accent
					}
					b.Children(func() { ui.Text(label).Style(mygostyle.FontSize(11), mygostyle.TextColor(ink), mygostyle.SingleLine(true)) }).OnClick(func() {
						ed.refNS = ns
						ed.rev++
						a.publishUI()
					})
				}
			})
		})
		needle := strings.ToLower(strings.TrimSpace(ed.refQuery))
		var items []pineRefItem
		for _, it := range pineCatalogOnce() {
			if ed.refNS != "" && it.ns != ed.refNS {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(it.name), needle) && !strings.Contains(strings.ToLower(it.sig), needle) {
				continue
			}
			items = append(items, it)
			if len(items) >= 120 {
				break
			}
		}
		ui.ScrollView().Key("pine-ref-scroll").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 8), mygostyle.Gap(1)).Children(func() {
				if len(items) == 0 {
					ui.Text(lang.T("No matching built-in functions or variables.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(6))
					return
				}
				for _, it := range items {
					it := it
					row := ui.ButtonBase().Key("pine-ref-item-"+it.name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(3, 8), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
					row.Children(func() {
						ui.Text(it.name).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(k.accent), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
						if it.sig != "" {
							ui.Text(it.sig).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
						} else {
							ui.Text(it.ns).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
						}
					}).OnClick(func() {
						if !tab.readOnly {
							tab.st.Insert(it.insert)
							tab.wantFocus = true
							a.ed.rev++
							a.publishUI()
						}
					})
				}
			})
		})
	})
}
