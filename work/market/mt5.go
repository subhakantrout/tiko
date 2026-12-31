package market

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"candle/lang"
)

// MT5 reads every market of a MetaTrader 5 terminal through mt5_bridge.py
// (tools/mt5_bridge), a small server that runs on the same computer as the
// terminal and answers on localhost: the terminal's symbols, their candles
// in the terminal's own timeframes, and their live bars and quotes. A
// market is named "MT5:EURUSD" for the terminal's "EURUSD", whatever suffix
// its broker gives it ("EURUSD.a", "XAUUSDm", "#AAPL"). Bars and prices are
// the bid, as MT5's charts show them; a market with no bid (an exchange's
// stock) is its last price. Volume is MT5's tick volume.
type MT5 struct {
	Base string // the bridge's address; "" is MT5DefaultBase
}

const (
	// MT5DefaultBase is where mt5_bridge.py listens unless told otherwise.
	MT5DefaultBase = "http://127.0.0.1:8765"
	mt5Prefix      = "MT5:"
	mt5Page        = 5000 // the most candles one request takes
)

// IsMT5 is whether Tiko's name for a market is one of the terminal's.
func IsMT5(id string) bool { return strings.HasPrefix(id, mt5Prefix) }

// MT5Name is Tiko's name for the terminal's symbol.
func MT5Name(code string) string { return mt5Prefix + code }

func mt5Code(id string) (string, error) {
	code, ok := strings.CutPrefix(id, mt5Prefix)
	if !ok || code == "" {
		return "", fmt.Errorf("mt5: %q is not an MT5 market", id)
	}
	return code, nil
}

// The bridge is on this computer: no proxy, whatever the system's is.
var (
	mt5Transport = &http.Transport{Proxy: nil}
	mt5HTTP      = &http.Client{Transport: mt5Transport, Timeout: 30 * time.Second}
	mt5Sockets   = &http.Client{Transport: mt5Transport} // no Timeout: a stream lives long
)

func (m MT5) base() string { return strings.TrimRight(cmp.Or(m.Base, MT5DefaultBase), "/") }

func (m MT5) offline() error {
	return errors.New(lang.F("Cannot reach the MT5 bridge (%s): open MT5 and log in, then run mt5_bridge.py", m.base()))
}

// call is a GET of the bridge; an answer of the bridge's own (a bad symbol,
// the terminal not logged in) keeps what it said.
func (m MT5) call(ctx context.Context, path string, q url.Values) ([]byte, error) {
	u := m.base() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	body, err := get(ctx, mt5HTTP, u)
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) || ctx.Err() != nil {
			return nil, mt5Answer(err)
		}
		return nil, m.offline()
	}
	return body, nil
}

// mt5Answer is the bridge's error text, {"error": "..."}, in place of the
// whole response.
func mt5Answer(err error) error {
	var se *StatusError
	if !errors.As(err, &se) {
		return err
	}
	_, body, ok := strings.Cut(se.Text, ": ")
	var e struct {
		Error string `json:"error"`
	}
	if ok && json.Unmarshal([]byte(body), &e) == nil && e.Error != "" {
		return fmt.Errorf("mt5: %s", e.Error)
	}
	return err
}

// mt5Frames are MT5's own timeframes, by Tiko's bar size; the other sizes
// are made of these.
var mt5Frames = map[string]string{
	"1m": "M1", "2m": "M2", "3m": "M3", "4m": "M4", "5m": "M5", "6m": "M6", "10m": "M10", "12m": "M12", "15m": "M15", "20m": "M20", "30m": "M30",
	"1h": "H1", "2h": "H2", "3h": "H3", "4h": "H4", "6h": "H6", "8h": "H8", "12h": "H12",
	"1d": "D1", "1w": "W1", "1M": "MN1",
}

// mt5Bases are the timeframes the other sizes are made of. Hours are made of
// single ones: the terminal's 2 hours and up open by the broker's day, which
// is not UTC's.
var mt5Bases = []string{"1m", "2m", "3m", "4m", "5m", "6m", "10m", "12m", "15m", "20m", "30m", "1h", "1d", "1w", "1M"}

