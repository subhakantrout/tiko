// Ported from https://github.com/zadescoxp/order-flow-screener (Apache-2.0, commit d65197f): hooks/useLiquidationHistory.ts and lib/render/liquidationHeatmap.ts, rewritten in Go and changed.

package main

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/deriv"
	"candle/lang"
	"candle/market"
)

// 订单流 › 爆仓价位热力图: where the positions opened over a window would be
// liquidated, by the model of deriv.BuildMap, drawn faintly behind the
// candles. It reads its own bars and open interest from the chart's exchange, at the
// window's period, whatever the chart's bars are.

// liqMapWindows are the windows the model runs over: the period of its
// bars and how many.
var liqMapWindows = []liqMapWindow{{"12h", "5m", 300_000, 144}, {"24h", "5m", 300_000, 288}, {"3d", "15m", 900_000, 288}, {"7d", "1h", 3_600_000, 168}}

type liqMapWindow struct {
	name, period string
	periodMs     int64
	bars         int
}

// liqMapBins are the rows of prices the map has.
const liqMapBins = 240

// liqMapState is the chart's map, worked out again as each period closes.
// Only the main thread touches it.
type liqMapState struct {
	sym          string
	gen          int
	win          int
	stop         context.CancelFunc
	m            liqMapGrid
	err          string
	rev          int64
	bitmap       *ui.Bitmap
	bitmapRev    int64
	brightness   float32
	ramp         [17]*image.Uniform
	cgBitmap     *ui.Bitmap
	cgBitmapRev  int64
	cgBrightness float32
	cgThreshold  float32
	cgRamp       [65]*image.Uniform
	cols, edges  []image.Point // snapped column extents and (boundary, boundary+1 DIP) for each price
	screen       []liqMapLayer
	screenCG     bool
	screenRev    int64
	screenBright float32
	screenThresh float32
	bounds       image.Rectangle
}

// liqBandLabel is a prominent liquidation pool (active or recently swept)
// extracted for CoinGlass-style inline callouts.
type liqBandLabel struct {
	Price     float64
	Notional  float64
	Long      bool
	Level     float32 // normalized 0..1 intensity
	EndTime   int64   // non-zero for historical swept pools
}

// Historical columns only draw a quantized color ramp (17 levels for classic,
// 65 vertically smoothed levels for CoinGlass). Cluster summaries need the
// exact long and short notionals of the last column only.
type liqMapGrid struct {
	Times    []int64
	Bins     int
	Range    deriv.Range
	Scale    float64
	levels   []byte
	cgLevels []byte
	swept    []liqBandLabel
	latest   deriv.Map
}

func compactLiqMap(m deriv.Map) liqMapGrid {
	grid := liqMapGrid{Times: m.Times, Bins: m.Bins, Range: m.Range, Scale: m.Scale}
	cols := len(m.Times)
	if cols == 0 || m.Bins <= 0 || m.Scale <= 0 {
		return grid
	}
	grid.levels = make([]byte, len(m.Long))
	for i := range grid.levels {
		grid.levels[i] = byte(min(1, float64(m.Long[i]+m.Short[i])/m.Scale) * 16)
	}
	// Smooth each column with a 5-bin vertical kernel so adjacent leverage
	// bands merge into clean, bright horizontal CoinGlass-style ribbons.
	kernel := [5]float32{0.22, 0.55, 1.0, 0.55, 0.22}
	smooth := make([]float32, len(m.Long))
	nonZero := make([]float32, 0, len(m.Long)/4)
	for c := range cols {
		off := c * m.Bins
		for b := range m.Bins {
			var acc float32
			for d := -2; d <= 2; d++ {
				nb := b + d
				if nb >= 0 && nb < m.Bins {
					acc += (m.Long[off+nb] + m.Short[off+nb]) * kernel[d+2]
				}
			}
			if acc > 0 {
				smooth[off+b] = acc
				nonZero = append(nonZero, acc)
			}
		}
	}
	cgScale := float32(m.Scale)
	if len(nonZero) > 0 {
		slices.Sort(nonZero)
		cgScale = max(nonZero[min(len(nonZero)-1, int(float64(len(nonZero))*0.992))], 1e-9)
	}
	grid.cgLevels = make([]byte, len(smooth))
	for i, v := range smooth {
		if v > 0 {
			grid.cgLevels[i] = byte(min(1, v/cgScale) * 64)
		}
	}
	grid.swept = findSweptPools(m, 3)
	end := cols - 1
	m.Times = m.Times[end:]
	m.Long = slices.Clone(m.Long[end*m.Bins:])
	m.Short = slices.Clone(m.Short[end*m.Bins:])
	grid.latest = m
	return grid
}

