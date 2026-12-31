package market

import (
	"slices"
	"strings"
	"time"
)

// The markets beyond the coins, the CME's and New York's: Shanghai's and
// Shenzhen's A shares and indices, and Hong Kong's, from Eastmoney, which
// has them as they trade (Yahoo has them 30 and 15 minutes late); Korea's
// and Japan's, Cboe's VIX and the Nikkei 225, from Yahoo, 20, 20, 15 and 30
// minutes late (Eastmoney has no VIX, and its Korean minutes carry no
// volume); India's NSE shares and indices from Yahoo as they trade, and the
// BSE's Sensex 15 minutes late; the S&P 500, the Nasdaq Composite and the
// Dow from Yahoo as they trade, the FTSE 100, Brazil's B3 shares and its
// Ibovespa 15 minutes late, the US dollar index 30; Europe's exchanges'
// shares and UCITS ETFs 15 (europe.go); Pakistan's from the PSX's Data
// Portal 5 minutes late (psx.go), Russia's from the Moscow Exchange's ISS,
// its shares 15 minutes late and its indices as they move (moex.go); the
// Saudi Exchange's from CNBC 15 minutes late (tadawul.go); Dhaka's days from
// DSE Intelligence (dse.go).
//
// Tiko names them by exchange, as TradingView does: SSE:600795 (国电电力),
// SSE:000001 (上证指数), SZSE:000001 (平安银行), HKEX:00700, HKEX:HSI,
// KRX:000660, TSE:7203 (丰田汽车), NSE:RELIANCE, NSE:NIFTY, BSE:SENSEX,
// CBOE:VIX, TVC:NI225, TVC:SPX, TVC:DXY, BMFBOVESPA:PETR4 (Petrobras),
// BMFBOVESPA:IBOV, PSX:HBL, PSX:KSE100, MOEX:SBER, MOEX:IMOEX,
// TADAWUL:2222, TADAWUL:TASI, DSEBD:GP, DSEBD:DSEX; and the currency pairs FX:EURUSD, from Yahoo
// too, as they trade.

// The exchanges' clocks.
var (
	shanghai  = zone("Asia/Shanghai", 8)
	hongKong  = zone("Asia/Hong_Kong", 8)
	seoul     = zone("Asia/Seoul", 9)
	tokyo     = zone("Asia/Tokyo", 9)
	kolkata   = zone("Asia/Kolkata", 5.5)
	london    = zone("Europe/London", 0)
	berlin    = zone("Europe/Berlin", 1)
	bucharest = zone("Europe/Bucharest", 2)
	dublin    = zone("Europe/Dublin", 0)
	oslo      = zone("Europe/Oslo", 1)
	athens    = zone("Europe/Athens", 2)
	warsaw    = zone("Europe/Warsaw", 1)
	saoPaulo  = zone("America/Sao_Paulo", -3)
	chicago   = zone("America/Chicago", -6)
)

func zone(name string, hours float64) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone(name, int(hours*3600))
	}
	return l
}

func hm(h, m int) time.Duration { return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute }

