package pine

import (
	"math"
	"testing"
	"time"

	"candle/market"
)

func TestArraySortIndices(t *testing.T) {
	src := `//@version=6
indicator("sort_indices")
a = array.from(30.0, 10.0, na, 20.0)
asc = array.sort_indices(a, order.ascending)
desc = array.sort_indices(a, order.descending)
s = array.from("b", "c", "a")
sasc = array.sort_indices(s)
plot(asc.get(0))
plot(asc.get(1))
plot(asc.get(2))
plot(asc.get(3))
plot(desc.get(0))
plot(desc.get(3))
plot(sasc.get(0))
plot(sasc.get(2))
`
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	bars := []market.Bar{{T: 0, O: 1, H: 1, L: 1, C: 1, V: 1}}
	m := s.Run(nil, bars, nil, 0, Env{Tick: 0.01, IntervalMs: 60_000, Loc: time.UTC})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	want := []float64{1, 3, 0, 2, 0, 2, 2, 1}
	for i, w := range want {
		if got := m.Plots[i][0]; got != w {
			t.Errorf("plot %d = %v, want %v", i, got, w)
		}
	}
}

func TestSyminfoPrefixRootAndAlertFreqInput(t *testing.T) {
	src := `//@version=6
indicator("meta")
mode = input.string(alert.freq_once_per_bar_close, "Mode", options = [alert.freq_once_per_bar, alert.freq_once_per_bar_close])
if syminfo.prefix == "NSE" and syminfo.root == "RELIANCE"
    alert("hit", mode)
lb = label.new(bar_index, close, "hi", text_halign = text.align_left)
plot(bar_index)
`
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	bars := []market.Bar{{T: 0, O: 10, H: 10, L: 10, C: 10, V: 1}}
	m := s.Run(nil, bars, nil, 0, Env{Tick: 0.01, Ticker: "NSE:RELIANCE", IntervalMs: 60_000, Loc: time.UTC})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	if len(m.AlertCalls) != 1 || !m.AlertCalls[0].CloseOnly || m.AlertCalls[0].Message != "hit" {
		t.Fatalf("unexpected alert calls: %+v", m.AlertCalls)
	}
	if len(m.Labels()) != 1 {
		t.Fatalf("expected 1 label, got %d", len(m.Labels()))
	}
}

func TestMixedStringTuple(t *testing.T) {
	src := `//@version=6
indicator("mixed_tuple")
f() =>
    float p = close * 2
    string tag = close >= open ? "UP" : "DN"
    [p, tag]
[val, lbl] = f()
plot(val)
plot(lbl == "UP" ? 1 : 0)
`
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	bars := []market.Bar{
		{T: 0, O: 10, H: 12, L: 9, C: 11, V: 1},
		{T: 60_000, O: 11, H: 12, L: 8, C: 9, V: 1},
	}
	m := s.Run(nil, bars, nil, 0, Env{Tick: 0.01, IntervalMs: 60_000, Loc: time.UTC})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	if m.Plots[0][0] != 22 || m.Plots[1][0] != 1 || m.Plots[0][1] != 18 || m.Plots[1][1] != 0 {
		t.Fatalf("unexpected plots: %v", m.Plots)
	}
}

func TestNestedSecurityOuterConst(t *testing.T) {
	src := `//@version=6
indicator("nested_sec")
int look = 2
inner(int n) => ta.sma(close, n)
outer() => request.security(syminfo.tickerid, "60", inner(look))
x = request.security(syminfo.tickerid, "15", outer())
plot(x)
`
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	bars := make([]market.Bar, 20)
	for i := range bars {
		p := float64(100 + i)
		bars[i] = market.Bar{T: int64(i) * 300_000, O: p, H: p, L: p, C: p, V: 1}
	}
	sec := func(sym, tf string) ([]market.Bar, error) { return bars, nil }
	m := s.Run(nil, bars, nil, 0, Env{Tick: 0.01, Ticker: "BTCUSDT", IntervalMs: 300_000, Period: "5", Loc: time.UTC, Security: sec})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	if math.IsNaN(m.Plots[0][len(bars)-1]) {
		t.Fatalf("expected valid nested security plot value, got NaN")
	}
}

func TestChartTypeFlagsAndMethodAsFunction(t *testing.T) {
	src := `//@version=6
indicator("chart_and_method")
type BoxVal
    float v
method double(BoxVal b) => b.v * 2
bv = BoxVal.new(close)
plot(double(bv))
plot(chart.is_standard ? 1 : 0)
plot(chart.is_heikinashi ? 1 : 0)
`
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	bars := []market.Bar{{T: 0, O: 10, H: 12, L: 9, C: 11, V: 1}}
	m := s.Run(nil, bars, nil, 0, Env{Tick: 0.01, ChartType: "heikin", IntervalMs: 60_000, Loc: time.UTC})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	if m.Plots[0][0] != 22 || m.Plots[1][0] != 0 || m.Plots[2][0] != 1 {
		t.Fatalf("unexpected plots: %v", m.Plots)
	}
}
