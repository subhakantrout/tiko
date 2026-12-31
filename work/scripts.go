package main

import (
	"cmp"
	"embed"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
	"time"

	"candle/market"
	"candle/pine"
)

// The indicators written in Pine Script that Tiko ships, after
// TradingView's own scripts: run by the same interpreter as the user's.

//go:embed indicators/*.pine
var shipped embed.FS

// shippedScripts are the scripts' files, the sections of the list they go
// in, and more words the search finds them by, in the order they list.
var shippedScripts = []struct{ file, category, alias string }{
	{"wma", "Moving averages", "Weighted moving average WMA"},
	{"hma", "Moving averages", "Hull moving average HMA"},
	{"vwma", "Moving averages", "Volume weighted moving average VWMA"},
	{"vwap", "Volume", "Volume Weighted Average Price VWAP"},
	{"kc", "Channels", "Keltner Channels KC"},
	{"donchian", "Channels", "Donchian Channels Turtle"},
	{"ichimoku", "Trend", "Ichimoku Cloud"},
	{"sar", "Trend", "Parabolic SAR"},
	{"supertrend", "Trend", "SuperTrend"},
	{"vstop", "Trend", "Volatility Stop VStop ATR Trailing"},
	{"dmi", "Trend", "ADX Directional Movement Index DMI"},
	{"aroon", "Trend", "Aroon"},
	{"pivots", "Trend", "Pivots High Low HL"},
	{"trendlines", "Trend", "Trendlines Auto Trendline Fractals"},
	{"stochrsi", "Oscillators", "Stochastic RSI Stoch RSI"},
	{"cci", "Oscillators", "Commodity Channel Index CCI"},
	{"wr", "Oscillators", "Williams %R WR"},
	{"roc", "Oscillators", "Rate of Change ROC"},
	{"trix", "Oscillators", "TRIX Triple EMA"},
	{"bias", "Oscillators", "BIAS"},
	{"atr", "Volatility", "Average True Range ATR"},
	{"obv", "Volume", "On Balance Volume OBV"},
	{"mfi", "Volume", "Money Flow Index MFI"},
	{"cmf", "Volume", "Chaikin Money Flow CMF"},
	{"strat_ma_cross", "Strategies", "EMA Cross Strategy Backtest"},
	{"strat_supertrend", "Strategies", "SuperTrend Strategy Backtest"},
	{"strat_trend", "Strategies", "Trend Following EMA ATR Strategy Backtest"},
	{"smc", "Patterns", "Smart Money Concepts Market Structure BOS CHoCH FVG Order Block"},
	{"patterns", "Patterns", "Candlestick Patterns Engulfing Hammer Doji Morning Star Evening Star"},
	{"chan", "Patterns", "Chan Theory Fractals Stroke Segment Hub Pivot Buy Sell"},
	{"linreg", "Channels", "Linear Regression Channel R2 Pearson"},
	{"rsi_div", "Oscillators", "RSI Divergence Bullish Bearish Hidden"},
	{"vegas", "Channels", "Vegas Tunnel EMA144 169 576 676"},
}

func init() {
	for _, sh := range shippedScripts {
		src, err := shipped.ReadFile(path.Join("indicators", sh.file+".pine"))
		if err != nil {
			panic(err)
		}
		s, err := pine.CompileLazy(string(src))
		if err != nil {
			panic(fmt.Sprintf("%s.pine: %v", sh.file, err))
		}
		indKinds = append(indKinds, scriptKind(sh.file, s, sh.category, sh.alias))
	}
}

// sourceNames are pine.Sources as the settings name them.
var sourceNames = map[string]string{"close": "Close", "open": "Open", "high": "High", "low": "Low",
	"hl2": "(H+L)/2", "hlc3": "(H+L+C)/3", "ohlc4": "(O+H+L+C)/4", "hlcc4": "(H+L+C+C)/4", "volume": "Volume"}

func pineSources() []option {
	out := make([]option, len(pine.Sources))
	for i, s := range pine.Sources {
		out[i] = option{strconv.Itoa(i), sourceNames[s]}
	}
	return out
}