// Indices are the indices Tiko offers by name: found by their Chinese
// names and pinyin, as the futures are. Ticker is the source's code for them.
var Indices = []Instrument{
	{ID: "CBOE:VIX", Code: "VIX", Name: "Volatility Index", Pinyin: "kong huang zhi shu", Ticker: "^VIX", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(3, 0), Delay: 15 * time.Minute, Venue: "Cboe"},
	{ID: "TVC:NI225", Code: "NI225", Name: "Nikkei 225", Pinyin: "ri jing", Ticker: "^N225", Tick: 0.01, Index: true,
		Loc: tokyo, Opens: hm(9, 0), Delay: 30 * time.Minute, Venue: "Nikkei"},
	cnIndex("SSE", "000001", "SSE Composite", "shang zheng zhi shu"),
	cnIndex("SZSE", "399001", "SZSE Component", "shen zheng cheng zhi"),
	cnIndex("SZSE", "399006", "ChiNext Index", "chuang ye ban zhi"),
	cnIndex("SSE", "000300", "CSI 300", "hu shen"),
	cnIndex("SSE", "000688", "STAR 50", "ke chuang"),
	hkIndex("HSI", "100.HSI", "Hang Seng Index", "heng sheng zhi shu"),
	hkIndex("HSTECH", "124.HSTECH", "Hang Seng Tech Index", "heng sheng ke ji zhi shu"),
	hkIndex("HSCEI", "100.HSCEI", "Hang Seng China Enterprises", "guo qi zhi shu"),
	inIndex("NSE", "NIFTY", "^NSEI", "Nifty 50"),
	inIndex("NSE", "BANKNIFTY", "^NSEBANK", "Bank Nifty"),
	inIndex("BSE", "SENSEX", "^BSESN", "Sensex"),
	{ID: "TVC:SPX", Code: "SPX", Name: "S&P 500", Alias: "S&P SP500 GSPC", Pinyin: "biao pu", Ticker: "^GSPC", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(9, 30), Venue: "S&P Dow Jones Indices"},
	{ID: "TVC:IXIC", Code: "IXIC", Name: "Nasdaq Composite", Alias: "Nasdaq Composite", Pinyin: "na si da ke", Ticker: "^IXIC", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(9, 30), Venue: "Nasdaq"},
	{ID: "TVC:NDX", Code: "NDX", Name: "Nasdaq 100", Alias: "NDX Nasdaq-100 NAS100 USTEC", Pinyin: "nasdaq 100", Ticker: "^NDX", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(9, 30), Venue: "Nasdaq"},
	{ID: "TVC:RUT", Code: "RUT", Name: "Russell 2000", Alias: "RUT Russell 2000 US2000", Pinyin: "russell 2000", Ticker: "^RUT", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(9, 30), Venue: "FTSE Russell"},
	{ID: "TVC:DJI", Code: "DJI", Name: "Dow Jones Industrial Average", Alias: "Dow Jones Industrial Average", Pinyin: "dao qiong si", Ticker: "^DJI", Tick: 0.01, Index: true,
		Loc: newYork, Opens: hm(9, 30), Venue: "S&P Dow Jones Indices"},
	{ID: "TVC:DXY", Code: "DXY", Name: "US Dollar Index", Alias: "US Dollar Index", Pinyin: "mei yuan zhi shu", Ticker: "DX-Y.NYB", Tick: 0.001, Index: true,
		Loc: newYork, Delay: 30 * time.Minute, Venue: "ICE"},
	{ID: "TVC:UKX", Code: "UKX", Name: "FTSE 100", Alias: "FTSE 100", Pinyin: "fu shi", Ticker: "^FTSE", Tick: 0.01, Index: true,
		Loc: london, Opens: hm(8, 0), Delay: 15 * time.Minute, Venue: "FTSE Russell"},
	{ID: "TVC:DAX", Code: "DAX", Name: "DAX 40", Alias: "DAX DE40 GER40 Germany", Pinyin: "dax germany", Ticker: "^GDAXI", Tick: 0.01, Index: true,
		Loc: berlin, Opens: hm(9, 0), Closes: hm(17, 30), Delay: 15 * time.Minute, Venue: "Deutsche Börse", Currency: "EUR"},
	{ID: "BMFBOVESPA:IBOV", Code: "IBOV", Name: "Brazil Ibovespa Index", Alias: "Ibovespa BVSP", Pinyin: "ba xi", Ticker: "^BVSP", Tick: 1, Index: true,
		Loc: saoPaulo, Opens: hm(10, 0), Delay: 15 * time.Minute, Venue: "B3"},
	psxIndex("KSE100", "Pakistan KSE-100 Index", "KSE-100"),
	psxIndex("KSE30", "Pakistan KSE-30 Index", "KSE-30"),
	psxIndex("KMI30", "Pakistan KMI-30 Index", "KMI-30"),
	psxIndex("ALLSHR", "PSX All Share Index", "PSX All Share"),
	moexIndex("IMOEX", "MOEX Russia Index", "MOEX Russia Index"),
	moexIndex("RTSI", "RTS Index", "RTS Index"),
	twIndex("TAIEX", "^TWII", "Taiwan Weighted Index", "Taiwan Weighted Index TAIEX"),
	tadawulIndex("TASI", ".TASI", "Tadawul All Share Index", "Tadawul All Share Index"),
	dseIndex("DSEX", "DSE Broad Index", "DSE Broad Index Dhaka Bangladesh"),
	dseIndex("DS30", "DSE 30 Index", "DSE 30 Index Dhaka Bangladesh"),
	dseIndex("DSES", "DSE Shariah Index", "DSE Shariah Index Dhaka Bangladesh"),
	dseIndex("CDSET", "CNI DSE Select Index", "CNI DSE Select Index Dhaka Bangladesh"),
	{ID: "BVB:BET", Code: "BET", Name: "Bucharest BET Index", Alias: "Bucharest BET Index", Pinyin: "bu jia le si te", Ticker: "^BET.RO", Tick: 0.01, Index: true,
		HoursOnly: true, Loc: bucharest, Opens: hm(10, 0), Closes: hm(18, 0), Delay: 15 * time.Minute, Venue: "Bucharest Stock Exchange", Currency: "RON"},
	capIndex("BTC.D", "Bitcoin Dominance", "Bitcoin Dominance BTCD", "%"),
	capIndex("ETH.D", "Ethereum Dominance", "Ethereum Dominance ETHD", "%"),
	capIndex("TOTAL", "Total Crypto Market Cap", "Total Crypto Market Cap", "USD billions"),
	capIndex("TOTAL2", "Total Crypto Market Cap ex BTC", "Total Crypto Market Cap Excluding BTC", "USD billions"),
	capIndex("TOTAL3", "Total Crypto Market Cap ex BTC & ETH", "Total Crypto Market Cap Excluding BTC and ETH", "USD billions"),
	gpwIndex("WIG20", "Poland WIG20 Index"),
	gpwIndex("WIG", "Poland WIG Index"),
	gpwIndex("MWIG40", "Poland mWIG40 Index"),
	gpwIndex("SWIG80", "Poland sWIG80 Index"),
	{ID: "XDUB:ISEQ", Code: "ISEQ", Name: "ISEQ All Share Index", Alias: "ISEQ All Share", Pinyin: "ai er lan", Ticker: "^ISEQ", Tick: 0.01, Index: true,
		Loc: dublin, Opens: hm(8, 0), Closes: hm(16, 30), Delay: 15 * time.Minute, Venue: "Euronext Dublin", Currency: "EUR"},
	{ID: "XOSL:OSEBX", Code: "OSEBX", Name: "Oslo Bors Benchmark", Alias: "Oslo Bors Benchmark", Pinyin: "nuo wei", Ticker: "OSEBX.OL", Tick: 0.01, Index: true,
		Loc: oslo, Opens: hm(9, 0), Closes: hm(16, 20), Delay: 15 * time.Minute, Venue: "Euronext Oslo Børs", Currency: "NOK"},
	{ID: "ATHEX:GD", Code: "GD", Name: "ATHEX Composite Index", Alias: "ATHEX Composite Athens General", Pinyin: "xi la ya dian", Ticker: "GD.AT", Tick: 0.01, Index: true,
		Loc: athens, Opens: hm(10, 30), Closes: hm(17, 20), Delay: 15 * time.Minute, Venue: "Euronext Athens (ATHEX)", Currency: "EUR"},
}

