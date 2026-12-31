package main

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"strings"

	"candle/market"
)

// paperSymbolSpec describes asset-class-specific sizing, tick/pip metrics, and
// display units for the chart symbol currently being paper traded.
type paperSymbolSpec struct {
	Badge        string    // e.g. "MT5 METAL", "FOREX", "FUTURES", "PERP", "CRYPTO", "STOCK", "INDEX"
	Unit         string    // short order unit: "lot", "ct", "sh", "BTC", "unit"
	UnitPlural   string    // e.g. "lots", "contracts", "shares", "BTC"
	BaseUnit     string    // underlying quantity name: "oz", "bbl", "EUR", "pt", "BTC", "sh"
	ContractSize float64   // base units per 1 order unit (e.g. 100 oz/lot for GOLD, 100000 EUR/lot for FX)
	MinQty       float64   // smallest recommended order unit
	StepQty      float64   // unit increment
	TickLabel    string    // "Pip" or "Tick"
	TickSize     float64   // pip/tick size in price terms
	Quote        string    // profit currency, e.g. "USD", "INR", "USDT"
	SpreadPts    int       // live MT5 spread in points when known (0 otherwise)
	Point        float64   // broker point size for MT5 spread conversion
	Presets      []float64 // quick fixed-unit buttons tailored to this symbol
	RecLeverage  float64   // hint only (user still chooses 1x–100x freely)
}

var cmeMultipliers = map[string]struct {
	mult float64
	unit string
}{
	"GC":  {100, "oz"},
	"MGC": {10, "oz"},
	"SI":  {5000, "oz"},
	"CL":  {1000, "bbl"},
	"MCL": {100, "bbl"},
	"NG":  {10000, "MMBtu"},
	"HG":  {25000, "lb"},
	"ES":  {50, "pt"},
	"MES": {5, "pt"},
	"NQ":  {20, "pt"},
	"MNQ": {2, "pt"},
	"YM":  {5, "pt"},
	"MYM": {0.5, "pt"},
	"RTY": {50, "pt"},
	"M2K": {5, "pt"},
}

