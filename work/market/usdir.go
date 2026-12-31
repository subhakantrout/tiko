package market

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// The search finds US stocks and ETFs on the computer, without asking anyone
// as one types: Nasdaq lists every security traded on its market, NYSE's,
// Arca's and Cboe's listings too, about 11,000 once warrants, units, rights
// and preferred shares are left out. The list is a megabyte, published every
// day; Tiko keeps it a week.
const usListURL = "https://www.nasdaqtrader.com/dynamic/SymDir/nasdaqtraded.txt"

// USList downloads Nasdaq's list, for ParseUSList.
func USList(ctx context.Context, c *http.Client) ([]byte, error) {
	body, err := get(ctx, c, usListURL)
	if err != nil {
		return nil, fmt.Errorf("nasdaq list: %w", err)
	}
	if _, err := ParseUSList(body); err != nil {
		return nil, fmt.Errorf("nasdaq list: %w", err)
	}
	return body, nil
}

// ParseUSList reads Nasdaq's list into markets as Tiko names them
// ("US:BRK-B": Yahoo writes the class after a dash), with the popular ones
// marked (Popular), and adds the popular ones it lacks.
func ParseUSList(data []byte) ([]Instrument, error) {
	// One string for the whole list, cut in place: what is kept is copied
	// out of it below, so that the list (1 MB) does not stay behind it.
	text := string(data)
	head, rest, _ := strings.Cut(text, "\n")
	if rest == "" || !strings.HasPrefix(head, "Nasdaq Traded|Symbol|Security Name|") {
		return nil, errors.New("not Nasdaq's list of symbols")
	}
	at := make(map[string]int)
	out := make([]Instrument, 0, strings.Count(rest, "\n")+1+len(Popular))
	for l := range strings.Lines(rest) {
		var f [8]string
		n := 0
		for field := range strings.SplitSeq(strings.TrimRight(l, "\r\n"), "|") {
			f[n] = field
			n++
			if n == len(f) {
				break
			}
		}
		if n < len(f) || f[7] == "Y" { // a test issue
			continue
		}
		code, name := f[1], f[2]
		if !usCode(code) || other(code, name) {
			continue
		}
		code = strings.ReplaceAll(code, ".", "-")
		if _, seen := at[code]; seen {
			continue
		}
		record := "US:" + code + shortName(name)
		id := record[:3+len(code)]
		code = id[3:]
		at[code] = len(out)
		out = append(out, Instrument{ID: id, Code: code, Ticker: code, Tick: 0.01, Name: record[len(id):]})
	}
	if len(out) < 1000 {
		return nil, fmt.Errorf("only %d symbols", len(out))
	}
	return withPopular(out, at), nil
}

// WithPopular marks the popular markets in list and adds those it lacks.
func WithPopular(list []Instrument) []Instrument {
	at := map[string]int{}
	for i, in := range list {
		at[in.Code] = i
	}
	return withPopular(list, at)
}

func withPopular(list []Instrument, at map[string]int) []Instrument {
	for r, p := range Popular {
		i, ok := at[p.Code]
		if !ok {
			list = append(list, Instrument{ID: "US:" + p.Code, Code: p.Code, Ticker: p.Code, Tick: 0.01})
			i = len(list) - 1
		}
		list[i].Alias, list[i].Pinyin, list[i].Rank = p.Zh, p.Py, r+1
	}
	return list
}

// usCode is whether code is a stock's or an ETF's, BRK.B's class and all,
// not a preferred share's (ABR$D) or a when-issued one's.
func usCode(code string) bool {
	if code == "" || strings.Count(code, ".") > 1 {
		return false
	}
	return !strings.ContainsFunc(code, func(r rune) bool { return (r < 'A' || r > 'Z') && r != '.' })
}

// other is whether a security is a warrant, a unit or a right, by its code
// (ACME.W, ACME.U, ACME.RT) or its name: things the search would bury the
// stocks under.
func other(code, name string) bool {
	if _, class, ok := strings.Cut(code, "."); ok && strings.ContainsAny(class[:1], "WUR") {
		return true
	}
	var last string
	for x := range strings.FieldsFuncSeq(strings.ToLower(name), func(r rune) bool { return r == ' ' || r == ',' || r == '-' }) {
		last = x
		if x == "warrant" || x == "warrants" || x == "unit" || x == "units" {
			return true
		}
	}
	return last == "" || last == "right" || last == "rights"
}

// shortName drops what Nasdaq's names say after the company: "Meta
// Platforms, Inc. - Class A Common Stock" is "Meta Platforms, Inc.".
func shortName(name string) string {
	if i := strings.Index(name, " - "); i > 0 {
		name = name[:i]
	}
	for _, s := range []string{" New Common", " Common Stock", " Common stock", " Common Shares", " Ordinary Shares", " Ordinary Share", " American Depositary", " American depositary", " Capital Stock"} {
		if i := strings.Index(name, s); i > 0 {
			name = name[:i]
		}
	}
	return strings.TrimRight(strings.Join(strings.Fields(name), " "), " ,")
}