// mt5Grouping is how bars of interval are made, false for one the terminal
// has. A broker's day opens at its own midnight, hours from UTC's, and its
// week on a Sunday: half a day on, a day and a half for a week, each is on
// the date it is of.
func mt5Grouping(interval string) (grouping, bool, error) {
	if mt5Frames[interval] != "" {
		return grouping{}, false, nil
	}
	g, _, err := groupingOf(interval, mt5Bases, time.UTC)
	switch g.iv.Unit {
	case 'd', 'M':
		g.shift = 12 * 3_600_000
	case 'w':
		g.shift = 36 * 3_600_000
	}
	return g, true, err
}

// Klines returns up to limit bars opening at or before end (the newest when
// end is 0), oldest first, made of the terminal's own timeframes where it
// has none of interval.
func (m MT5) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	if g, ok, err := mt5Grouping(interval); err != nil || ok {
		if err != nil {
			return nil, err
		}
		return g.klines(ctx, m, symbol, end, limit, mt5Page)
	}
	code, err := mt5Code(symbol)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"symbol": {code},
		"tf":     {mt5Frames[interval]},
		"count":  {strconv.Itoa(min(max(limit, 1), mt5Page))},
	}
	if end > 0 {
		q.Set("to", strconv.FormatInt(end, 10))
	}
	body, err := m.call(ctx, "/candles", q)
	if err != nil {
		return nil, err
	}
	bars, err := parseMT5Candles(body)
	if err != nil {
		return nil, err
	}
	if end > 0 {
		for len(bars) > 0 && bars[len(bars)-1].T > end {
			bars = bars[:len(bars)-1]
		}
	}
	return bars[max(len(bars)-limit, 0):], nil
}

// mt5Bar is a candle as the bridge sends it: t is the open in Unix
// milliseconds, UTC.
type mt5Bar struct {
	T  int64   `json:"t"`
	O  float64 `json:"o"`
	H  float64 `json:"h"`
	L  float64 `json:"l"`
	C  float64 `json:"c"`
	V  float64 `json:"v"`
	TV int64   `json:"tv"` // tick volume
	RV float64 `json:"rv"` // real volume (0 if broker provides tick volume only)
	SP int     `json:"sp"` // spread in points
}

