package market

// PriceAdjustment selects how daily and longer stock prices reflect splits and dividends.
type PriceAdjustment string

const (
	AdjustmentForward  PriceAdjustment = ""
	AdjustmentBackward PriceAdjustment = "hfq"
	AdjustmentNone     PriceAdjustment = "raw"
)

func (a PriceAdjustment) Normalized() PriceAdjustment {
	switch a {
	case AdjustmentBackward, AdjustmentNone:
		return a
	}
	return AdjustmentForward
}

// Label returns a translation key for the adjustment picker.
func (a PriceAdjustment) Label() string {
	switch a.Normalized() {
	case AdjustmentBackward:
		return "Backward adjusted"
	case AdjustmentNone:
		return "Unadjusted"
	}
	return "Forward adjusted"
}

// EffectiveAdjustment reports the mode supported by the selected feed and interval.
func (e Eastmoney) EffectiveAdjustment(sym string, interval Interval) PriceAdjustment {
	in, _ := InstrumentOf(sym)
	if interval.Intraday() || in.Index || e.AShareSource.Normalized() == AShareTDX && IsAShare(sym) {
		return AdjustmentNone
	}
	return e.Adjustment.Normalized()
}