// gpwIndex is an index of Warsaw's exchange. Yahoo has their hours, but no
// days but the newest.
func gpwIndex(code, name string) Instrument {
	return Instrument{ID: "GPW:" + code, Code: code, Name: name, Alias: code + " Warsaw Poland", Pinyin: "bo lan", Ticker: code + ".WA", Tick: 0.01, Index: true,
		HoursOnly: true, Loc: warsaw, Opens: hm(9, 0), Closes: hm(17, 5), Delay: euDelay, Venue: "Warsaw Stock Exchange (GPW)", Currency: "PLN"}
}

// Forex are the currency pairs Tiko offers, from Yahoo (EURUSD=X): the
// majors, the common crosses, the yuan, Hong Kong dollar and the leu. Yahoo's days
// begin at midnight in London, its weeks on Monday then, and its pairs carry
// no volume.
var Forex = []Instrument{
	fx("EUR", "USD", "EUR/USD", "ou yuan mei yuan"),
	fx("GBP", "USD", "GBP/USD", "ying bang mei yuan"),
	fx("USD", "JPY", "USD/JPY", "mei yuan ri yuan"),
	fx("AUD", "USD", "AUD/USD", "ao yuan mei yuan"),
	fx("USD", "CAD", "USD/CAD", "mei yuan jia yuan"),
	fx("USD", "CHF", "USD/CHF", "mei yuan rui lang"),
	fx("NZD", "USD", "NZD/USD", "niu yuan mei yuan"),
	fx("EUR", "JPY", "EUR/JPY", "ou yuan ri yuan"),
	fx("GBP", "JPY", "GBP/JPY", "ying bang ri yuan"),
	fx("EUR", "GBP", "EUR/GBP", "ou yuan ying bang"),
	fx("AUD", "JPY", "AUD/JPY", "ao yuan ri yuan"),
	fx("EUR", "CHF", "EUR/CHF", "ou yuan rui lang"),
	fx("EUR", "AUD", "EUR/AUD", "ou yuan ao yuan"),
	fx("CAD", "JPY", "CAD/JPY", "jia yuan ri yuan"),
	fx("CHF", "JPY", "CHF/JPY", "rui lang ri yuan"),
	fx("USD", "CNH", "USD/CNH", "mei yuan li an ren min bi"),
	fx("USD", "CNY", "USD/CNY", "mei yuan ren min bi"),
	fx("USD", "HKD", "USD/HKD", "mei yuan gang yuan"),
	fx("USD", "INR", "USD/INR", "us dollar indian rupee"),
	fx("USD", "RON", "USD/RON", "mei yuan luo ma ni ya lie yi"),
	fx("EUR", "RON", "EUR/RON", "ou yuan luo ma ni ya lie yi"),
	fx("GBP", "RON", "GBP/RON", "ying bang luo ma ni ya lie yi"),
	fx("CHF", "RON", "CHF/RON", "rui lang luo ma ni ya lie yi"),
	fx("CAD", "RON", "CAD/RON", "jia yuan luo ma ni ya lie yi"),
	fx("JPY", "RON", "JPY/RON", "ri yuan luo ma ni ya lie yi"),
}

