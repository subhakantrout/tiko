package pine

import (
	"math"
	"testing"
	"time"

	"candle/market"
)

func TestLookaheadIncrementalTick(t *testing.T) {
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	makeBars := func(closes ...float64) []market.Bar {
		out := make([]market.Bar, len(closes))
		for i, c := range closes {
			out[i] = market.Bar{T: base + int64(i)*300_000, O: c, H: c + 1, L: c - 1, C: c, V: 10}
		}
		return out
	}
	env := Env{Ticker: "BTCUSDT", Period: "5", IntervalMs: 300_000, Tick: 0.01, Loc: time.UTC}

	t.Run("prior-bar function stays incremental", func(t *testing.T) {
		src := `//@version=6
indicator("HTF Prior")
f() =>
    [close[1], ta.sma(close, 2)[1]]
[c1, s1] = request.security(syminfo.tickerid, "15", f(), lookahead = barmerge.lookahead_on)
plot(c1)
plot(s1)
`
		sc, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		bars := makeBars(10, 11, 12, 13, 14, 15, 16, 17)
		m := sc.Run(nil, bars, nil, 0, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		bars2 := append([]market.Bar(nil), bars...)
		bars2[len(bars2)-1].C = 99
		bars2[len(bars2)-1].H = 100
		m = sc.Run(m, bars2, nil, len(bars2)-1, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		if m.lastFrom != len(bars2)-1 {
			t.Fatalf("expected incremental lastFrom=%d, got %d", len(bars2)-1, m.lastFrom)
		}
		fresh := sc.Run(nil, bars2, nil, 0, env)
		for p := range fresh.Plots {
			for i := range fresh.Plots[p] {
				a, b := m.Plots[p][i], fresh.Plots[p][i]
				if !(math.IsNaN(a) && math.IsNaN(b)) && a != b {
					t.Fatalf("plot %d bar %d mismatch: got %v want %v", p, i, a, b)
				}
			}
		}
	})

	t.Run("developing lookahead repaints when bucket output changes", func(t *testing.T) {
		src := `//@version=6
indicator("HTF Live")
f() =>
    close > 20 ? 1.0 : 0.0
v = request.security(syminfo.tickerid, "15", f(), lookahead = barmerge.lookahead_on)
plot(v)
`
		sc, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		bars := makeBars(10, 11, 12, 13, 14, 15, 16, 17)
		m := sc.Run(nil, bars, nil, 0, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}

		// Tick that does NOT flip close > 20 stays incremental.
		barsSame := append([]market.Bar(nil), bars...)
		barsSame[len(barsSame)-1].C = 18
		m = sc.Run(m, barsSame, nil, len(barsSame)-1, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		if m.lastFrom != len(barsSame)-1 {
			t.Fatalf("unchanged lookahead bucket replayed from %d, want %d", m.lastFrom, len(barsSame)-1)
		}

		// Tick that DOES flip close > 20 falls back to full recompute so earlier bars match.
		barsFlip := append([]market.Bar(nil), barsSame...)
		barsFlip[len(barsFlip)-1].C = 25
		m = sc.Run(m, barsFlip, nil, len(barsFlip)-1, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		if m.lastFrom != 0 {
			t.Fatalf("changed lookahead bucket ran from %d, want 0", m.lastFrom)
		}
		fresh := sc.Run(nil, barsFlip, nil, 0, env)
		for i := range fresh.Plots[0] {
			if m.Plots[0][i] != fresh.Plots[0][i] {
				t.Fatalf("bar %d mismatch: got %v want %v", i, m.Plots[0][i], fresh.Plots[0][i])
			}
		}
	})
}

func TestV6CompatAndMapIndex(t *testing.T) {
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	bars := make([]market.Bar, 20)
	for i := range bars {
		c := 100.0 + float64(i)
		bars[i] = market.Bar{T: base + int64(i)*3600_000, O: c, H: c + 1, L: c - 1, C: c, V: 100}
	}
	env := Env{Ticker: "BTCUSDT", Period: "60", IntervalMs: 3600_000, Tick: 0.01, Loc: time.UTC}

	t.Run("v6 builtins, ternary tuple, string history, security string tuple", func(t *testing.T) {
		src := `//@version=6
indicator("V6Check")
s = bar_index % 2 == 0 ? "even" : "odd"
changed = s != s[1] ? 1.0 : 0.0
pair(flag) => flag ? [high, low] : [float(na), float(na)]
[ph, pl] = pair(bar_index > 0)
mret() => [close, bar_index % 2 == 0 ? "E" : "O"]
[sc, sl] = request.security(syminfo.tickerid, "240", mret(), lookahead = barmerge.lookahead_off)
arr = array.from(false, true)
ok = (na(s) ? 0 : 1) + (na(bid) and na(ask) ? 1 : 0) + (na(chart.left_visible_bar_time) ? 1 : 0) + (array.some(arr) ? 1 : 0) + (array.every(arr) ? 1 : 0) + (string(na) == "" ? 1 : 0) + (not na(time_tradingday) ? 1 : 0) + (sl == "E" or sl == "O" ? 1 : 0)
plot(ok)
plot(changed)
plot(ph)
plot(sc)
`
		sc, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		m := sc.Run(nil, bars, nil, 0, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		if got := m.Plots[0][10]; got != 7 {
			t.Fatalf("ok plot = %v, want 7", got)
		}
		if got := m.Plots[1][1]; got != 1 {
			t.Fatalf("string history change bar 1 = %v, want 1", got)
		}
	})

	t.Run("large map O(1) index matches put/get/remove/clear/rollback", func(t *testing.T) {
		src := `//@version=6
indicator("MapIdx")
var m = map.new<float, float>()
if barstate.isfirst
    for i = 0 to 40
        map.put(m, float(i), float(i * 10))
    map.put(m, -0.0, 99.0)
    map.put(m, float(na), 77.0)
    map.remove(m, 5.0)
else
    map.put(m, 0.0, map.get(m, 0.0) + 1.0)
v = nz(map.get(m, 0.0)) + nz(map.get(m, 40.0)) + (map.contains(m, 5.0) ? 1000 : 0) + nz(map.get(m, float(na)))
plot(v)
`
		sc, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		m := sc.Run(nil, bars, nil, 0, env)
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		// bar 0: 99 + 400 + 0 + 77 = 576; bar 19: 118 + 400 + 0 + 77 = 595
		if got := m.Plots[0][0]; got != 576 {
			t.Fatalf("bar 0 = %v, want 576", got)
		}
		if got := m.Plots[0][19]; got != 595 {
			t.Fatalf("bar 19 = %v, want 595", got)
		}
		// Tick rollback twice must produce identical bar 19 value (no stale mapIdx).
		bars2 := append([]market.Bar(nil), bars...)
		bars2[19].C = 555
		m = sc.Run(m, bars2, nil, 19, env)
		m = sc.Run(m, bars2, nil, 19, env)
		if got := m.Plots[0][19]; got != 595 {
			t.Fatalf("after 2 ticks bar 19 = %v, want 595", got)
		}
	})
}
