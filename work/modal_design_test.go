package main

import (
	"image/color"
	"math"
	"path/filepath"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestUniversalModalDragResizeAndRecenter(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)

	// Settings dialog: drag, double-click re-center, and window-resize clamp.
	a.openSettings()
	tt.Frame()
	tt.Frame()
	start := findBounds(t, tt, "Chart settings")
	dragBy := func(el ui.Rect, dx, dy float32) ui.Rect {
		x, y := el.X+el.W/2, el.Y+28
		tt.Press(testPoint(x, y), 0)
		tt.MoveTo(testPoint(x+dx, y+dy))
		tt.Release(testPoint(x+dx, y+dy))
		tt.Frame()
		tt.Frame()
		return findBounds(t, tt, "Chart settings")
	}
	moved := dragBy(start, 180, -40)
	if math.Abs(float64((moved.X-start.X)-180)) > 1 || math.Abs(float64((moved.Y-start.Y)+40)) > 1 {
		t.Fatalf("settings moved to %v from %v, expected (+180, -40)", moved, start)
	}
	// Double-click header re-centers back to start.
	hx, hy := moved.X+moved.W/2, moved.Y+28
	tt.PressButton(testPoint(hx, hy), 0, 1)
	tt.ReleaseButton(testPoint(hx, hy), 0)
	tt.PressButton(testPoint(hx, hy), 0, 2)
	tt.ReleaseButton(testPoint(hx, hy), 0)
	tt.Frame()
	tt.Frame()
	if recentered := findBounds(t, tt, "Chart settings"); math.Abs(float64(recentered.X-start.X)) > 1 || math.Abs(float64(recentered.Y-start.Y)) > 1 {
		t.Fatalf("double-click recentered to %v, want %v", recentered, start)
	}
	// Drag to right edge, then shrink viewport: dialog must stay inside 1000×700.
	edge := dragBy(start, 500, 100)
	if edge.X+edge.W > 1320.5 {
		t.Fatalf("dragged past right edge: %v", edge)
	}
	tt.Resize(1000, 700)
	tt.Frame()
	tt.Frame()
	clamped := findBounds(t, tt, "Chart settings")
	if clamped.X < -0.5 || clamped.Y < -0.5 || clamped.X+clamped.W > 1000.5 || clamped.Y+clamped.H > 700.5 {
		t.Fatalf("after resize to 1000x700, settings drifted out of bounds: %v", clamped)
	}
	click(t, tt, "Close settings")
	if a.dialog {
		t.Fatal("settings failed to close after drag + resize")
	}

	// Restore window size and verify Indicators, Symbol search grip, and Interval quick drag.
	tt.Resize(1320, 820)
	tt.Frame()
	tt.Frame()

	click(t, tt, "Indicators")
	tt.Frame()
	indStart := findBounds(t, tt, "Add indicators")
	tt.Press(testPoint(indStart.X+indStart.W/2, indStart.Y+30), 0)
	tt.MoveTo(testPoint(indStart.X+indStart.W/2-90, indStart.Y+55))
	tt.Release(testPoint(indStart.X+indStart.W/2-90, indStart.Y+55))
	tt.Frame()
	tt.Frame()
	if indMoved := findBounds(t, tt, "Add indicators"); math.Abs(float64((indMoved.X-indStart.X)+90)) > 1 {
		t.Fatalf("indicators dialog did not drag: %v -> %v", indStart, indMoved)
	}
	click(t, tt, "Close the list of indicators")

	a.openSymSearch("")
	tt.Frame()
	tt.Frame()
	symStart := findBounds(t, tt, "Symbol search")
	tt.Press(testPoint(symStart.X+symStart.W/2, symStart.Y+8), 0)
	tt.MoveTo(testPoint(symStart.X+symStart.W/2+70, symStart.Y+28))
	tt.Release(testPoint(symStart.X+symStart.W/2+70, symStart.Y+28))
	tt.Frame()
	tt.Frame()
	if symMoved := findBounds(t, tt, "Symbol search"); math.Abs(float64((symMoved.X-symStart.X)-70)) > 1 {
		t.Fatalf("symbol search grip did not drag: %v -> %v", symStart, symMoved)
	}
	click(t, tt, "Close the search")

	a.ivq.open = true
	a.publishUI()
	tt.Frame()
	tt.Frame()
	ivStart := findBounds(t, tt, "Change interval")
	tt.Press(testPoint(ivStart.X+ivStart.W/2, ivStart.Y+24), 0)
	tt.MoveTo(testPoint(ivStart.X+ivStart.W/2-120, ivStart.Y-40))
	tt.Release(testPoint(ivStart.X+ivStart.W/2-120, ivStart.Y-40))
	tt.Frame()
	tt.Frame()
	if ivMoved := findBounds(t, tt, "Change interval"); math.Abs(float64((ivMoved.X-ivStart.X)+120)) > 1 {
		t.Fatalf("interval quick dialog did not drag: %v -> %v", ivStart, ivMoved)
	}
}