// fx is a currency pair, read as EUR/USD and found by its name with or
// without the slash (欧元美元). Its prices step by a tenth of a pip: five
// decimals, a yen pair's three, the onshore yuan's and the leu's four.
func fx(base, quote, name, pinyin string) Instrument {
	tick := 0.00001
	switch quote {
	case "JPY", "INR":
		tick = 0.001
	case "CNY", "RON":
		tick = 0.0001
	}
	// Yahoo has the leu's days against these three from its hours alone.
	hoursOnly := quote == "RON" && (base == "CHF" || base == "CAD" || base == "JPY")
	return Instrument{HoursOnly: hoursOnly, ID: "FX:" + base + quote, Code: base + "/" + quote, Name: name, Alias: strings.ReplaceAll(name, "/", ""), Pinyin: pinyin,
		Ticker: base + quote + "=X", Tick: tick, FX: true, Loc: london, Venue: "Forex"}
}

func cnIndex(ex, code, name, pinyin string) Instrument {
	in := cnStock(ex, code)
	in.Name, in.Pinyin, in.Index = name, pinyin, true
	return in
}

func hkIndex(code, secid, name, pinyin string) Instrument {
	in := hkStock(code)
	in.Ticker, in.Name, in.Pinyin, in.Index, in.Tick = secid, name, pinyin, true, 0.01
	return in
}

// cnStock is an A share, or an index, of Shanghai (SSE) or Shenzhen (SZSE):
// Eastmoney's 1.600795 or 0.000001.
func cnStock(ex, code string) Instrument {
	in := Instrument{ID: ex + ":" + code, Code: code, Ticker: "1." + code, Tick: 0.01, Loc: shanghai, Opens: hm(9, 30), Venue: "SSE"}
	in.Index = ex == "SSE" && strings.HasPrefix(code, "000") || ex == "SZSE" && strings.HasPrefix(code, "399")
	if ex == "SZSE" {
		in.Ticker, in.Venue = "0."+code, "SZSE"
	}
	return in
}

// hkStock is a Hong Kong share, Eastmoney's 116.00700.
func hkStock(code string) Instrument {
	return Instrument{ID: "HKEX:" + code, Code: code, Ticker: "116." + code, Tick: 0.001, Loc: hongKong, Opens: hm(9, 30), Venue: "HKEX"}
}

// krStock is a share of Korea's main board, Yahoo's 000660.KS. Its prices
// step by won.
func krStock(code string) Instrument {
	return Instrument{ID: "KRX:" + code, Code: code, Ticker: code + ".KS", Tick: 1, Loc: seoul, Opens: hm(9, 0),
		Delay: 20 * time.Minute, Venue: "KRX"}
}