// Popular are the US stocks and ETFs looked up most, by people in China not
// least, with common English names so the search puts them first among
// matching US tickers and ETFs.
var Popular = []struct{ Code, Zh, Py string }{
	{"NVDA", "Nvidia", ""}, {"TSLA", "Tesla", ""}, {"AAPL", "Apple", ""}, {"SPY", "S&P 500 ETF", ""}, {"QQQ", "Nasdaq 100 ETF", ""},
	{"MSFT", "Microsoft", ""}, {"AMZN", "Amazon", ""}, {"META", "Meta", ""}, {"GOOGL", "Alphabet Google", ""}, {"GOOG", "Alphabet Google C", ""},
	{"AMD", "AMD", ""}, {"AVGO", "Broadcom", ""}, {"TSM", "TSMC", ""}, {"PLTR", "Palantir", ""}, {"MSTR", "Strategy MicroStrategy", ""},
	{"COIN", "Coinbase", ""}, {"NFLX", "Netflix", ""}, {"BABA", "Alibaba", ""}, {"PDD", "PDD Holdings", ""}, {"JD", "JD.com", ""},
	{"BIDU", "Baidu", ""}, {"NIO", "NIO", ""}, {"LI", "Li Auto", ""}, {"XPEV", "XPeng", ""}, {"BILI", "Bilibili", ""},
	{"NTES", "NetEase", ""}, {"TME", "Tencent Music", ""}, {"FUTU", "Futu", ""}, {"TCOM", "Trip.com", ""}, {"BEKE", "KE Holdings", ""},
	{"ZTO", "ZTO Express", ""}, {"YUMC", "Yum China", ""}, {"BRK-B", "Berkshire Hathaway", ""}, {"JPM", "JPMorgan Chase", ""}, {"V", "Visa", ""},
	{"MA", "Mastercard", ""}, {"LLY", "Eli Lilly", ""}, {"UNH", "UnitedHealth", ""}, {"XOM", "Exxon Mobil", ""}, {"WMT", "Walmart", ""},
	{"COST", "Costco", ""}, {"INTC", "Intel", ""}, {"ORCL", "Oracle", ""}, {"QCOM", "Qualcomm", ""}, {"MU", "Micron", ""},
	{"ARM", "Arm Holdings", ""}, {"SMCI", "Super Micro", ""}, {"ASML", "ASML Holding", ""}, {"CRM", "Salesforce", ""}, {"ADBE", "Adobe", ""},
	{"HOOD", "Robinhood", ""}, {"UBER", "Uber", ""}, {"ABNB", "Airbnb", ""}, {"DIS", "Disney", ""}, {"NKE", "Nike", ""},
	{"KO", "Coca-Cola", ""}, {"PEP", "PepsiCo", ""}, {"MCD", "McDonald's", ""}, {"SBUX", "Starbucks", ""}, {"BA", "Boeing", ""},
	{"GS", "Goldman Sachs", ""}, {"MS", "Morgan Stanley", ""}, {"BAC", "Bank of America", ""}, {"C", "Citigroup", ""}, {"PYPL", "PayPal", ""},
	{"F", "Ford", ""}, {"GM", "General Motors", ""}, {"RIVN", "Rivian", ""}, {"SOFI", "SoFi", ""}, {"CRWD", "CrowdStrike", ""},
	{"VOO", "Vanguard S&P 500 ETF", ""}, {"IWM", "Russell 2000 ETF", ""}, {"DIA", "Dow Jones ETF", ""}, {"TQQQ", "3x Long Nasdaq ETF", ""}, {"SQQQ", "3x Short Nasdaq ETF", ""},
	{"SOXL", "3x Long Semiconductor ETF", ""}, {"SOXS", "3x Short Semiconductor ETF", ""}, {"SMH", "Semiconductor ETF", ""}, {"ARKK", "ARK Innovation ETF", ""}, {"GLD", "Gold ETF", ""},
	{"SLV", "Silver ETF", ""}, {"TLT", "20Y Treasury ETF", ""}, {"UVXY", "Volatility VIX ETF", ""}, {"KWEB", "China Internet ETF", ""}, {"FXI", "China Large-Cap ETF", ""},
	{"YINN", "3x Long China ETF", ""}, {"IBIT", "Bitcoin Spot ETF", ""}, {"ETHA", "Ethereum Spot ETF", ""}, {"XLK", "Tech Sector ETF", ""}, {"XLF", "Financials Sector ETF", ""},
	{"XLE", "Energy Sector ETF", ""}, {"SNDK", "SanDisk", ""}, {"SKHY", "SK Hynix", ""}, {"WDC", "Western Digital", ""}, {"STX", "Seagate", ""},
}

// PopularOnly is the popular markets alone, for the search until the list
// is in.
func PopularOnly() []Instrument { return WithPopular(nil) }