func (b mt5Bar) valid() bool {
	finite := func(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
	return b.T > 0 && finite(b.O) && finite(b.H) && finite(b.L) && finite(b.C) && finite(b.V) &&
		b.O > 0 && b.H > 0 && b.L > 0 && b.C > 0 && b.V >= 0
}

func (b mt5Bar) bar() Bar { return Bar{T: b.T, O: b.O, H: b.H, L: b.L, C: b.C, V: b.V} }

func parseMT5Candles(body []byte) ([]Bar, error) {
	var got struct {
		Candles []mt5Bar `json:"candles"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("mt5 candles: %w", err)
	}
	bars := make([]Bar, 0, len(got.Candles))
	for _, c := range got.Candles {
		if !c.valid() || len(bars) > 0 && bars[len(bars)-1].T >= c.T {
			continue
		}
		bars = append(bars, c.bar())
	}
	return bars, nil
}

// socket is a WebSocket of the bridge, path on its address.
func (m MT5) socket(ctx context.Context, path string, q url.Values) (*websocket.Conn, error) {
	u := m.base() + path + "?" + q.Encode()
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + u[len("https://"):]
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + u[len("http://"):]
	}
	conn, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: mt5Sockets})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, m.offline()
	}
	conn.SetReadLimit(1 << 20)
	return conn, nil
}

// Stream follows symbol's bars of interval: the terminal's own bar forming
// and the one it just closed, so bars, volumes and time grid are the
// terminal's, not made again from ticks.
func (m MT5) Stream(ctx context.Context, symbol, interval string, fn func(bar Bar, closed bool, at int64)) error {
	if g, ok, err := mt5Grouping(interval); err != nil || ok {
		if err != nil {
			return err
		}
		return g.stream(ctx, m, symbol, fn)
	}
	code, err := mt5Code(symbol)
	if err != nil {
		return err
	}
	conn, err := m.socket(ctx, "/ws/bars", url.Values{"symbol": {code}, "tf": {mt5Frames[interval]}})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	for {
		var msg struct {
			mt5Bar
			Closed bool   `json:"closed"`
			At     int64  `json:"at"`
			Error  string `json:"error"`
		}
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return nil
			}
			return err
		}
		if msg.Error != "" {
			return fmt.Errorf("mt5: %s", msg.Error)
		}
		if !msg.valid() {
			continue
		}
		if msg.SP > 0 {
			if sp, ok := MT5SpecOf(symbol); ok && sp.Spread != msg.SP {
				sp.Spread = msg.SP
				mt5Specs.Store(symbol, sp)
			}
		}
		fn(msg.bar(), msg.Closed, cmp.Or(msg.At, time.Now().UnixMilli()))
	}
}

// mt5Quote is a message of the quotes stream.
type mt5Quote struct {
	Symbol string  `json:"s"`
	Price  float64 `json:"p"` // the bid, or the last price where there is no bid
	Open   float64 `json:"o"` // the day's open, 0 unknown
	At     int64   `json:"t"`
	Error  string  `json:"error"`
}

// Watch calls fn with each market's price as the bridge sees it change.
func (m MT5) Watch(ctx context.Context, symbols []string, fn func(Ticker)) error {
	codes := make([]string, 0, len(symbols))
	for _, s := range symbols {
		code, err := mt5Code(s)
		if err != nil {
			return err
		}
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return nil
	}
	conn, err := m.socket(ctx, "/ws/quotes", url.Values{"symbols": {strings.Join(codes, ",")}})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	for {
		var q mt5Quote
		if err := wsjson.Read(ctx, conn, &q); err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return nil
			}
			return err
		}
		if q.Error != "" {
			return fmt.Errorf("mt5: %s", q.Error)
		}
		if q.Symbol == "" || q.Price <= 0 || math.IsNaN(q.Price) || math.IsInf(q.Price, 0) {
			continue
		}
		fn(Ticker{Symbol: MT5Name(q.Symbol), Open: q.Open, Last: q.Price})
	}
}

// MT5Spec holds read-only contract details reported by the connected MT5 broker.
type MT5Spec struct {
	Path         string
	Digits       int
	TickSize     float64
	Point        float64
	Spread       int
	ContractSize float64
	VolumeMin    float64
	VolumeStep   float64
	Quote        string
}

var mt5Specs sync.Map // "MT5:<name>" -> MT5Spec

// MT5SpecOf returns the cached read-only contract spec for an MT5 symbol.
func MT5SpecOf(id string) (MT5Spec, bool) {
	v, ok := mt5Specs.Load(id)
	if !ok {
		return MT5Spec{}, false
	}
	return v.(MT5Spec), true
}

// ClearMT5Specs clears cached broker symbol specs (e.g. when switching terminals).
func ClearMT5Specs() {
	mt5Specs.Range(func(k, _ any) bool {
		mt5Specs.Delete(k)
		return true
	})
}

// mt5Info is a symbol as the bridge lists it.
type mt5Info struct {
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Path         string  `json:"path"` // where the broker files it: "Forex\Majors\EURUSD"
	Digits       int     `json:"digits"`
	TickSize     float64 `json:"tick_size"`
	Point        float64 `json:"point"`
	Spread       int     `json:"spread"`
	ContractSize float64 `json:"contract_size"`
	VolumeMin    float64 `json:"volume_min"`
	VolumeStep   float64 `json:"volume_step"`
	Quote        string  `json:"quote"` // the currency its profit is in
}

func (i mt5Info) spec() MT5Spec {
	return MT5Spec{
		Path: i.Path, Digits: i.Digits, TickSize: i.tick(), Point: i.Point,
		Spread: i.Spread, ContractSize: i.ContractSize, VolumeMin: i.VolumeMin,
		VolumeStep: i.VolumeStep, Quote: i.Quote,
	}
}

func (i mt5Info) tick() float64 {
	if i.TickSize > 0 {
		return i.TickSize
	}
	return math.Pow(10, -float64(i.Digits))
}

// Symbols looks the terminal's symbols up: what they read as and the step of
// their prices.
func (m MT5) Symbols(ctx context.Context, names ...string) ([]Symbol, error) {
	var out []Symbol
	for _, n := range names {
		code, err := mt5Code(n)
		if err != nil {
			return nil, err
		}
		body, err := m.call(ctx, "/symbol", url.Values{"name": {code}})
		if err != nil {
			return nil, err
		}
		var in mt5Info
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, fmt.Errorf("mt5 symbol: %w", err)
		}
		mt5Specs.Store(MT5Name(code), in.spec())
		out = append(out, Symbol{Name: MT5Name(code), Base: code, Quote: in.Quote, Tick: in.tick(), Desc: in.Description})
	}
	return out, nil
}

// MT5List is every symbol the terminal's server has, for the search: the
// ones in its Market Watch and the rest. Its Alias is the broker's own
// folder for it ("Forex\Majors"), so a search for "crypto" or "indices"
// finds what the broker files there. A terminal not logged in has none.
func MT5List(ctx context.Context, m MT5) ([]Instrument, error) {
	body, err := m.call(ctx, "/symbols", nil)
	if err != nil {
		return nil, err
	}
	var got struct {
		Symbols []mt5Info `json:"symbols"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("mt5 symbols: %w", err)
	}
	if len(got.Symbols) == 0 {
		return nil, errors.New(lang.T("MT5 has no symbols: log in to an account first"))
	}
	out := make([]Instrument, 0, len(got.Symbols))
	for _, s := range got.Symbols {
		if s.Name == "" {
			continue
		}
		id := MT5Name(s.Name)
		mt5Specs.Store(id, s.spec())
		out = append(out, Instrument{ID: id, Code: s.Name, Name: s.Description, Alias: strings.ReplaceAll(s.Path, `\`, " "), Venue: "MT5", Tick: s.tick()})
	}
	return out, nil
}

// MT5Status describes the MetaTrader 5 terminal attached to the bridge.
type MT5Status struct {
	OK        bool   `json:"ok"`
	Connected bool   `json:"connected"`
	Name      string `json:"name"`
	Company   string `json:"company"`
	Path      string `json:"path"`
	ServerTZ  string `json:"server_tz"`
}

// Status queries the bridge's /status endpoint without reading account data.
func (m MT5) Status(ctx context.Context) (MT5Status, error) {
	body, err := m.call(ctx, "/status", nil)
	if err != nil {
		return MT5Status{}, err
	}
	var st MT5Status
	if err := json.Unmarshal(body, &st); err != nil {
		return MT5Status{}, fmt.Errorf("mt5 status: %w", err)
	}
	return st, nil
}

// ErrBookUnavailable reports that the MT5 broker publishes no DOM for the symbol.
var ErrBookUnavailable = errors.New("mt5: broker provides no DOM")

var mt5TickModes sync.Map // sym -> "exchange" | "proxy"

// MT5TickMode reports whether ticks received for sym are real exchange prints
// ("exchange"), bid/ask tick-rule proxy ("proxy"), or "" if none yet.
func MT5TickMode(sym string) string {
	if v, ok := mt5TickModes.Load(sym); ok {
		return v.(string)
	}
	return ""
}

// mt5HasBooks records whether an MT5 symbol has delivered a non-empty L2 DOM.
var mt5HasBooks sync.Map // sym -> bool

// MT5HasBook reports whether sym has published live Tier 2 DOM levels.
func MT5HasBook(sym string) bool {
	v, ok := mt5HasBooks.Load(sym)
	return ok && v.(bool)
}

// ClearMT5TickModes clears cached tick-source modes and DOM availability
// (e.g. after switching MT5 terminals).
func ClearMT5TickModes() {
	mt5TickModes.Range(func(k, _ any) bool {
		mt5TickModes.Delete(k)
		return true
	})
	mt5HasBooks.Range(func(k, _ any) bool {
		mt5HasBooks.Delete(k)
		return true
	})
}

type mt5Tick struct {
	ID   int64   `json:"id"`
	T    int64   `json:"t"`
	P    float64 `json:"p"`
	Q    float64 `json:"q"`
	B    bool    `json:"b"`
	Bid  float64 `json:"bid"`
	Ask  float64 `json:"ask"`
	SP   float64 `json:"sp"`
	Mode string  `json:"m"`
	Err  string  `json:"error"`
}

func (t mt5Tick) trade() Trade {
	return Trade{ID: t.ID, T: t.T, Price: t.P, Qty: t.Q, Buy: t.B}
}

// TradesBefore signals fpFill to backfill MT5 ticks by timestamp instead of
// consecutive Binance aggregate-trade IDs.
func (m MT5) TradesBefore(context.Context, string, int64) ([]Trade, error) {
	return nil, ErrTradeHistoryUnavailable
}

// DayTrades has no daily archive on MT5.
func (m MT5) DayTrades(context.Context, string, int64, func(Trade)) error {
	return ErrNoArchive
}

// TradesFrom fetches ticks starting at or after fromID.
func (m MT5) TradesFrom(ctx context.Context, sym string, fromID int64) ([]Trade, error) {
	code, err := mt5Code(sym)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"symbol": {code},
		"count":  {"1000"},
	}
	if fromID > 0 {
		q.Set("from", strconv.FormatInt(fromID/1000, 10))
	}
	body, err := m.call(ctx, "/ticks", q)
	if err != nil {
		return nil, err
	}
	var got struct {
		Ticks []mt5Tick `json:"ticks"`
		Mode  string    `json:"mode"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("mt5 ticks: %w", err)
	}
	if got.Mode != "" {
		mt5TickModes.Store(sym, got.Mode)
	}
	out := make([]Trade, 0, len(got.Ticks))
	for _, tk := range got.Ticks {
		if tk.ID >= fromID && tk.P > 0 && tk.Q > 0 {
			out = append(out, tk.trade())
		}
	}
	return out, nil
}

// TradesByTime fetches ticks inside [from, to), newest page first, matching
// tradeRangeFeed.
func (m MT5) TradesByTime(ctx context.Context, sym string, from, to int64, skip int) ([]Trade, bool, error) {
	code, err := mt5Code(sym)
	if err != nil {
		return nil, false, err
	}
	body, err := m.call(ctx, "/ticks", url.Values{
		"symbol": {code},
		"from":   {strconv.FormatInt(from, 10)},
		"to":     {strconv.FormatInt(to, 10)},
		"count":  {"1000"},
		"skip":   {strconv.Itoa(skip)},
	})
	if err != nil {
		return nil, false, err
	}
	var got struct {
		Ticks []mt5Tick `json:"ticks"`
		More  bool      `json:"more"`
		Mode  string    `json:"mode"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, false, fmt.Errorf("mt5 ticks: %w", err)
	}
	if got.Mode != "" {
		mt5TickModes.Store(sym, got.Mode)
	}
	out := make([]Trade, 0, len(got.Ticks))
	for _, tk := range got.Ticks {
		if tk.P > 0 && tk.Q > 0 {
			out = append(out, tk.trade())
		}
	}
	return out, got.More, nil
}

// StreamTrades streams live MT5 ticks from /ws/ticks.
func (m MT5) StreamTrades(ctx context.Context, sym string, fn func(Trade)) error {
	code, err := mt5Code(sym)
	if err != nil {
		return err
	}
	conn, err := m.socket(ctx, "/ws/ticks", url.Values{"symbol": {code}})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	for {
		var tk mt5Tick
		if err := wsjson.Read(ctx, conn, &tk); err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return nil
			}
			return err
		}
		if tk.Err != "" {
			return fmt.Errorf("mt5: %s", tk.Err)
		}
		if tk.P <= 0 || tk.Q <= 0 {
			continue
		}
		if tk.Mode != "" {
			mt5TickModes.Store(sym, tk.Mode)
		}
		fn(tk.trade())
	}
}

type mt5BookMsg struct {
	Bids  [][2]float64 `json:"bids"`
	Asks  [][2]float64 `json:"asks"`
	T     int64        `json:"t"`
	Empty bool         `json:"empty"`
	Error string       `json:"error"`
}

// StreamBook streams live MT5 market depth (DOM) when the broker publishes it.
// Returns ErrBookUnavailable when the broker sends an empty DOM.
func (m MT5) StreamBook(ctx context.Context, sym string, fn func(*Book)) error {
	code, err := mt5Code(sym)
	if err != nil {
		return err
	}
	conn, err := m.socket(ctx, "/ws/book", url.Values{"symbol": {code}})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	for {
		var msg mt5BookMsg
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				return nil
			}
			return err
		}
		if msg.Error != "" {
			return fmt.Errorf("mt5: %s", msg.Error)
		}
		if msg.Empty {
			mt5HasBooks.Delete(sym)
			return ErrBookUnavailable
		}
		bids := make(map[float64]float64, len(msg.Bids))
		for _, l := range msg.Bids {
			if l[0] > 0 && l[1] > 0 {
				bids[l[0]] = l[1]
			}
		}
		asks := make(map[float64]float64, len(msg.Asks))
		for _, l := range msg.Asks {
			if l[0] > 0 && l[1] > 0 {
				asks[l[0]] = l[1]
			}
		}
		if len(bids) == 0 && len(asks) == 0 {
			continue
		}
		mt5HasBooks.Store(sym, true)
		fn(&Book{Bids: bids, Asks: asks, ID: msg.T})
	}
}