// jpStock is a share (or a fund) of the Tokyo Stock Exchange, Yahoo's
// 7203.T; its code four digits, or since 2024 letters among them (130A).
// Its prices step by 0.1 yen at the finest.
func jpStock(code string) Instrument {
	return Instrument{ID: "TSE:" + code, Code: code, Ticker: code + ".T", Tick: 0.1, Loc: tokyo, Opens: hm(9, 0),
		Delay: 20 * time.Minute, Venue: "TSE"}
}

// b3Stock is a share, a unit or a BDR of Brazil's B3, Yahoo's PETR4.SA,
// 15 minutes late.
func b3Stock(code string) Instrument {
	return Instrument{ID: "BMFBOVESPA:" + code, Code: code, Ticker: code + ".SA", Tick: 0.01, Loc: saoPaulo, Opens: hm(10, 0),
		Delay: 15 * time.Minute, Venue: "B3"}
}

// b3Code is whether code is a B3 ticker: four letters or digits, the first a
// letter (PETR, B3SA), then the class: 3 an ordinary share, 4 to 8 the
// preferred, 11 a unit or a fund, 31 to 39 a BDR.
func b3Code(code string) bool {
	if len(code) < 5 || len(code) > 6 || code[0] < 'A' || code[0] > 'Z' ||
		strings.ContainsFunc(code[:4], func(r rune) bool { return r > 0x7f || !isAlnumUpper(byte(r)) }) {
		return false
	}
	switch code[4:] {
	case "3", "4", "5", "6", "7", "8", "11", "31", "32", "33", "34", "35", "39":
		return true
	}
	return false
}

// B3Share is the B3 share a search for q (petr4, VALE3) names, if q is a
// B3 ticker.
func B3Share(q string) (Instrument, bool) {
	code := strings.ToUpper(strings.TrimSpace(q))
	if !b3Code(code) {
		return Instrument{}, false
	}
	return b3Stock(code), true
}

// inStock is a share (or a fund) of India's National Stock Exchange,
// Yahoo's RELIANCE.NS, as it trades. Its prices step by a paisa at the
// finest.
func inStock(code string) Instrument {
	return Instrument{ID: "NSE:" + code, Code: code, Ticker: code + ".NS", Tick: 0.01, Loc: kolkata, Opens: hm(9, 15), Venue: "NSE"}
}

// inIndex is an index of the NSE's, or the Bombay Stock Exchange's Sensex,
// which Yahoo has 15 minutes late.
func inIndex(ex, code, ticker, name string) Instrument {
	in := inStock(code)
	in.ID, in.Ticker, in.Name, in.Pinyin, in.Index = ex+":"+code, ticker, name, "yin du", true
	if ex == "BSE" {
		in.Delay, in.Venue = 15*time.Minute, "BSE"
	}
	return in
}

// inCode is whether code can be an Indian share's: capitals and digits,
// with & and - inside (M&M, BAJAJ-AUTO).
func inCode(code string) bool {
	return code != "" && len(code) <= 20 && isAlnumUpper(code[0]) &&
		!strings.ContainsFunc(code, func(r rune) bool { return r > 0x7f || !isAlnumUpper(byte(r)) && r != '&' && r != '-' })
}