// scriptKind is the kind of indicator s works out.
func scriptKind(key string, s *pine.Script, category, alias string) indKind {
	k := indKind{key: key, short: cmp.Or(s.Short, s.Title), name: s.Title, alias: alias, pane: !s.Overlay,
		category: category, script: s, decimals: -1}
	switch {
	case s.Format == "volume":
		k.decimals = -2
	case s.Precision >= 0:
		k.decimals = s.Precision
	case !s.Overlay && s.Format != "price":
		k.decimals = -3 // as many as the values need
	}
	for _, in := range s.Inputs {
		pd := paramDef{name: in.Title, def: in.Def, lo: -1e9, hi: 1e9, step: 1, whole: in.Kind == "int" || in.Kind == "integer", tip: in.Tooltip, quiet: in.Quiet, group: in.Group, inline: in.Inline}
		if !math.IsNaN(in.Def) { // a default past the bounds stays the default
			pd.lo, pd.hi = min(pd.lo, in.Def), max(pd.hi, in.Def)
		}
		if !math.IsNaN(in.Min) {
			pd.lo = in.Min
		}
		if !math.IsNaN(in.Max) {
			pd.hi = in.Max
		}
		switch in.Kind {
		case "float":
			pd.step = 0.1
		case "bool":
			pd.kind = paramBool
		case "source":
			pd.kind, pd.opts = paramChoice, pineSources()
		case "string":
			pd.kind = paramFixed
			if len(in.Options) > 0 {
				pd.kind = paramChoice
				for i, o := range in.Options {
					pd.opts = append(pd.opts, option{strconv.Itoa(i), o})
				}
			}
		case "timeframe":
			pd.kind = paramChoice
			for i, o := range in.Options {
				pd.opts = append(pd.opts, option{strconv.Itoa(i), tfOptionLabel(o)})
			}
		case "color":
			pd.kind = paramColor
		}
		if !math.IsNaN(in.Step) && in.Step > 0 {
			pd.step = in.Step
		}
		if len(in.NumOptions) > 0 {
			pd.kind = paramNumChoice
			for _, o := range in.NumOptions {
				t := strconv.FormatFloat(o, 'f', -1, 64)
				pd.opts = append(pd.opts, option{t, t})
			}
		}
		k.params = append(k.params, pd)
	}
	for _, p := range s.Plots {
		pd := plotDef{name: p.Title, style: plotLine, width: max(p.Width, 1), hidden: p.Hidden, dynamic: p.Dynamic}
		if !p.Dynamic {
			pd.color = packedHex(p.Color)
		}
		k.plots = append(k.plots, pd)
	}
	return k
}

// packedHex is a packed color as #rrggbbaa, "" for none.
func packedHex(c uint32) string {
	if c == 0 {
		return ""
	}
	return fmt.Sprintf("#%08x", c)
}

func packedColor(v float64) (ui8 [4]uint8, ok bool) {
	r, g, b, a, ok := pine.Unpack(v)
	return [4]uint8{r, g, b, a}, ok
}

var chicago, newYork = loadLoc("America/Chicago"), loadLoc("America/New_York")

func loadLoc(name string) *time.Location {
	if l, err := time.LoadLocation(name); err == nil {
		return l
	}
	return time.UTC
}

func (a *application) pineEnv() (pine.Env, string) {
	ms := a.intervalMs()
	n := len(a.bars)
	closed := n > 0 && ms > 0 && time.Now().UnixMilli()+a.clock >= a.bars[n-1].T+ms
	env, key := a.indEnvFor(a.symbol, ms, closed)
	if a.replay.active {
		env.Security = a.replaySecurity
		key += fmt.Sprint(" replay ", a.replayMoment())
	}
	return env, key
}

// indEnvFor is what a script knows of sym's chart, and a key that changes
// with it: the exchange's clock and its trading days, as on TradingView,
// which starts a pair's day at midnight UTC, and the chart's colors.
func (a *application) indEnvFor(sym string, ms int64, closed bool) (pine.Env, string) {
	bg := a.set.Chart.Background.or(a.pal.bg)
	fg := onColor(bg)
	ct := "standard"
	if a.set.Chart.Type == "heikin" || a.set.Chart.Type == "renko" {
		ct = a.set.Chart.Type
	}
	env := pine.Env{Tick: a.tick(sym), Ticker: sym, IntervalMs: ms, Period: tvPeriod(ms), Loc: time.UTC,
		ChartBG: pine.Pack(bg.R, bg.G, bg.B, bg.A), ChartFG: pine.Pack(fg.R, fg.G, fg.B, fg.A), ChartType: ct,
		DayOf: midnights(time.UTC), LastClosed: closed, Security: a.securityBars}
	if in, ok := market.InstrumentOf(sym); ok {
		env.DayOf, env.Loc = in.SessionStart, newYork
		switch {
		case in.Loc != nil:
			env.Loc = in.Loc
		case in.Future:
			env.Loc = chicago
		}
	}
	return env, fmt.Sprint(sym, ms, env.Tick, closed, uint32(env.ChartBG), uint32(env.ChartFG), a.secRev)
}

// tvPeriod is a bar size as TradingView's timeframe.period has it.
func tvPeriod(ms int64) string {
	switch {
	case ms >= 30*86_400_000:
		return "M"
	case ms >= 7*86_400_000:
		return "W"
	case ms >= 86_400_000:
		return "D"
	case ms < 60_000:
		return strconv.FormatInt(ms/1000, 10) + "S"
	}
	return strconv.FormatInt(ms/60_000, 10)
}

// isScriptKey reports whether key is a script of the user's.
func isScriptKey(key string) bool { return strings.HasPrefix(key, "pine:") }

func tfOptionLabel(tf string) string {
	switch tf {
	case "":
		return "Chart"
	case "D", "W", "M":
		return "1" + tf
	}
	if mins, err := strconv.Atoi(tf); err == nil && mins > 0 {
		if mins%60 == 0 {
			return strconv.Itoa(mins/60) + "h"
		}
		return tf + "m"
	}
	return tf
}