func TestSettingsTemplatesAndDefaults(t *testing.T) {
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchW = 340
	a.set.Chart.RightBars = 15
	a.set.Chart.Up = hexColor(mygostyle.Hex("#11aa66"))
	a.set.Chart.Theme = "dark"
	tt := newTester(a, true)

	openSettings(t, tt, "Candles")
	click(t, tt, "Template")
	click(t, tt, "Save as…")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("My Custom Look")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if len(a.set.StyleTemplates) != 1 || a.set.StyleTemplates[0].Name != "My Custom Look" {
		t.Fatalf("saved style templates = %+v", a.set.StyleTemplates)
	}

	// Save current style as default, then change to Monochrome preset.
	click(t, tt, "Template")
	click(t, tt, "Save as default")
	if a.set.DefaultStyle == nil || a.set.DefaultStyle.RightBars != 15 {
		t.Fatalf("default style not saved: %+v", a.set.DefaultStyle)
	}
	click(t, tt, "Template")
	click(t, tt, "Monochrome Pro")
	if a.set.Chart.VertGrid || a.set.Chart.Up != hexColor(mygostyle.Hex("#f3f4f6")) {
		t.Fatalf("Monochrome Pro preset did not apply: %+v", a.set.Chart)
	}

	// Apply defaults restores our saved custom default while preserving WatchW.
	a.set.Chart.WatchW = 310
	click(t, tt, "Template")
	click(t, tt, "Apply defaults")
	if a.set.Chart.RightBars != 15 || a.set.Chart.WatchW != 310 {
		t.Fatalf("Apply defaults got RightBars=%v WatchW=%v, want 15 and 310", a.set.Chart.RightBars, a.set.Chart.WatchW)
	}

	// Reset to TradingView defaults clears DefaultStyle and reverts to defaultStyle().
	click(t, tt, "Template")
	click(t, tt, "Reset to TradingView defaults")
	if a.set.DefaultStyle != nil || a.set.Chart.RightBars != defaultStyle().RightBars {
		t.Fatalf("Reset to TradingView defaults failed: def=%+v right=%v", a.set.DefaultStyle, a.set.Chart.RightBars)
	}

	// Re-apply saved template and delete it.
	click(t, tt, "Template")
	click(t, tt, "Apply template My Custom Look")
	if a.set.Chart.RightBars != 15 {
		t.Fatalf("saved template did not apply: RightBars=%v", a.set.Chart.RightBars)
	}
	click(t, tt, "Template")
	click(t, tt, "Delete template My Custom Look")
	if len(a.set.StyleTemplates) != 0 {
		t.Fatalf("template not deleted: %+v", a.set.StyleTemplates)
	}

	// Preview Light preset (popover stays open after deleting) then Cancel.
	click(t, tt, "TradingView Light")
	if a.set.Chart.Theme != "light" {
		t.Fatalf("expected preview theme light, got %q", a.set.Chart.Theme)
	}
	click(t, tt, "Cancel")
	if a.set.Chart.Theme != "dark" || a.set.Chart.RightBars != 15 {
		t.Fatalf("Cancel did not revert preview: theme=%q right=%v", a.set.Chart.Theme, a.set.Chart.RightBars)
	}
}