func (a *application) paperSpecOf(sym string) paperSymbolSpec {
	base, quote := a.names(sym)
	price := 0.0
	if sym == a.symbol {
		price, _ = a.livePrice()
	}
	if price <= 0 {
		if q, ok := a.quotes[sym]; ok {
			price = q.Last
		}
	}
	spec := paperSymbolSpec{
		Badge:        "CRYPTO",
		Unit:         cmp.Or(base, "unit"),
		UnitPlural:   cmp.Or(base, "units"),
		BaseUnit:     cmp.Or(base, "unit"),
		ContractSize: 1,
		MinQty:       0.001,
		StepQty:      0.001,
		TickLabel:    "Tick",
		Quote:        cmp.Or(quote, "USD"),
		RecLeverage:  5,
	}
	if in, ok := a.infos[sym]; ok && in.Tick > 0 {
		spec.TickSize = in.Tick
	}
	if in, ok := market.InstrumentOf(sym); ok && in.Tick > 0 && spec.TickSize <= 0 {
		spec.TickSize = in.Tick
	}

	switch {
	case market.IsMT5(sym):
		ms, hasMS := market.MT5SpecOf(sym)
		upper := strings.ToUpper(base)
		pathU := strings.ToUpper(ms.Path)
		spec.Badge = "MT5 CFD"
		spec.Unit, spec.UnitPlural = "lot", "lots"
		spec.MinQty, spec.StepQty = 0.01, 0.01
		spec.Presets = []float64{0.01, 0.05, 0.1, 0.5, 1}
		spec.RecLeverage = 20
		if hasMS {
			spec.Quote = cmp.Or(ms.Quote, spec.Quote)
			spec.Point = ms.Point
			spec.SpreadPts = ms.Spread
			if ms.TickSize > 0 {
				spec.TickSize = ms.TickSize
			}
			if ms.ContractSize > 0 {
				spec.ContractSize = ms.ContractSize
			}
			if ms.VolumeMin > 0 {
				spec.MinQty = ms.VolumeMin
			}
			if ms.VolumeStep > 0 {
				spec.StepQty = ms.VolumeStep
			}
		}
		switch {
		case strings.Contains(upper, "GOLD") || strings.Contains(upper, "XAU"):
			spec.Badge = "MT5 METAL"
			spec.BaseUnit = "oz"
			if spec.ContractSize <= 1 {
				spec.ContractSize = 100
			}
		case strings.Contains(upper, "SILVER") || strings.Contains(upper, "XAG"):
			spec.Badge = "MT5 METAL"
			spec.BaseUnit = "oz"
			if spec.ContractSize <= 1 {
				spec.ContractSize = 5000
			}
		case strings.Contains(pathU, "CRYPTO") || strings.HasPrefix(upper, "BTC") || strings.HasPrefix(upper, "ETH") || strings.HasPrefix(upper, "SOL"):
			spec.Badge = "MT5 CRYPTO"
			spec.BaseUnit = "coin"
		case strings.Contains(pathU, "STOCK") || strings.Contains(pathU, "EQUIT") || strings.Contains(pathU, "SHARE"):
			spec.Badge = "MT5 STOCK"
			spec.BaseUnit = "sh"
		case isMT5IndexPath(pathU) || strings.Contains(upper, "US30") || strings.Contains(upper, "US100") || strings.Contains(upper, "US500") || strings.Contains(upper, "GER") || strings.Contains(upper, "UK100"):
			spec.Badge = "MT5 INDEX"
			spec.BaseUnit = "pt"
		case strings.Contains(pathU, "FOREX") || isFXPairCode(upper):
			spec.Badge = "MT5 FOREX"
			spec.TickLabel = "Pip"
			spec.BaseUnit = upper[:min(len(upper), 3)]
			if spec.ContractSize <= 1 {
				spec.ContractSize = 100000
			}
			if strings.Contains(upper, "JPY") {
				spec.TickSize = 0.01
			} else {
				spec.TickSize = 0.0001
			}
		default:
			spec.BaseUnit = "unit"
		}
		if spec.TickSize <= 0 {
			spec.TickSize = 0.01
		}
		spec.Presets = lotPresets(spec.MinQty, spec.StepQty)

	case strings.HasPrefix(sym, "FX:") || market.IsOanda(sym) || market.IsExness(sym):
		upper := strings.ToUpper(base)
		spec.Badge = "FOREX"
		spec.Unit, spec.UnitPlural = "lot", "lots"
		spec.BaseUnit = cmp.Or(upper[:min(len(upper), 3)], "unit")
		spec.ContractSize = 100000
		spec.MinQty, spec.StepQty = 0.01, 0.01
		spec.TickLabel = "Pip"
		if strings.Contains(upper, "JPY") {
			spec.TickSize = 0.01
		} else {
			spec.TickSize = 0.0001
		}
		spec.Presets = []float64{0.01, 0.05, 0.1, 0.5, 1}
		spec.RecLeverage = 50

	case strings.HasPrefix(sym, "CME:"):
		code := strings.TrimPrefix(sym, "CME:")
		spec.Badge = "FUTURES"
		spec.Unit, spec.UnitPlural = "ct", "contracts"
		spec.MinQty, spec.StepQty = 1, 1
		spec.Presets = []float64{1, 2, 5, 10}
		spec.RecLeverage = 10
		if m, ok := cmeMultipliers[code]; ok {
			spec.ContractSize = m.mult
			spec.BaseUnit = m.unit
		} else {
			spec.BaseUnit = "unit"
		}
		if spec.TickSize <= 0 {
			spec.TickSize = 0.01
		}

	case strings.HasPrefix(sym, "TVC:") || strings.HasPrefix(sym, "CBOE:") || sym == "NSE:NIFTY" || sym == "NSE:BANKNIFTY" || sym == "BSE:SENSEX":
		spec.Badge = "INDEX"
		spec.Unit, spec.UnitPlural = "unit", "units"
		spec.BaseUnit = "pt"
		spec.MinQty, spec.StepQty = 1, 1
		spec.Presets = []float64{1, 2, 5, 10}
		spec.RecLeverage = 5
		if spec.TickSize <= 0 {
			spec.TickSize = 0.01
		}

	case market.IsListed(sym):
		spec.Badge = "STOCK"
		spec.Unit, spec.UnitPlural = "sh", "shares"
		spec.BaseUnit = "sh"
		spec.MinQty, spec.StepQty = 1, 1
		spec.Presets = []float64{1, 5, 10, 25, 100}
		spec.RecLeverage = 2
		if spec.TickSize <= 0 {
			spec.TickSize = 0.01
		}

	default:
		if market.IsPerp(sym) {
			spec.Badge = "PERP"
			spec.RecLeverage = 10
		} else {
			spec.Badge = "CRYPTO"
			spec.RecLeverage = 1
		}
		cleanBase := base
		if _, after, ok := strings.Cut(cleanBase, ":"); ok {
			cleanBase = after
		}
		cleanBase = strings.Split(cleanBase, "_")[0]
		spec.Unit = cmp.Or(cleanBase, "coin")
		spec.UnitPlural = spec.Unit
		spec.BaseUnit = spec.Unit
		spec.Presets, spec.MinQty, spec.StepQty = cryptoPresets(price)
		if spec.TickSize <= 0 {
			spec.TickSize = 0.01
		}
	}
	return spec
}

