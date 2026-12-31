package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Bybit v5 public Tier 1 (publicTrade WS + recent-trade REST) and Tier 2
// (orderbook snapshot+delta WS) feeds — completely free and keyless for both
// Spot ("BYBIT:BTCUSDT") and Linear Perpetual ("BYBIT:BTCUSDT.P") symbols.

type bybitTradeRow struct {
	T    int64  `json:"T"`    // trade time Unix ms
	Side string `json:"S"`    // "Buy" or "Sell"
	Vol  string `json:"v"`    // qty in base coin
	P    string `json:"p"`    // price
	Seq  int64  `json:"seq"`  // monotonic sequence (optional on spot older payloads)
	ID   string `json:"i"`    // trade id (string UUID or numeric)
	Exec string `json:"execId"` // REST recent-trade id
	Time string `json:"time"`   // REST recent-trade ms string
	SideR string `json:"side"`  // REST recent-trade "Buy"/"Sell"
	Size string `json:"size"`   // REST recent-trade qty
	PriceR string `json:"price"` // REST recent-trade price
}

func (r bybitTradeRow) trade(fallbackSeq int64) (Trade, bool) {
	ts := r.T
	if ts <= 0 && r.Time != "" {
		ts, _ = strconv.ParseInt(r.Time, 10, 64)
	}
	pStr := r.P
	if pStr == "" {
		pStr = r.PriceR
	}
	vStr := r.Vol
	if vStr == "" {
		vStr = r.Size
	}
	side := r.Side
	if side == "" {
		side = r.SideR
	}
	p, errP := strconv.ParseFloat(pStr, 64)
	q, errQ := strconv.ParseFloat(vStr, 64)
	if errP != nil || errQ != nil || ts <= 0 || p <= 0 || q <= 0 || math.IsNaN(p) || math.IsNaN(q) || math.IsInf(p, 0) || math.IsInf(q, 0) {
		return Trade{}, false
	}
	id := r.Seq
	if id <= 0 && r.Exec != "" {
		if n, err := strconv.ParseInt(r.Exec, 10, 64); err == nil && n > 0 {
			id = n
		}
	}
	if id <= 0 && r.ID != "" {
		if n, err := strconv.ParseInt(r.ID, 10, 64); err == nil && n > 0 {
			id = n
		}
	}
	if id <= 0 {
		id = ts*1000 + (fallbackSeq % 1000)
	}
	return Trade{
		ID:    id,
		T:     ts,
		Price: p,
		Qty:   q,
		Buy:   strings.EqualFold(side, "Buy"),
	}, true
}

func parseBybitTrades(data []byte) ([]Trade, error) {
	var rows []bybitTradeRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	out := make([]Trade, 0, len(rows))
	var prevT, seq int64
	for _, r := range rows {
		ts := r.T
		if ts <= 0 && r.Time != "" {
			ts, _ = strconv.ParseInt(r.Time, 10, 64)
		}
		if ts == prevT {
			seq++
		} else {
			prevT, seq = ts, 0
		}
		if t, ok := r.trade(seq); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

// TradesBefore signals fpFill that Bybit's public REST API does not offer
// arbitrary historical trade pagination (recent trades + live WS only).
func (b Bybit) TradesBefore(context.Context, string, int64) ([]Trade, error) {
	return nil, ErrTradeHistoryUnavailable
}

// DayTrades has no daily public archive endpoint on Bybit v5.
func (b Bybit) DayTrades(context.Context, string, int64, func(Trade)) error {
	return ErrNoArchive
}

// TradesFrom fetches Bybit's most recent public trades (up to 60 for spot,
// 1000 for linear perpetual), sorted oldest first, filtering ID >= fromID.
func (b Bybit) TradesFrom(ctx context.Context, symbol string, fromID int64) ([]Trade, error) {
	lim := 60
	if b.perp() {
		lim = 1000
	}
	q := url.Values{
		"symbol": {Code(symbol)},
		"limit":  {strconv.Itoa(lim)},
	}
	var res struct {
		List []bybitTradeRow `json:"list"`
	}
	if err := b.call(ctx, "/v5/market/recent-trade", q, &res); err != nil {
		return nil, fmt.Errorf("bybit trades: %w", err)
	}
	out := make([]Trade, 0, len(res.List))
	var prevT, seq int64
	// Bybit returns newest first; reverse into chronological order.
	for _, r := range slices.Backward(res.List) {
		ts := r.T
		if ts <= 0 && r.Time != "" {
			ts, _ = strconv.ParseInt(r.Time, 10, 64)
		}
		if ts == prevT {
			seq++
		} else {
			prevT, seq = ts, 0
		}
		t, ok := r.trade(seq)
		if !ok || (fromID > 0 && t.ID < fromID) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// StreamTrades streams real-time Tier 1 prints from Bybit v5 publicTrade.
func (b Bybit) StreamTrades(ctx context.Context, symbol string, fn func(Trade)) error {
	topic := "publicTrade." + Code(symbol)
	err := subscribe(ctx, b.HTTP, bybitWS+b.Category, bybitTopics([]string{topic}), bybitPing, func(data []byte) error {
		m, err := parseBybitMessage(data)
		if err != nil || m.Topic != topic {
			return err
		}
		trades, err := parseBybitTrades(m.Data)
		if err != nil {
			return err
		}
		for _, t := range trades {
			fn(t)
		}
		return nil
	})
	return fmt.Errorf("bybit trades stream: %w", err)
}

type bybitBookPayload struct {
	Symbol string      `json:"s"`
	Bids   [][2]string `json:"b"`
	Asks   [][2]string `json:"a"`
	Update int64       `json:"u"`
	Seq    int64       `json:"seq"`
}

func applyBybitBookMsg(book *Book, msgType string, data []byte) (*Book, bool, error) {
	var p bybitBookPayload
	if err := json.Unmarshal(data, &p); err != nil {
		return book, false, err
	}
	bids, err := parseLevels(p.Bids)
	if err != nil {
		return book, false, err
	}
	asks, err := parseLevels(p.Asks)
	if err != nil {
		return book, false, err
	}
	id := p.Seq
	if id <= 0 {
		id = p.Update
	}
	if msgType == "snapshot" || p.Update == 1 || book == nil {
		b := &Book{
			Bids: make(map[float64]float64, len(bids)),
			Asks: make(map[float64]float64, len(asks)),
			ID:   id,
		}
		setLevels(b.Bids, bids)
		setLevels(b.Asks, asks)
		return b, len(b.Bids) > 0 || len(b.Asks) > 0, nil
	}
	setLevels(book.Bids, bids)
	setLevels(book.Asks, asks)
	book.ID = id
	return book, len(book.Bids) > 0 || len(book.Asks) > 0, nil
}

// StreamBook streams a true Tier 2 L2 order book from Bybit v5
// (orderbook.200 for spot, orderbook.500 for linear perpetuals) with full
// snapshot initialization and incremental delta updates.
func (b Bybit) StreamBook(ctx context.Context, symbol string, fn func(*Book)) error {
	depth := "200"
	if b.perp() {
		depth = "500"
	}
	topic := "orderbook." + depth + "." + Code(symbol)
	var book *Book
	err := subscribe(ctx, b.HTTP, bybitWS+b.Category, bybitTopics([]string{topic}), bybitPing, func(data []byte) error {
		m, err := parseBybitMessage(data)
		if err != nil || m.Topic != topic {
			return err
		}
		var ok bool
		book, ok, err = applyBybitBookMsg(book, m.Type, m.Data)
		if err == nil && ok {
			fn(book)
		}
		return err
	})
	return fmt.Errorf("bybit book stream: %w", err)
}