func isAlnumUpper(b byte) bool { return b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' }

// listedOf is the market id names among these.
func listedOf(id string) (Instrument, bool) {
	if i := slices.IndexFunc(Indices, func(in Instrument) bool { return in.ID == id }); i >= 0 {
		return Indices[i], true
	}
	ex, code, _ := strings.Cut(id, ":")
	switch {
	case ex == "SSE" && digits(code, 6), ex == "SZSE" && digits(code, 6) && strings.ContainsAny(code[:1], "0123"):
		return cnStock(ex, code), true
	case ex == "HKEX" && digits(code, 5):
		return hkStock(code), true
	case ex == "KRX" && digits(code, 6):
		return krStock(code), true
	case ex == "TSE" && len(code) == 4 && code[0] >= '1' && code[0] <= '9' && strings.Trim(code, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") == "":
		return jpStock(code), true
	case ex == "NSE" && inCode(code):
		return inStock(code), true
	case ex == "BMFBOVESPA" && b3Code(code):
		return b3Stock(code), true
	case ex == "PSX" && psxCode(code):
		return psxStock(code), true
	case ex == "MOEX" && moexCode(code):
		return moexStock(code), true
	case (ex == "TWSE" || ex == "TPEX") && twCode(code):
		return twStock(ex, code), true
	case ex == "TADAWUL" && tadawulCode(code):
		return tadawulStock(code), true
	case ex == "DSEBD" && dseCode(code):
		if i := slices.IndexFunc(Dhaka, func(in Instrument) bool { return in.Code == code }); i >= 0 {
			return Dhaka[i], true
		}
		return dseStock(code), true
	}
	return euOf(id)
}

func digits(s string, n int) bool {
	return len(s) == n && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

// IsEastmoney is whether Tiko's name for a market is one Eastmoney has
// the bars of: an A share's, a Hong Kong share's, or one of their indices.
func IsEastmoney(id string) bool {
	return strings.HasPrefix(id, "SSE:") || strings.HasPrefix(id, "SZSE:") || strings.HasPrefix(id, "HKEX:")
}

// IsListed is whether a market is one of an exchange's, a future, a stock
// or an index, rather than Binance's.
func IsListed(id string) bool {
	return IsYahoo(id) || IsEastmoney(id) || IsCnFuture(id) || IsPSX(id) || IsMOEX(id) || IsTadawul(id) || IsDSE(id) || IsCryptoCap(id) || IsHistory(id)
}

// session is when a market trades on a day, from its open: the morning's and
// the afternoon's, as times of day on its exchange's clock.
type session struct{ open, close time.Duration }

// sessions are the parts of in's trading day: A shares break for lunch from
// 11:30 to 13:00, Hong Kong's from 12:00, Tokyo's from 11:30 to 12:30 and
// closes at 15:30; India's trades from 9:15 to 15:30 straight, Pakistan's
// from 9:30 to 15:30 (a Friday's: DayMinutes); a currency pair trades the
// whole day; Europe's exchanges straight from their open to their close.
func (in Instrument) sessions() []session {
	switch {
	case IsCnFuture(in.ID):
		return in.cnSessions()
	case in.Spot > 0:
		return []session{{in.Opens, in.Opens + in.Spot}}
	case in.FX:
		return []session{{0, 24 * time.Hour}}
	case in.Closes > 0:
		return []session{{in.Opens, in.Closes}}
	case in.Loc == shanghai:
		return []session{{hm(9, 30), hm(11, 30)}, {hm(13, 0), hm(15, 0)}}
	case in.Loc == hongKong:
		return []session{{hm(9, 30), hm(12, 0)}, {hm(13, 0), hm(16, 0)}}
	case in.Loc == tokyo:
		return []session{{hm(9, 0), hm(11, 30)}, {hm(12, 30), hm(15, 30)}}
	case in.Loc == kolkata:
		return []session{{hm(9, 15), hm(15, 30)}}
	case in.Loc == karachi:
		return psxSessions(time.Monday)
	}
	return nil
}

// DayMinutes is how many minutes in trades on the day holding t (Unix ms):
// the PSX's Friday breaks for the prayers, MOEX trades shorter at the
// weekend; every other market its Minutes.
func (in Instrument) DayMinutes(t int64) int {
	var parts []session
	switch in.Loc {
	case karachi:
		parts = psxSessions(time.UnixMilli(t).In(karachi).Weekday())
	case moscow:
		parts = moexSessions(time.UnixMilli(t).In(moscow).Weekday())
	default:
		return in.Minutes()
	}
	var d time.Duration
	for _, s := range parts {
		d += s.close - s.open
	}
	return int(d / time.Minute)
}

// Minutes is how long in's trading day is: A shares' 240 minutes, Hong
// Kong's 330, a US stock's regular 390, a currency pair's 1440; 0 where
// Tiko does not know it.
func (in Instrument) Minutes() int {
	if in.Loc == nil && !in.Future && !in.Index && in.Spot == 0 {
		return 390
	}
	var d time.Duration
	for _, s := range in.sessions() {
		d += s.close - s.open
	}
	return int(d / time.Minute)
}

// starts are the times of day in's bars of step begin: step from each part's
// open, the last of a part shorter (Hong Kong's hour from 11:30, which ends
// at noon); every nth of them begins a bar of n (4 hours of four hours).
func (in Instrument) starts(step time.Duration, n int) []time.Duration {
	var out []time.Duration
	for _, s := range in.sessions() {
		for t := s.open; t < s.close; t += step {
			out = append(out, t)
		}
	}
	var every []time.Duration
	for i := 0; i < len(out); i += n {
		every = append(every, out[i])
	}
	return every
}