func isMT5IndexPath(pathU string) bool {
	for _, seg := range strings.FieldsFunc(pathU, func(r rune) bool { return r == '\\' || r == '/' || r == ' ' || r == '_' || r == '-' }) {
		if seg == "IND" || seg == "INDEX" || seg == "INDICES" || seg == "INDEXES" {
			return true
		}
	}
	return false
}

func isFXPairCode(s string) bool {
	if len(s) < 6 {
		return false
	}
	s = s[:6]
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	for _, cur := range []string{"USD", "EUR", "GBP", "JPY", "AUD", "NZD", "CAD", "CHF", "SGD", "HKD", "SEK", "NOK", "MXN", "ZAR", "TRY", "PLN", "INR", "CNH", "CNY", "DKK", "HUF", "CZK", "THB"} {
		if strings.HasPrefix(s, cur) || strings.HasSuffix(s, cur) {
			return true
		}
	}
	return false
}

func lotPresets(minLot, step float64) []float64 {
	if minLot <= 0 {
		minLot = 0.01
	}
	if step <= 0 {
		step = minLot
	}
	cand := []float64{0.01, 0.05, 0.1, 0.5, 1}
	if minLot >= 1 {
		cand = []float64{1, 2, 5, 10, 25}
	} else if minLot >= 0.1 {
		cand = []float64{0.1, 0.25, 0.5, 1, 2}
	}
	var out []float64
	for _, v := range cand {
		if v+1e-9 >= minLot {
			out = append(out, roundStep(v, step))
		}
	}
	if len(out) == 0 {
		out = []float64{minLot, minLot * 2, minLot * 5, minLot * 10}
	}
	return out
}

func cryptoPresets(price float64) ([]float64, float64, float64) {
	switch {
	case price >= 20000:
		return []float64{0.01, 0.05, 0.1, 0.25, 0.5}, 0.001, 0.001
	case price >= 1000:
		return []float64{0.1, 0.5, 1, 2, 5}, 0.01, 0.01
	case price >= 20:
		return []float64{1, 5, 10, 25, 50}, 0.1, 0.1
	case price >= 0.5:
		return []float64{10, 50, 100, 500, 1000}, 1, 1
	default:
		return []float64{1000, 5000, 10000, 50000}, 100, 100
	}
}

func roundStep(v, step float64) float64 {
	if step <= 0 {
		return v
	}
	return math.Round(v/step) * step
}

func (s paperSymbolSpec) tickValue() float64 {
	return s.TickSize * s.ContractSize
}

func (s paperSymbolSpec) formatUnits(baseQty float64) string {
	u := baseQty
	if s.ContractSize > 0 {
		u = baseQty / s.ContractSize
	}
	switch {
	case s.StepQty >= 1:
		return fmt.Sprintf("%s %s", strconv.FormatFloat(u, 'f', 0, 64), s.Unit)
	case s.StepQty >= 0.01:
		return fmt.Sprintf("%s %s", strconv.FormatFloat(u, 'f', 2, 64), s.Unit)
	default:
		return fmt.Sprintf("%s %s", strconv.FormatFloat(u, 'f', -1, 64), s.Unit)
	}
}

func (s paperSymbolSpec) contractDesc() string {
	if s.ContractSize == 1 {
		if s.Unit == s.BaseUnit {
			return "1 " + s.Unit
		}
		return "1 " + s.Unit + " = 1 " + s.BaseUnit
	}
	return fmt.Sprintf("1 %s = %s %s", s.Unit, commas(strconv.FormatFloat(s.ContractSize, 'f', -1, 64)), s.BaseUnit)
}

func (s paperSymbolSpec) spreadText() string {
	if s.SpreadPts <= 0 {
		return "0.04% fee"
	}
	if s.Point > 0 {
		raw := float64(s.SpreadPts) * s.Point
		return fmt.Sprintf("%d pts (%s)", s.SpreadPts, strconv.FormatFloat(raw, 'f', -1, 64))
	}
	return fmt.Sprintf("%d pts", s.SpreadPts)
}

func (s paperSymbolSpec) tickSummary() string {
	tv := s.tickValue()
	ts := strconv.FormatFloat(s.TickSize, 'f', -1, 64)
	if tv > 0 {
		return fmt.Sprintf("%s (%s/%s)", ts, formatUSD(tv), s.Unit)
	}
	return ts
}