// findSweptPools finds up to limit large historical bands that persisted for
// several periods and were swept to zero before the latest column.
func findSweptPools(m deriv.Map, limit int) []liqBandLabel {
	cols, bins := len(m.Times), m.Bins
	if cols < 8 || bins <= 0 || m.Scale <= 0 || limit <= 0 {
		return nil
	}
	poolAt := func(arr []float32, col, b int) float64 {
		off := col * bins
		var sum float64
		for i := max(0, b-2); i <= min(bins-1, b+2); i++ {
			sum += float64(arr[off+i])
		}
		return sum
	}
	maxLatest := 0.0
	for b := range bins {
		maxLatest = max(maxLatest, poolAt(m.Long, cols-1, b), poolAt(m.Short, cols-1, b))
	}
	floor := max(m.Scale*1.1, maxLatest*0.52)
	var cands []liqBandLabel
	for _, isLong := range []bool{false, true} {
		arr := m.Short
		if isLong {
			arr = m.Long
		}
		for b := range bins {
			if arr[(cols-1)*bins+b] > 0 {
				continue
			}
			peak, peakCol := 0.0, -1
			run, endCol := 0, -1
			for c := cols - 2; c >= 0; c-- {
				v := float64(arr[c*bins+b])
				if v > 0 {
					if endCol < 0 {
						endCol = c
					}
					run++
					if pv := poolAt(arr, c, b); pv > peak {
						peak, peakCol = pv, c
					}
				} else if endCol >= 0 {
					break
				}
			}
			if peakCol >= 0 && run >= 4 && peak >= floor && endCol < cols-2 {
				lv := float32(min(1, peak/max(maxLatest, m.Scale*2)))
				cands = append(cands, liqBandLabel{
					Price:    m.Range.Price(b, bins),
					Notional: peak,
					Long:     isLong,
					Level:    lv,
					EndTime:  m.Times[endCol],
				})
			}
		}
	}
	slices.SortFunc(cands, func(x, y liqBandLabel) int {
		if x.Notional != y.Notional {
			if x.Notional > y.Notional {
				return -1
			}
			return 1
		}
		return 0
	})
	var out []liqBandLabel
	for _, c := range cands {
		dup := false
		for _, prev := range out {
			if math.Abs(float64(m.Range.Bin(c.Price, bins)-m.Range.Bin(prev.Price, bins))) < 8 {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	return out
}

type liqMapLayer struct {
	bmp  *ui.Bitmap
	rect image.Rectangle
}

// liqMapKind is 爆仓价位热力图（估算）. It has no plots: drawLiqMap draws it.
type liqMapKind struct{}

// liqMapWin is the window of the chart's first map, -1 for none.
func (a *application) liqMapWin() int {
	for _, ind := range a.indicators {
		if ind.Kind == "liqmap" && a.indShown(&ind) {
			if len(ind.Params) > 0 {
				return min(max(int(ind.Params[0]), 0), len(liqMapWindows)-1)
			}
			return 1
		}
	}
	return -1
}

func (liqMapKind) rev(a *application) int64 {
	win := a.liqMapWin()
	if win < 0 || !a.supportsDerivs(a.symbol) {
		return 0
	}
	if s := a.lmap; s != nil && s.sym == a.symbol && s.gen == a.gen && s.win == win {
		return s.rev
	}
	src, ok := a.derivsOf(a.symbol)
	if !ok {
		return 0
	}
	a.stopLiqMap()
	ctx, stop := context.WithCancel(context.Background())
	s := &liqMapState{sym: a.symbol, gen: a.gen, win: win, stop: stop}
	a.lmap = s
	c := a.cell
	a.spawn(func() {
		errWait := 30 * time.Second
		for {
			m, err := loadLiqMap(ctx, src, s.sym, liqMapWindows[win])
			if ctx.Err() != nil {
				return
			}
			grid := compactLiqMap(m)
			a.postStream("", c, func() {
				if c.lmap != s {
					return
				}
				if err != nil {
					s.err = errText(err)
				} else {
					s.m, s.err = grid, ""
				}
				s.rev++
			})
			// Again once the period after this one has closed, and Binance
			// has put out its open interest, some seconds after.
			p := liqMapWindows[win].periodMs
			now := time.Now().UnixMilli()
			wait := time.Duration(max((now/p+1)*p-now+20_000, 30_000)) * time.Millisecond
			if err != nil {
				wait = errWait
				errWait = min(errWait*2, 5*time.Minute)
			} else {
				errWait = 30 * time.Second
			}
			if !sleep(ctx, wait) {
				return
			}
		}
	})
	return s.rev
}

func (liqMapKind) fill(*application, []market.Bar, []float64, [][]float64) {}

func (liqMapKind) status(a *application) (string, bool) { return perpStatus(a) }

func (a *application) stopLiqMap() {
	if a.lmap != nil {
		a.lmap.stop()
		a.lmap = nil
	}
}

// syncLiqMap stops the chart's map once it has none or shows another market.
func (a *application) syncLiqMap() {
	if s := a.lmap; s != nil && (s.sym != a.symbol || s.gen != a.gen || s.win != a.liqMapWin()) {
		a.stopLiqMap()
	}
}

// loadLiqMap reads a window's bars, with one more so that the first has a
// change of open interest, and its open interest, and runs the model.
func loadLiqMap(ctx context.Context, src derivSource, sym string, w liqMapWindow) (deriv.Map, error) {
	kl, err := src.Klines(ctx, sym, w.period, 0, w.bars+1)
	if err != nil {
		return deriv.Map{}, err
	}
	hist, err := src.OpenInterestHist(ctx, sym, w.period, 0, min(500, w.bars+1))
	if err != nil {
		return deriv.Map{}, err
	}
	bars := make([]deriv.LevelBar, 0, len(kl))
	for _, b := range kl {
		if b.H > 0 && b.L > 0 && b.C > 0 {
			bars = append(bars, deriv.LevelBar{T: b.T, H: b.H, L: b.L, C: b.C, V: b.V, Buy: b.Buy})
		}
	}
	samples := make([]deriv.OISample, len(hist))
	buyShare := make(map[int64]float64)
	for i, h := range hist {
		samples[i] = deriv.OISample{T: h.T, OI: h.OI}
		if h.TakerBuyShare != nil {
			buyShare[h.T-w.periodMs] = *h.TakerBuyShare
		}
	}
	isGate := strings.HasPrefix(sym, "GATE:")
	if p, ok := src.(interface{ activeVenue() string }); ok {
		isGate = strings.HasPrefix(p.activeVenue(), "GATE:")
	}
	for i := range bars {
		if share, ok := buyShare[bars[i].T]; ok {
			bars[i].Buy = bars[i].V * share
		} else if isGate {
			bars[i].Buy = bars[i].V / 2
		}
	}
	deriv.AttachOI(bars, samples, w.periodMs)
	r, ok := deriv.PriceRange(bars)
	if !ok || len(bars) < 2 {
		return deriv.Map{}, nil
	}
	return deriv.BuildMap(bars, r, liqMapBins), nil
}

// clusters are the strongest bands of the chart's map about price.
func (s *liqMapState) clusters(price float64) deriv.Clusters {
	return deriv.SummarizeClusters(s.m.latest, price, 2)
}

// legend says it is a model's, and its strongest bands either side.
func (l liqMapKind) legend(a *application, k palette) []ui.Span {
	if !a.supportsDerivs(a.symbol) {
		return nil
	}
	s := a.lmap
	out := []ui.Span{span(lang.T("Estimated model"), 12, k.amber, 0)}
	if px, ok := a.goldProxySym(a.symbol); ok {
		out = append(out, span("  "+lang.F("Proxy: %s", px), 12, k.amber, 0))
	}
	switch {
	case s == nil || s.rev == 0:
		return append(out, span("  "+lang.T("Working out…"), 12, k.muted, 0))
	case s.err != "":
		return append(out, span("  "+lang.F("Not loaded: %s", shorten(s.err, 60)), 12, k.down, 0))
	}
	bars := a.live()
	if len(bars) == 0 || a.replay.active {
		return out
	}
	c := s.clusters(bars[len(bars)-1].C)
	if c.Above != nil {
		out = append(out, span("  "+lang.T("Shorts above"), 12, k.muted, 0),
			span(" $"+formatVolume(c.Above.Notional)+" ≈ "+a.commaPrice(a.symbol, c.Above.Price), 12, k.up, 0))
	}
	if c.Below != nil {
		out = append(out, span("  "+lang.T("Longs below"), 12, k.muted, 0),
			span(" $"+formatVolume(c.Below.Notional)+" ≈ "+a.commaPrice(a.symbol, c.Below.Price), 12, k.down, 0))
	}
	return out
}

// The heatmap's colors: classic violet-to-amber and CoinGlass Viridis scale.
var (
	liqMapLow  = mygostyle.Hex("#5e35b1")
	liqMapHigh = mygostyle.Hex("#ffca28")

	cgStop0 = mygostyle.Hex("#1b0c41") // deep indigo
	cgStop1 = mygostyle.Hex("#344a89") // slate blue
	cgStop2 = mygostyle.Hex("#21918c") // ocean teal
	cgStop3 = mygostyle.Hex("#5ec962") // bright green-teal
	cgStop4 = mygostyle.Hex("#fde725") // electric yellow
	cgStop5 = mygostyle.Hex("#ffff33") // luminous yellow

	cgMaxShortCol = mygostyle.Hex("#08c973")
	cgMaxLongCol  = mygostyle.Hex("#ff6d2d")
)

const liqLabelGutter = float32(130)

var liqMapRamp = liqMapColors(1)

func liqMapColors(brightness float32) (ramp [17]*image.Uniform) {
	for i := range ramp {
		t := float32(i) / 16
		c := liqMapLow.Mix(liqMapHigh, t).Alpha((0.05 + 0.25*t) * brightness)
		ramp[i] = image.NewUniform(color.RGBA{R: mul(c.R, c.A), G: mul(c.G, c.A), B: mul(c.B, c.A), A: c.A})
	}
	return
}

// coinglassColor maps normalized intensity t in [0..1] onto the CoinGlass
// Viridis palette with high contrast against dark backgrounds.
func coinglassColor(t, brightness float32) mygostyle.Color {
	t = min(max(t, 0), 1)
	var base mygostyle.Color
	switch {
	case t < 0.25:
		base = cgStop0.Mix(cgStop1, t/0.25)
	case t < 0.50:
		base = cgStop1.Mix(cgStop2, (t-0.25)/0.25)
	case t < 0.76:
		base = cgStop2.Mix(cgStop3, (t-0.50)/0.26)
	case t < 0.90:
		base = cgStop3.Mix(cgStop4, (t-0.76)/0.14)
	default:
		base = cgStop4.Mix(cgStop5, (t-0.90)/0.10)
	}
	alpha := (0.34 + 0.66*t) * brightness
	return base.Alpha(min(max(alpha, 0), 1))
}

// coinglassTextColor keeps low/mid callout labels readable on dark pills while
// preserving the yellow/teal hue of their band.
func coinglassTextColor(t float32) mygostyle.Color {
	return coinglassColor(t, 1).Alpha(1).Mix(mygostyle.Hex("#ffffff"), 0.28*(1-min(max(t, 0), 1)))
}

func coinglassRampColors(brightness, threshold float32) (ramp [65]*image.Uniform) {
	ramp[0] = image.NewUniform(color.RGBA{})
	cutoff := min(max(threshold, 0), 0.85)
	span := max(1-cutoff, 0.05)
	for i := 1; i < len(ramp); i++ {
		raw := float32(i) / 64
		if raw <= cutoff {
			ramp[i] = ramp[0]
			continue
		}
		u := float32(math.Pow(float64((raw-cutoff)/span), 0.72))
		c := coinglassColor(u, brightness)
		ramp[i] = image.NewUniform(color.RGBA{R: mul(c.R, c.A), G: mul(c.G, c.A), B: mul(c.B, c.A), A: c.A})
	}
	return
}

func (s *liqMapState) rebuildTexture(brightness float32) {
	s.ramp = liqMapRamp
	if brightness != 1 {
		s.ramp = liqMapColors(brightness)
	}
	s.brightness = brightness
	m := s.m

	img := image.NewRGBA(image.Rect(0, 0, len(m.Times), m.Bins))
	for c := range m.Times {
		for b := range m.Bins {
			i := c*m.Bins + b
			lv := m.levels[i]
			if lv > 0 {
				img.SetRGBA(c, m.Bins-1-b, s.ramp[lv].C.(color.RGBA))
			}
		}
	}
	s.bitmap, s.bitmapRev = ui.NewBitmap(img).Pixelated(), s.rev
	s.screen = nil
	s.cols = make([]image.Point, len(m.Times))
	s.edges = make([]image.Point, m.Bins+1)
}

func (s *liqMapState) rebuildCGTexture(brightness, threshold float32) {
	s.cgRamp = coinglassRampColors(brightness, threshold)
	s.cgBrightness = brightness
	s.cgThreshold = threshold
	m := s.m
	if len(m.cgLevels) != len(m.Times)*m.Bins {
		s.cgBitmap, s.cgBitmapRev = nil, s.rev
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, len(m.Times), m.Bins))
	for c := range m.Times {
		for b := range m.Bins {
			lv := m.cgLevels[c*m.Bins+b]
			if lv > 0 {
				if rgba := s.cgRamp[lv].C.(color.RGBA); rgba.A > 0 {
					img.SetRGBA(c, m.Bins-1-b, rgba)
				}
			}
		}
	}
	s.cgBitmap, s.cgBitmapRev = ui.NewBitmap(img), s.rev
	s.screen = nil
	s.cols = make([]image.Point, len(m.Times))
	s.edges = make([]image.Point, m.Bins+1)
}

// drawLiqMap draws the chart's map behind the candles: each of its columns
// over the time it stands for, the newest on to the right edge (or before the
// CoinGlass label gutter), each band of prices as strong as what waits there
// against the map's scale.
func (a *application) drawLiqMap(p *ui.Painter, plot ui.Rect, bars []market.Bar, x func(int) float32, sp float32, y func(float64) float32) {
	s := a.lmap
	if s == nil || s.m.Scale <= 0 || len(bars) == 0 || a.liqMapWin() < 0 {
		return
	}
	m := s.m
	ivMs := max(a.intervalMs(), 1)
	period := liqMapWindows[s.win].periodMs
	barIdx := 0
	at := func(t int64) float32 { // monotonic fast-path for sorted m.Times, safe on overlaps
		for barIdx > 0 && bars[barIdx-1].T > t {
			barIdx--
		}
		for barIdx < len(bars) && bars[barIdx].T <= t {
			barIdx++
		}
		i := barIdx - 1
		if i < 0 {
			return float32(math.Inf(-1))
		}
		return x(i) + (float32(t-bars[i].T)/float32(ivMs)-0.5)*sp
	}
	if len(m.Times) == 0 || m.Bins <= 0 {
		return
	}
	cg := a.liqMapStyle() == 1
	brightness := a.liqMapBrightness()
	threshold := a.liqMapThreshold()
	if cg {
		if s.cgBitmap == nil || s.cgBitmapRev != s.rev || s.cgBrightness != brightness || s.cgThreshold != threshold {
			s.rebuildCGTexture(brightness, threshold)
		}
	} else if s.bitmap == nil || s.bitmapRev != s.rev || s.brightness != brightness {
		s.rebuildTexture(brightness)
	}
	mapRight := plot.X + plot.W
	if cg && a.liqMapShowLabels() && plot.W > liqLabelGutter*2 {
		mapRight -= liqLabelGutter
	}
	sc := p.Scale()
	pixel := func(v float32) int { return int(math.Floor(float64(v*sc) + 0.5)) }
	bounds := image.Rect(pixel(plot.X), pixel(plot.Y), pixel(mapRight), pixel(plot.Y+plot.H))
	if bounds.Empty() {
		return
	}
	changed := bounds != s.bounds || s.screenCG != cg || s.screenRev != s.rev || s.screenBright != brightness || (cg && s.screenThresh != threshold)
	regular := true
	var width, height int
	for c, t := range m.Times {
		x0, x1 := at(t), at(t+period)
		if c == len(m.Times)-1 {
			x1 = mapRight
		}
		var column image.Point
		if x1 >= plot.X && x0 <= mapRight && !math.IsInf(float64(x0), -1) {
			column = image.Pt(pixel(x0), pixel(x0+max(x1-x0, 1)))
		}
		if c == 0 {
			width = column.Y - column.X
		}
		regular = regular && width > 0 && column.Y-column.X == width && (c == 0 || s.cols[c-1].Y == column.X)
		changed = changed || s.cols[c] != column
		s.cols[c] = column
	}
	step := (m.Range.Max - m.Range.Min) / float64(m.Bins)
	for i := range s.edges {
		v := y(m.Range.Min + float64(i)*step)
		edge := image.Pt(pixel(v), pixel(v+1))
		if i > 0 {
			h := s.edges[i-1].X - edge.X
			if i == 1 {
				height = h
			}
			regular = regular && height > 0 && h == height && edge.Y <= s.edges[i-1].X
		}
		changed = changed || s.edges[i] != edge
		s.edges[i] = edge
	}
	dest := func(r image.Rectangle) ui.Rect {
		return ui.Rect{X: float32(r.Min.X) / sc, Y: float32(r.Min.Y) / sc, W: float32(r.Dx()) / sc, H: float32(r.Dy()) / sc}
	}
	bmp := s.bitmap
	if cg {
		bmp = s.cgBitmap
	}
	if bmp == nil {
		return
	}
	if regular {
		s.screen = nil
		r := image.Rect(s.cols[0].X, s.edges[m.Bins].X, s.cols[len(s.cols)-1].Y, s.edges[0].X)
		p.ImageRegion(bmp, ui.Rect{}, dest(r))
		return
	}
	// A log axis, an extended last column or a sub-DIP band cannot be drawn
	// by uniformly stretching the source grid. Project the snapped cells once
	// per change in geometry, preserving the original one-DIP minimum.
	if changed || s.screen == nil {
		if cg {
			s.projectGrid(bounds, m.cgLevels, s.cgRamp[:], true, brightness, threshold)
		} else {
			s.projectGrid(bounds, m.levels, s.ramp[:], false, brightness, 0)
		}
	}
	for _, layer := range s.screen {
		p.ImageRegion(layer.bmp, ui.Rect{}, dest(layer.rect))
	}
}

// Keep overlapped bands on separate transparent layers. Rounding each blend
// into the underlying chart differs from flattening several bands first.
func (s *liqMapState) projectGrid(bounds image.Rectangle, srcLevels []byte, ramp []*image.Uniform, cg bool, brightness, threshold float32) {
	type band struct {
		r     image.Rectangle
		level byte
	}
	type layer struct {
		rect  image.Rectangle
		bands []band
		top   int
	}
	var layers []layer
	for c, col := range s.cols {
		if col.X >= col.Y || col.Y <= bounds.Min.X || col.X >= bounds.Max.X {
			continue
		}
		base := 0
		for i := range layers {
			if layers[i].rect.Max.X > col.X {
				base = i + 1
			}
			layers[i].top = bounds.Max.Y
		}
		bins := s.m.Bins
		levels := srcLevels[c*bins : (c+1)*bins]
		for b := 0; b < bins; {
			e := b + 1
			for e < bins && levels[e] == levels[b] {
				e++
			}
			r := image.Rect(col.X, s.edges[e].X, col.Y, max(s.edges[b].X, s.edges[e].Y)).Intersect(bounds)
			if lv := levels[b]; lv != 0 && int(lv) < len(ramp) && ramp[lv].C.(color.RGBA).A > 0 && !r.Empty() {
				i := len(layers) - 1
				for i >= base && layers[i].top >= r.Max.Y {
					i--
				}
				i = max(i+1, base)
				if i == len(layers) {
					layers = append(layers, layer{})
				}
				l := &layers[i]
				l.top = r.Min.Y
				l.rect = l.rect.Union(r)
				l.bands = append(l.bands, band{r, lv})
			}
			b = e
		}
	}
	s.screen = make([]liqMapLayer, 0, len(layers))
	s.bounds = bounds
	s.screenCG, s.screenRev, s.screenBright, s.screenThresh = cg, s.rev, brightness, threshold
	for _, l := range layers {
		img := image.NewRGBA(image.Rect(0, 0, l.rect.Dx(), l.rect.Dy()))
		for _, b := range l.bands {
			draw.Draw(img, b.r.Sub(l.rect.Min), ramp[b.level], image.Point{}, draw.Src)
		}
		s.screen = append(s.screen, liqMapLayer{ui.NewBitmap(img), l.rect})
	}
}

func (a *application) liqMapInd() *indicator {
	for i := range a.indicators {
		if a.indicators[i].Kind == "liqmap" && a.indShown(&a.indicators[i]) {
			return &a.indicators[i]
		}
	}
	return nil
}

func (a *application) liqMapBrightness() float32 {
	if ind := a.liqMapInd(); ind != nil && len(ind.Params) > 2 && ind.Params[2] > 0 {
		return float32(min(max(ind.Params[2], 25), 200) / 100)
	}
	return 1
}

// liqMapStyle returns 0 for classic violet-amber and 1 for CoinGlass. Older
// saved indicators (and legacy tests) without param 3 stay classic.
func (a *application) liqMapStyle() int {
	if ind := a.liqMapInd(); ind != nil && len(ind.Params) > 3 {
		if ind.Params[3] != 0 {
			return 1
		}
	}
	return 0
}

func (a *application) liqMapShowLabels() bool {
	if ind := a.liqMapInd(); ind != nil && len(ind.Params) > 4 {
		return ind.Params[4] != 0
	}
	return a.liqMapStyle() == 1
}

func (a *application) liqMapMaxLabels() int {
	if ind := a.liqMapInd(); ind != nil && len(ind.Params) > 5 {
		return min(max(int(ind.Params[5]), 0), 30)
	}
	return 12
}

func (a *application) liqMapThreshold() float32 {
	if ind := a.liqMapInd(); ind != nil && len(ind.Params) > 6 {
		return float32(min(max(ind.Params[6], 0), 80) / 100)
	}
	return 0.15
}

// extractLiqBands finds prominent non-overlapping active liquidation pools
// (shorts above price, longs below price) from the latest column.
func extractLiqBands(m deriv.Map, price float64, limit int) []liqBandLabel {
	cols, bins := len(m.Times), m.Bins
	if cols == 0 || bins <= 0 || price <= 0 || limit <= 0 {
		return nil
	}
	off := (cols - 1) * bins
	pooled := make([]float64, bins)
	longBin := make([]bool, bins)
	maxPool := 0.0
	for b := range bins {
		p := m.Range.Price(b, bins)
		arr := m.Short
		isLong := p < price
		if isLong {
			arr = m.Long
		}
		var sum float64
		for i := max(0, b-2); i <= min(bins-1, b+2); i++ {
			sum += float64(arr[off+i])
		}
		pooled[b] = sum
		longBin[b] = isLong
		maxPool = max(maxPool, sum)
	}
	if maxPool <= 0 {
		return nil
	}
	type cand struct {
		b   int
		val float64
		raw float64
	}
	var cands []cand
	for b := range bins {
		v := pooled[b]
		if v <= 0 {
			continue
		}
		arr := m.Short
		if longBin[b] {
			arr = m.Long
		}
		raw := float64(arr[off+b])
		if raw <= 0 {
			continue
		}
		isPeak := true
		for d := -2; d <= 2; d++ {
			if nb := b + d; nb >= 0 && nb < bins && pooled[nb] > v {
				isPeak = false
				break
			}
		}
		if isPeak {
			cands = append(cands, cand{b, v, raw})
		}
	}
	slices.SortFunc(cands, func(x, y cand) int {
		if x.val != y.val {
			if x.val > y.val {
				return -1
			}
			return 1
		}
		if x.raw != y.raw {
			if x.raw > y.raw {
				return -1
			}
			return 1
		}
		return 0
	})
	var out []liqBandLabel
	for _, c := range cands {
		tooClose := false
		for _, prev := range out {
			if math.Abs(float64(c.b-m.Range.Bin(prev.Price, bins))) < 5 {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		out = append(out, liqBandLabel{
			Price:    m.Range.Price(c.b, bins),
			Notional: c.val,
			Long:     longBin[c.b],
			Level:    float32(min(1, c.val/maxPool)),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// drawLiqOverlays paints CoinGlass-style inline level tags, max short/long
// liquidation lines with right-axis price pills, and major swept pool tags.
func (a *application) drawLiqOverlays(p *ui.Painter, plot ui.Rect, bars []market.Bar, x func(int) float32, sp float32, y func(float64) float32, k palette) {
	if a.liqMapStyle() != 1 || !a.liqMapShowLabels() {
		return
	}
	s := a.lmap
	if s == nil || s.sym != a.symbol || s.gen != a.gen || s.win != a.liqMapWin() || s.m.Scale <= 0 || len(bars) == 0 {
		return
	}
	last := bars[len(bars)-1].C
	if last <= 0 {
		return
	}
	maxLabels := a.liqMapMaxLabels()
	cl := s.clusters(last)
	pillBg := mygostyle.Hex("#0b0e14").Alpha(0.84)
	px := 1 / p.Scale()
	mid := func(v float32) float32 { return (float32(math.Floor(float64(v*p.Scale()))) + 0.5) / p.Scale() }
	drawTag := func(rx, yy float32, sp ui.Span, al align) {
		w, h := paintTextSize(p, 0, sp)
		tx := rx
		switch al {
		case alignCenter:
			tx = rx - w/2
		case alignEnd:
			tx = rx - w
		}
		p.Fill(ui.Rect{X: tx - 4, Y: yy - h/2 - 1.5, W: w + 8, H: h + 3}, pillBg, 2.5)
		label(p, tx, yy, sp, alignStart)
	}
	drawMaxLine := func(c *deriv.Cluster, col mygostyle.Color, title string) {
		if c == nil || c.Notional <= 0 {
			return
		}
		yy := y(c.Price)
		if yy < plot.Y+2 || yy > plot.Y+plot.H-2 {
			return
		}
		my := mid(yy)
		dash(p, plot.X, my, plot.X+plot.W, my, px, col.Alpha(0.85), "")
		badge := span(title+" - $"+formatVolume(c.Notional), 10.5, col, 600)
		drawTag(plot.X+8, yy, badge, alignStart)
		priceSp := span(a.commaPrice(a.symbol, c.Price), 10.5, mygostyle.Hex("#090b10"), 700)
		pw, ph := paintTextSize(p, 0, priceSp)
		pillRect := ui.Rect{X: plot.X + plot.W - pw - 10, Y: yy - ph/2 - 2, W: pw + 10, H: ph + 4}
		p.Fill(pillRect, col, 3)
		label(p, pillRect.X+5, yy, priceSp, alignStart)
	}
	var placed []float32
	tryPlace := func(yy, minGap float32) bool {
		for _, prev := range placed {
			if abs32(yy-prev) < minGap {
				return false
			}
		}
		placed = append(placed, yy)
		return true
	}
	// Reserve vertical space for max short / max long pills first.
	if cl.Above != nil {
		if yy := y(cl.Above.Price); yy >= plot.Y+6 && yy <= plot.Y+plot.H-6 {
			placed = append(placed, yy)
		}
	}
	if cl.Below != nil {
		if yy := y(cl.Below.Price); yy >= plot.Y+6 && yy <= plot.Y+plot.H-6 {
			placed = append(placed, yy)
		}
	}
	// Draw active right-gutter level tags.
	if plot.W > liqLabelGutter*1.8 && maxLabels > 0 {
		bands := extractLiqBands(s.m.latest, last, maxLabels)
		gutterX := plot.X + plot.W - liqLabelGutter + 6
		for _, b := range bands {
			yy := y(b.Price)
			if yy < plot.Y+8 || yy > plot.Y+plot.H-8 {
				continue
			}
			isMaxShort := cl.Above != nil && math.Abs(b.Price-cl.Above.Price) <= (s.m.Range.Max-s.m.Range.Min)/float64(max(s.m.Bins, 1))*1.5
			isMaxLong := cl.Below != nil && math.Abs(b.Price-cl.Below.Price) <= (s.m.Range.Max-s.m.Range.Min)/float64(max(s.m.Bins, 1))*1.5
			if isMaxShort || isMaxLong {
				continue
			}
			if !tryPlace(yy, 15.5) {
				continue
			}
			txt := a.commaPrice(a.symbol, b.Price) + " - $" + formatVolume(b.Notional)
			sp := span(txt, 10.5, coinglassTextColor(b.Level), 600)
			tw, _ := paintTextSize(p, 0, sp)
			tx := min(gutterX, plot.X+plot.W-tw-6)
			drawTag(tx, yy, sp, alignStart)
		}
	}
	// Draw major recently-swept pools right where price wiped them out.
	ivMs := max(a.intervalMs(), 1)
	at := func(t int64) float32 {
		i := sort.Search(len(bars), func(i int) bool { return bars[i].T > t }) - 1
		if i < 0 {
			return float32(math.Inf(-1))
		}
		return x(i) + (float32(t-bars[i].T)/float32(ivMs)-0.5)*sp
	}
	mapRight := plot.X + plot.W
	if plot.W > liqLabelGutter*2 {
		mapRight -= liqLabelGutter
	}
	period := liqMapWindows[s.win].periodMs
	for _, sw := range s.m.swept {
		sx := at(sw.EndTime+period) + 6
		yy := y(sw.Price)
		if sx < plot.X+24 || sx > mapRight-80 || yy < plot.Y+10 || yy > plot.Y+plot.H-10 {
			continue
		}
		if !tryPlace(yy, 16) {
			continue
		}
		txt := a.commaPrice(a.symbol, sw.Price) + " - $" + formatVolume(sw.Notional)
		drawTag(sx, yy, span(txt, 10.5, coinglassTextColor(sw.Level), 600), alignStart)
	}
	drawMaxLine(cl.Above, cgMaxShortCol, lang.T("Max short liquidation"))
	drawMaxLine(cl.Below, cgMaxLongCol, lang.T("Max long liquidation"))
}

// drawLiqProfile shows the latest estimated distribution along the price axis.
func (a *application) drawLiqProfile(p *ui.Painter, plot ui.Rect, y func(float64) float32, k palette) {
	s := a.lmap
	if s == nil || s.sym != a.symbol || s.gen != a.gen || s.win != a.liqMapWin() {
		return
	}
	for _, ind := range a.indicators {
		if ind.Kind != "liqmap" || !a.indShown(&ind) {
			continue
		}
		if len(ind.Params) < 2 || ind.Params[1] == 0 {
			return
		}
		break
	}
	m := s.m.latest
	if m.Bins <= 0 || len(m.Long) != m.Bins || len(m.Short) != m.Bins || a.liqMapWin() < 0 {
		return
	}
	peak := float32(0)
	for i, long := range m.Long {
		peak = max(peak, long+m.Short[i])
	}
	if peak <= 0 {
		return
	}
	width := min(104, plot.W*0.18)
	step := (m.Range.Max - m.Range.Min) / float64(m.Bins)
	for i, long := range m.Long {
		short := m.Short[i]
		if long+short == 0 {
			continue
		}
		y0 := y(m.Range.Min + float64(i+1)*step)
		y1 := y(m.Range.Min + float64(i)*step)
		if y1 < plot.Y || y0 > plot.Y+plot.H {
			continue
		}
		l, r := width*long/peak, width*short/peak
		x := plot.X + plot.W
		if l > 0 {
			p.Fill(ui.Rect{X: x - l, Y: y0, W: l, H: max(1, y1-y0)}, k.down.Alpha(0.70), 0)
		}
		if r > 0 {
			p.Fill(ui.Rect{X: x - l - r, Y: y0, W: r, H: max(1, y1-y0)}, k.up.Alpha(0.70), 0)
		}
	}
}