func TestRightUtilityRailWiring(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)

	// Watchlist fold/unfold.
	click(t, tt, "Toggle watchlist")
	if !a.set.Chart.WatchFolded {
		t.Fatal("watchlist rail button did not fold watchlist")
	}
	click(t, tt, "Toggle watchlist")
	if a.set.Chart.WatchFolded {
		t.Fatal("watchlist rail button did not unfold watchlist")
	}

	// Side panels.
	click(t, tt, "Toggle order book")
	if !a.set.OrderBook {
		t.Fatal("order book rail button did not open panel")
	}
	click(t, tt, "Toggle order book")
	if a.set.OrderBook {
		t.Fatal("order book rail button did not close panel")
	}

	click(t, tt, "Toggle options GEX")
	if !a.set.GEX {
		t.Fatal("GEX rail button did not open panel")
	}
	click(t, tt, "Toggle options GEX")
	if a.set.GEX {
		t.Fatal("GEX rail button did not close panel")
	}

	// Dialog openers (closed via each dialog's close button since the modal backdrop covers the rail).
	for _, tc := range []struct {
		label      string
		closeLabel string
		open       func() bool
	}{
		{"Object tree", "Close object tree", func() bool { return a.treeOpen }},
		{"Toggle chart notes", "Close notes", func() bool { return a.notesOpen }},
		{"Toggle economic calendar", "Close economic calendar", func() bool { return a.cal.Open }},
		{"Toggle symbol news", "Close news", func() bool { return a.news.Open }},
		{"Toggle market heatmap", "Close market heatmap", func() bool { return a.mkt.Open }},
		{"Toggle technical screener", "Close screener", func() bool { return a.scr.Open }},
	} {
		click(t, tt, tc.label)
		if !tc.open() {
			t.Fatalf("%s did not open", tc.label)
		}
		click(t, tt, tc.closeLabel)
		if tc.open() {
			t.Fatalf("%s did not close via %s", tc.label, tc.closeLabel)
		}
	}

	// Ensure no duplicate controls appear across bars.
	for _, dup := range []string{"Open alerts", "Open settings", "Toggle Pine Editor", "Watchlist position"} {
		if _, ok := tt.Find(dup); ok {
			t.Fatalf("duplicate control %q should not be present", dup)
		}
	}
	// Right-clicking Watchlist rail icon opens placement context menu.
	wb := findBounds(t, tt, "Toggle watchlist")
	tt.RightClickAt(testPoint(wb.X+wb.W/2, wb.Y+wb.H/2))
	if menu := tt.Menu(); len(menu) != 4 || menu[1] != "Under the chart" {
		t.Fatalf("right-clicking Watchlist rail button menu = %v, want 4 placement options", menu)
	}
}

func TestSavedLayoutNameAndUpdate(t *testing.T) {
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(a, true)

	click(t, tt, "Layout")
	click(t, tt, "Save layout")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Scalp Desk")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if a.set.Workspace != "Scalp Desk" || len(a.set.Workspaces) != 1 {
		t.Fatalf("saved workspace = %q (%d)", a.set.Workspace, len(a.set.Workspaces))
	}
	if !tt.HasText("Scalp Desk") {
		t.Fatal("top bar layout button does not show active saved layout name")
	}

	// Switch layout to 2h (layout menu stays open after saving), then click Update layout.
	click(t, tt, "Layout 2h")
	if a.set.Layout != "2h" {
		t.Fatalf("layout did not switch to 2h: %q", a.set.Layout)
	}
	click(t, tt, "Layout")
	click(t, tt, "Update layout Scalp Desk")
	if a.set.Workspaces[0].Layout != "2h" {
		t.Fatalf("updated workspace layout = %q, want 2h", a.set.Workspaces[0].Layout)
	}
}

func TestLightThemeIndicatorLegendReadable(t *testing.T) {
	set := defaultSettings()
	set.Chart.Theme = "light"
	set.Charts[0].Indicators = []indicator{{ID: 1, Kind: "ema", Params: []float64{20}}}
	a := testAppFrom(set)
	tt := newTester(a, false)
	tt.Frame()
	tt.Frame()

	row, ok := tt.Find("EMA 20")
	if !ok {
		t.Fatal("EMA 20 legend row missing")
	}
	img := tt.Image()
	darkPx := countPixels(img, row, func(p color.RGBA) bool {
		return int(p.R)+int(p.G)+int(p.B) < 240
	})
	if darkPx < 15 {
		t.Fatalf("indicator legend row on light theme has only %d dark pixels in %v (likely using dark-theme text on white background)", darkPx, row)
	}
	fold, ok := tt.Find("Collapse the indicators")
	if !ok {
		t.Fatal("collapse chevron missing")
	}
	foldDark := countPixels(img, fold, func(p color.RGBA) bool {
		return int(p.R)+int(p.G)+int(p.B) < 420
	})
	if foldDark < 5 {
		t.Fatalf("collapse chevron on light theme has only %d dark pixels in %v", foldDark, fold)
	}
}
