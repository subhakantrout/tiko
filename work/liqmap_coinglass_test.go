package main

import (
	"bytes"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/deriv"
	"candle/market"
)

func TestCoinGlassLiqMapDefaultsAndLegacy(t *testing.T) {
	k, ok := kindOf("liqmap")
	if !ok {
		t.Fatal("missing liqmap indicator kind")
	}
	if len(k.params) < 7 {
		t.Fatalf("liqmap params len = %d, want >= 7", len(k.params))
	}
	if k.params[3].def != 1 || k.params[4].def != 1 || k.params[5].def != 12 || k.params[6].def != 15 {
		t.Fatalf("unexpected CoinGlass defaults: %+v", k.params[3:])
	}

	a := testApp()
	a.indicators = []indicator{{Kind: "liqmap", Params: []float64{1, 0, 100}}}
	if a.liqMapStyle() != 0 || a.liqMapShowLabels() {
		t.Fatalf("legacy indicator should stay classic: style=%d labels=%v", a.liqMapStyle(), a.liqMapShowLabels())
	}

	a.indicators = []indicator{{Kind: "liqmap", Params: []float64{1, 0, 100, 1, 1, 12, 15}}}
	if a.liqMapStyle() != 1 || !a.liqMapShowLabels() || a.liqMapMaxLabels() != 12 || a.liqMapThreshold() != 0.15 {
		t.Fatalf("CoinGlass params mismatch: style=%d labels=%v max=%d thresh=%v",
			a.liqMapStyle(), a.liqMapShowLabels(), a.liqMapMaxLabels(), a.liqMapThreshold())
	}
}

func TestCoinGlassBandsAndSweptDetection(t *testing.T) {
	const cols, bins = 12, 60
	m := deriv.Map{
		Times: make([]int64, cols),
		Range: deriv.Range{Min: 3500, Max: 3680},
		Bins:  bins,
		Long:  make([]float32, cols*bins),
		Short: make([]float32, cols*bins),
		Scale: 1_000_000,
	}
	for c := range cols {
		m.Times[c] = int64(c) * 300_000
		// Active short cluster at bin 45 (~3636.5) and active long cluster at bin 10 (~3531.5).
		m.Short[c*bins+45] = 8_000_000
		m.Long[c*bins+10] = 6_000_000
		// Secondary short cluster at bin 35 (~3606.5).
		m.Short[c*bins+35] = 4_000_000
		// Historical pool at bin 22 (~3567.5) swept after column 7.
		if c <= 7 {
			m.Long[c*bins+22] = 7_500_000
		}
	}
	grid := compactLiqMap(m)
	if len(grid.cgLevels) != cols*bins {
		t.Fatalf("cgLevels len = %d, want %d", len(grid.cgLevels), cols*bins)
	}
	// Smoothing spreads energy into neighboring bins (44 and 46).
	if grid.cgLevels[11*bins+44] == 0 || grid.cgLevels[11*bins+45] <= grid.cgLevels[11*bins+44] {
		t.Fatalf("expected smoothed ribbon around bin 45: b44=%d b45=%d", grid.cgLevels[11*bins+44], grid.cgLevels[11*bins+45])
	}
	if len(grid.swept) != 1 || grid.swept[0].EndTime != m.Times[7] {
		t.Fatalf("swept = %+v, want 1 pool ending at %d", grid.swept, m.Times[7])
	}
	bands := extractLiqBands(grid.latest, 3560, 10)
	if len(bands) != 3 {
		t.Fatalf("bands len = %d, want 3: %+v", len(bands), bands)
	}
	if bands[0].Notional != 8_000_000 || bands[0].Long {
		t.Fatalf("top band = %+v, want 8M short", bands[0])
	}
}

func TestCoinGlassRenderAndOverlays(t *testing.T) {
	const cols, bins = 12, 40
	m := deriv.Map{
		Times: make([]int64, cols),
		Range: deriv.Range{Min: 3500, Max: 3700},
		Bins:  bins,
		Long:  make([]float32, cols*bins),
		Short: make([]float32, cols*bins),
		Scale: 1_000_000,
	}
	bars := make([]market.Bar, cols)
	for c := range cols {
		m.Times[c] = int64(c) * 300_000
		bars[c] = market.Bar{T: m.Times[c], O: 3550, H: 3560, L: 3540, C: 3555}
		m.Short[c*bins+30] = 12_000_000
		m.Long[c*bins+8] = 9_000_000
		m.Short[c*bins+22] = 5_000_000
		if c <= 6 {
			m.Long[c*bins+14] = 8_000_000
		}
	}
	grid := compactLiqMap(m)
	render := func(styleVal float64, w float32) []byte {
		a := testApp()
		a.symbol = "XAUUSDT.P"
		a.interval = "5m"
		a.indicators = []indicator{{Kind: "liqmap", Params: []float64{1, 0, 100, styleVal, 1, 12, 15}}}
		a.lmap = &liqMapState{sym: a.symbol, gen: a.gen, win: 1, m: grid, rev: 1}
		k := paletteFor(true)
		y := func(v float64) float32 { return 240 - float32((v-3500)/200)*220 }
		xAt := func(i int) float32 { return 20 + float32(i)*24 }
		tt := ui.NewTester(func() {
			ui.Box().Style(s.Width(w), s.Height(260)).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, s.Hex("#0d1117"), 0)
				a.drawLiqMap(p, r, bars, xAt, 24, y)
				a.drawLiqOverlays(p, r, bars, xAt, 24, y, k)
			})
		}, w, 260)
		tt.Frame()
		return tt.Image().Pix
	}
	classic := render(0, 480)
	cg := render(1, 480)
	if bytes.Equal(classic, cg) {
		t.Fatal("CoinGlass style rendered identically to Classic style")
	}
	// Narrow plot must render safely without label gutter overflow or panic.
	_ = render(1, 180)
}
