package main

import (
	"fmt"
	"time"

	"candle/lang"
	"candle/pine"
)

// strategyReport is a strategy's result with what it was worked out from:
// the inputs, and the first and last bars, 0 without any.
type strategyReport struct {
	strategyEntry
	params      []float64
	first, last int64
}

// activeStrategyResult resolves the strategy shown in the report dialog and
// the result for its selected date range, as the dialog shows it.
func (a *application) activeStrategyResult() strategyReport {
	entries := a.strategyEntries()
	if len(entries) == 0 {
		return strategyReport{}
	}
	active := entries[0]
	for _, e := range entries {
		if e.ind.ID == a.stratID {
			active = e
			break
		}
	}
	a.stratID = active.ind.ID
	s := a.series[active.ind.ID]
	out := strategyReport{active, s.params, s.first, s.last.T}
	bars, _ := a.displayBars()
	if from, to, ok := a.strategyRangeBounds(bars); ok {
		if ranged := a.strategyRangedResult(active, from, to); ranged != nil {
			r := &a.stratRange
			out.res, out.params, out.first, out.last = ranged, r.params, r.first, r.last
		}
	}
	if out.res == nil {
		out.res = &pine.StrategyResult{InitialCapital: active.kind.script.Strategy.InitialCapital, Equity: active.kind.script.Strategy.InitialCapital, Cash: active.kind.script.Strategy.InitialCapital}
	}
	return out
}

// exportStrategyExcel writes the current backtest report to a multi-sheet
// .xlsx: summary, round-trip trades, raw signals, the equity curve and the
// inputs it ran with.
func (a *application) exportStrategyExcel() {
	report := a.activeStrategyResult()
	if report.kind == nil {
		a.notify(lang.T("No strategy on this chart yet"), "")
		return
	}
	bars, _ := a.displayBars()
	base, _ := a.names(a.symbol)
	iv, _ := intervalOf(a.interval)
	name := fmt.Sprintf("backtest-%s-%s-%s.xlsx", base, iv.name(), time.Now().Format("20060102-150405"))
	sheets := strategyReportSheets(report.strategyEntry, report.res, len(bars), a.set.Chart.loc())
	data, err := buildXLSX(append(sheets, a.strategyInputsSheet(report)))
	if err != nil {
		a.notify(lang.F("Excel export failed: %s", err), "")
		return
	}
	switch path, err := a.saveXLSX(name, data); {
	case err != nil:
		a.notify(lang.F("Excel export failed: %s", err), "")
	case path != "":
		a.notify(lang.F("Excel exported: %s", path), "")
	}
}

// strategyInputsSheet is what the backtest ran on, then its inputs under a
// header loadStrategyInputs knows, for the sheet saved as a CSV to load too.
func (a *application) strategyInputsSheet(r strategyReport) xlsxSheet {
	day := func(ms int64) string { return time.UnixMilli(ms).In(a.set.Chart.loc()).Format(strategyDateLayout) }
	dates := ""
	if r.last > 0 {
		dates = day(r.first) + " ~ " + day(r.last)
	}
	base, _ := a.names(a.symbol)
	iv, _ := intervalOf(a.interval)
	cfg := r.kind.script.Strategy
	rows := [][]any{
		{lang.T("Backtest")},
		{lang.T("Strategy"), lang.T(r.kind.name)},
		{lang.T("Symbol"), base + a.after(a.symbol)},
		{lang.T("Timeframe"), iv.name()},
		{lang.T("Date range"), dates},
		{lang.T("Initial balance"), cfg.InitialCapital},
		{lang.T("Commission"), strategyCommissionText(cfg)},
		{},
		{lang.T("Parameter"), lang.T("Value")},
	}
	for _, in := range strategyInputs(r.kind, r.params, a.series[r.ind.ID].vm) {
		rows = append(rows, []any{in.name, in.value})
	}
	return xlsxSheet{Name: lang.T("Parameters"), Rows: rows}
}

// strategyReportSheets builds the workbook's sheets from a backtest result,
// with its times in loc.
func strategyReportSheets(e strategyEntry, res *pine.StrategyResult, barCount int, loc *time.Location) []xlsxSheet {
	summary := xlsxSheet{Name: lang.T("Summary"), Rows: [][]any{
		{lang.T("Indicators"), lang.T("Values")},
		{lang.T("Strategies"), lang.T(e.kind.name)},
		{lang.T("Initial balance"), res.InitialCapital},
		{lang.T("Final equity"), res.Equity},
		{lang.T("Net profit"), res.NetProfit},
		{lang.T("Net profit %"), res.NetProfitPct},
		{lang.T("Gross profit"), res.GrossProfit},
		{lang.T("Gross loss"), res.GrossLoss},
		{lang.T("Trades"), res.TotalTrades},
		{lang.T("Winning trades"), res.WinningTrades},
		{lang.T("Losing trades"), res.LosingTrades},
		{lang.T("Win rate %"), res.WinRate},
		{lang.T("Profit factor"), res.ProfitFactor},
		{lang.T("Max drawdown"), res.MaxDrawdown},
		{lang.T("Max drawdown %"), res.MaxDrawdownPct},
		{lang.T("Sharpe ratio"), res.SharpeRatio},
		{lang.T("Avg trade"), res.AvgTrade},
		{lang.T("Avg win"), res.AvgWin},
		{lang.T("Avg loss"), res.AvgLoss},
		{lang.T("Bars"), barCount},
	}}

	trades := xlsxSheet{Name: lang.T("Trades"), Rows: [][]any{
		{lang.T("#"), lang.T("Side"), lang.T("Qty"), lang.T("Entry time"), lang.T("Exit time"), lang.T("Entry"), lang.T("Exit"), lang.T("Fee"), lang.T("PnL"), lang.T("Return %"), lang.T("Cumulative equity"), lang.T("Entry signal"), lang.T("Exit signal")},
	}}
	for _, tr := range res.Trades {
		side := lang.T("Long")
		if tr.Side < 0 {
			side = lang.T("Short")
		}
		trades.Rows = append(trades.Rows, []any{
			tr.ID, side, tr.Qty,
			xlsxTime(tr.EntryTime, loc), xlsxTime(tr.ExitTime, loc),
			tr.Entry, tr.Exit, tr.Fee,
			tr.PnL, tr.ReturnPct, tr.CumEquity,
			tr.EntryID, tr.ExitID,
		})
	}

	signals := xlsxSheet{Name: lang.T("Signal"), Rows: [][]any{
		{lang.T("Bar #"), lang.T("Time"), lang.T("Type"), "ID", lang.T("Side"), lang.T("Price"), lang.T("Qty"), lang.T("Stop loss"), lang.T("Take profit"), lang.T("Note")},
	}}
	for _, s := range res.Signals {
		side := "" // a full close has no side
		if s.Side > 0 {
			side = lang.T("Long")
		} else if s.Side < 0 {
			side = lang.T("Short")
		}
		signals.Rows = append(signals.Rows, []any{
			s.Bar, xlsxTime(s.Time, loc), s.Kind, s.ID,
			side, s.Price, s.Qty, s.SL, s.TP, s.Comment,
		})
	}

	equity := xlsxSheet{Name: lang.T("Equity curve"), Rows: [][]any{
		{lang.T("Bar #"), lang.T("Equity")},
	}}
	for i, v := range res.EquityCurve {
		equity.Rows = append(equity.Rows, []any{res.FirstBar + i, v})
	}

	return []xlsxSheet{summary, trades, signals, equity}
}
