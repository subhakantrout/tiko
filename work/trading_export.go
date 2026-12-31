package main

import (
	"cmp"
	"fmt"
	"sort"
	"time"

	"candle/lang"
	"candle/trading"
)

// exportRealTradingExcel writes the live account's record: raw exchange
// orders, paired closed trades with realized PnL and a performance summary.
func (a *application) exportRealTradingExcel() {
	s := &a.realTrade
	orders := sortRealOrdersForExport(s.History)
	balance, _, pnl := a.realBalance()
	st := computeRealStats(s.Config, s.History, balance, pnl)
	quote := a.realQuote()
	name := fmt.Sprintf("real-trades-%s-%s.xlsx", tradingProfileLabel(s.Config), time.Now().Format("20060102-150405"))
	data, err := buildXLSX(realTradeSheets(orders, st, s.Positions, quote))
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

// realTradeSheets builds the workbook for an exchange account's records.
func realTradeSheets(orders []trading.Order, st realStats, positions []trading.Position, quote string) []xlsxSheet {
	summary := xlsxSheet{Name: lang.T("Summary"), Rows: [][]any{
		{lang.T("Indicators"), lang.T("Values")},
		{lang.T("Initial balance"), st.Initial},
		{lang.T("Equity"), st.Equity},
		{lang.T("Realized PnL"), st.RealizedPnL},
		{lang.T("Unrealized P&L"), st.Unrealized},
		{lang.T("Net P&L"), st.NetPnL},
		{lang.T("Net return %"), st.NetPct},
		{lang.T("Trades"), st.TotalTrades},
		{lang.T("Wins"), st.Wins},
		{lang.T("Losses"), st.Losses},
		{lang.T("Win rate %"), st.WinRate},
		{lang.T("Profit factor"), st.ProfitFactor},
		{lang.T("Max drawdown %"), st.MaxDrawdown},
		{lang.T("Quote currency"), quote},
	}}

	orderRows := [][]any{{lang.T("Order ID"), lang.T("Time"), lang.T("Symbol"), lang.T("Side"), lang.T("Type"), lang.T("Order amount"), lang.T("Filled"), lang.T("Price"), lang.T("Avg price"), lang.T("Status"), lang.T("Position side"), lang.T("Take profit"), lang.T("Stop loss")}}
	for _, o := range orders {
		orderRows = append(orderRows, []any{
			o.ID, trading.OrderTimeText(o.Time), o.Symbol, o.Side, o.Type,
			xlsxNumber(o.Amount), xlsxNumber(o.Filled), xlsxNumber(o.Price), xlsxNumber(o.AvgPrice), o.Status,
			o.PositionSide, xlsxNumber(o.TakeProfit), xlsxNumber(o.StopLoss),
		})
	}
	orderSheet := xlsxSheet{Name: lang.T("Orders"), Rows: orderRows}

	closedRows := [][]any{{lang.T("Order ID"), lang.T("Symbol"), lang.T("Side"), lang.T("Qty"), lang.T("Entry"), lang.T("Exit"), lang.T("PnL"), lang.T("Return %"), lang.T("Exit time")}}
	for _, c := range st.Closed {
		var open, pct any = c.OpenPrice, c.ReturnPct
		if c.OpenPrice == 0 { // opened before the history starts
			open, pct = "", ""
		}
		closedRows = append(closedRows, []any{
			c.OrderID, c.Symbol, c.Side, c.Qty,
			open, c.ClosePrice, c.PnL,
			pct, trading.OrderTimeText(fmt.Sprintf("%d", c.CloseTime)),
		})
	}
	closed := xlsxSheet{Name: lang.T("Closed PnL"), Rows: closedRows}

	posRows := [][]any{{lang.T("Symbol"), lang.T("Side"), lang.T("Qty"), lang.T("Entry"), lang.T("Mark price"), lang.T("Unrealized P&L"), lang.T("Leverage"), lang.T("Position mode")}}
	for _, p := range positions {
		posRows = append(posRows, []any{
			p.Symbol, p.Side, xlsxNumber(p.Amount), xlsxNumber(p.EntryPrice), xlsxNumber(p.MarkPrice),
			xlsxNumber(p.UnrealizedPnL), xlsxNumber(p.Leverage), p.MarginMode,
		})
	}
	posSheet := xlsxSheet{Name: lang.T("Current position"), Rows: posRows}

	return []xlsxSheet{summary, orderSheet, closed, posSheet}
}

// exportPaperTradingExcel writes the simulated (live paper or replay) account
// record: closed trades, working orders, the open position and a summary.
func (a *application) exportPaperTradingExcel(sim *paperAccount, symbol string) {
	price := 0.0
	if len(a.bars) > 0 {
		price = a.bars[len(a.bars)-1].C
	}
	valued := ""
	if !a.replay.active {
		price, valued = a.paperMark(), a.symbol
	}
	st := sim.stats(valued, price)
	label := "paper"
	if a.replay.active {
		label = "replay"
	}
	name := fmt.Sprintf("%s-trades-%s.xlsx", label, time.Now().Format("20060102-150405"))
	data, err := buildXLSX(paperTradeSheets(sim, symbol, !a.replay.active, st))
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

// paperTradeSheets builds the workbook for a simulated account: live is the
// live paper account, its positions and orders each in its market,
// otherwise the replay's, whose market is symbol.
func paperTradeSheets(sim *paperAccount, symbol string, live bool, st paperStats) []xlsxSheet {
	market := func(sym string) string { return cmp.Or(sym, symbol) }
	summary := xlsxSheet{Name: lang.T("Summary"), Rows: [][]any{
		{lang.T("Indicators"), lang.T("Values")},
	}}
	if !live {
		summary.Rows = append(summary.Rows, []any{lang.T("Symbol"), symbol})
	}
	summary.Rows = append(summary.Rows, [][]any{
		{lang.T("Initial balance"), st.Initial},
		{lang.T("Equity"), st.Equity},
		{lang.T("Cash"), st.Cash},
		{lang.T("Realized PnL"), st.RealizedPnL},
		{lang.T("Unrealized P&L"), st.Unrealized},
		{lang.T("Net P&L"), st.NetPnL},
		{lang.T("Net return %"), st.NetPct},
		{lang.T("Trades"), st.TotalTrades},
		{lang.T("Wins"), st.Wins},
		{lang.T("Losses"), st.Losses},
		{lang.T("Win rate %"), st.WinRate},
		{lang.T("Profit factor"), st.ProfitFactor},
		{lang.T("Max drawdown %"), st.MaxDrawdown},
	}...)

	tradeRows := [][]any{{lang.T("#"), lang.T("Symbol"), lang.T("Side"), lang.T("Qty"), lang.T("Entry time"), lang.T("Exit time"), lang.T("Entry"), lang.T("Exit"), lang.T("Fee"), lang.T("PnL"), lang.T("Return %"), lang.T("Exit reason")}}
	for _, tr := range sim.Trades {
		side := lang.T("Long")
		if tr.Side < 0 {
			side = lang.T("Short")
		}
		sym := tr.market(live, symbol)
		if sym == "" {
			sym = "—"
		}
		tradeRows = append(tradeRows, []any{
			tr.ID, sym, side, tr.Qty,
			xlsxTime(tr.EntryTime, time.Local), xlsxTime(tr.ExitTime, time.Local),
			tr.Entry, tr.Exit, tr.Fee,
			tr.PnL, tr.ReturnPct, exitText(tr.Why),
		})
	}
	trades := xlsxSheet{Name: lang.T("Trade list"), Rows: tradeRows}

	orderRows := [][]any{{lang.T("Order ID"), lang.T("Symbol"), lang.T("Type"), lang.T("Side"), lang.T("Qty"), lang.T("Price"), lang.T("Placed at")}}
	for _, o := range sim.Orders {
		orderRows = append(orderRows, []any{
			o.ID, market(o.Symbol), kindText(o.Kind), sideText(o.Side), o.Qty, o.Price, xlsxTime(o.Placed, time.Local),
		})
	}
	orders := xlsxSheet{Name: lang.T("Open orders"), Rows: orderRows}

	pos := xlsxSheet{Name: lang.T("Current position"), Rows: [][]any{
		{lang.T("Symbol"), lang.T("Side"), lang.T("Qty"), lang.T("Entry"), lang.T("Fee"), lang.T("Entry time"), lang.T("Stop loss"), lang.T("Take profit")},
	}}
	for _, p := range sim.Positions {
		pos.Rows = append(pos.Rows, []any{market(p.Symbol), positionSideText(p.Side), p.Qty, p.Entry, p.Fee, xlsxTime(p.Time, time.Local), p.SL, p.TP})
	}
	if len(sim.Positions) == 0 {
		pos.Rows = append(pos.Rows, []any{"—", lang.T("Flat"), 0.0, 0.0, 0.0, xlsxTime(0, time.Local), 0.0, 0.0})
	}

	curve := xlsxSheet{Name: lang.T("Equity curve"), Rows: [][]any{{lang.T("#"), lang.T("Equity")}}}
	for i, v := range sim.Curve {
		curve.Rows = append(curve.Rows, []any{i, v})
	}

	return []xlsxSheet{summary, trades, orders, pos, curve}
}

// exportExchangeAPIOrdersExcel saves the orders currently shown on the
// exchange API page's Orders tab. It uses the same realized-PnL pairing as the
// table, so the exported figures match what the user sees on screen.
func (a *application) exportExchangeAPIOrdersExcel() {
	s := &a.trading
	if !s.OrderDone || len(s.Orders) == 0 {
		a.notify(lang.T("No orders to export"), "")
		return
	}
	label := tradingProfileLabel(s.Config)
	st := computeRealStats(s.Config, s.Orders, 0, 0)
	name := fmt.Sprintf("exchange-orders-%s-%s.xlsx", label, time.Now().Format("20060102-150405"))
	data, err := buildXLSX(exchangeAPIOrderSheets(s.Orders, st.PnLByOrder, label))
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

// exchangeAPIOrderSheets mirrors the Orders table: one row per displayed
// order, with the order and client IDs in their own columns and the amount
// columns written as numbers Excel can sum. A missing PnL stays blank.
func exchangeAPIOrderSheets(orders []trading.Order, pnl map[string]float64, profile string) []xlsxSheet {
	rows := [][]any{{lang.T("Time"), lang.T("Symbol"), lang.T("Order ID"), lang.T("Client ID"),
		lang.T("Side"), lang.T("Type"), lang.T("Qty"), lang.T("Filled"),
		lang.T("Price"), lang.T("Avg price"), lang.T("Trigger"), lang.T("Status"), lang.T("PnL"),
		lang.T("Position side"), lang.T("Take profit"), lang.T("Stop loss")}}
	for _, o := range orders {
		var gain any = ""
		if v, ok := pnl[o.ID]; ok && v != 0 {
			gain = v
		}
		kind := tradeWord(o.Type)
		if o.Algo {
			kind = lang.T("Conditional order")
		}
		rows = append(rows, []any{
			trading.OrderTimeText(o.Time), o.Symbol, o.ID, o.ClientID,
			tradeWord(o.Side), kind, xlsxNumber(o.Amount), xlsxNumber(o.Filled),
			xlsxNumber(trading.DisplayPrice(o)), xlsxNumber(o.AvgPrice), xlsxNumber(o.TriggerPrice), o.Status, gain,
			o.PositionSide, xlsxNumber(o.TakeProfit), xlsxNumber(o.StopLoss),
		})
	}
	return []xlsxSheet{{Name: lang.T("Orders"), Rows: rows}, {Name: lang.T("Query info"), Rows: [][]any{
		{lang.T("Account"), profile},
		{lang.T("Exported at"), time.Now().Format("2006-01-02 15:04:05")},
	}}}
}

// sortRealOrdersForExport returns the account's order history newest first,
// leaving the caller's slice untouched. Unparseable timestamps go last.
func sortRealOrdersForExport(orders []trading.Order) []trading.Order {
	out := append([]trading.Order(nil), orders...)
	sort.SliceStable(out, func(i, j int) bool {
		return trading.OrderTimeValue(out[i].Time) > trading.OrderTimeValue(out[j].Time)
	})
	return out
}
