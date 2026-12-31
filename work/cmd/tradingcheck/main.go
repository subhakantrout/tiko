// Command tradingcheck records authenticated read-only exchange integration checks.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"candle/lang"
	"candle/market"
	"candle/secret"
	"candle/trading"
)

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Data   any    `json:"data,omitempty"`
}
type accountReport struct {
	ID, Name    string
	Exchange    trading.Exchange
	Market      trading.Market
	AccountMode string
	Demo        bool
	Checks      []check
}
type report struct {
	Started  string
	Finished string
	Scope    string
	Accounts []accountReport
}

func clean(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ", "`", "'").Replace(s)
}

func main() {
	base, _ := os.UserConfigDir()
	accounts := flag.String("accounts", filepath.Join(base, "Tiko", "trading", "accounts.json"), "local credential store")
	out := flag.String("out", "trading-validation", "report path without extension")
	environment := flag.String("environment", "demo", "demo or real; all checks are read-only")
	symbol := flag.String("symbol", "BTCUSDT", "compact symbol for queries")
	flag.Parse()
	if *environment != "demo" && *environment != "real" {
		fmt.Fprintln(os.Stderr, "environment must be demo or real")
		os.Exit(2)
	}
	configs, err := trading.LoadConfigs(*accounts, secret.System(filepath.Dir(filepath.Dir(*accounts))))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not load local accounts:", err)
		os.Exit(1)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = market.SystemProxy
	h := &http.Client{Transport: tr, Timeout: 12 * time.Second}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		zone = time.UTC
	}
	r := report{Started: time.Now().In(zone).Format(time.RFC3339), Scope: "Authenticated read-only integration. No orders were placed, canceled, closed, or modified."}
	for _, cfg := range configs {
		if cfg.Demo != (*environment == "demo") {
			continue
		}
		a := accountReport{ID: trading.ProfileID(cfg), Name: cfg.Name, Exchange: cfg.Exchange, Market: cfg.Market, AccountMode: cfg.AccountMode, Demo: cfg.Demo}
		client, e := trading.NewClient(cfg, h)
		if e != nil {
			a.Checks = append(a.Checks, check{Name: lang.T("Configuration validation"), Status: "FAIL", Error: e.Error()})
			r.Accounts = append(r.Accounts, a)
			continue
		}
		native := *symbol
		if cfg.Exchange == trading.OKX {
			if !strings.HasSuffix(native, "USDT") {
				a.Checks = append(a.Checks, check{Name: lang.T("Symbol mapping"), Status: "FAIL", Error: "Use a USDT symbol"})
				r.Accounts = append(r.Accounts, a)
				continue
			}
			native = strings.TrimSuffix(native, "USDT") + "-USDT"
			if cfg.Market == trading.Perpetual {
				native += "-SWAP"
			}
		}
		call := func(name string, fn func(context.Context) (any, error)) {
			ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
			data, e := fn(ctx)
			cancel()
			c := check{Name: name, Status: "PASS", Data: data}
			if e != nil {
				c.Status = "FAIL"
				c.Error = e.Error()
				c.Data = nil
			}
			a.Checks = append(a.Checks, c)
			fmt.Printf("%s/%s %s: %s\n", cfg.Exchange, cfg.AccountMode, name, c.Status)
		}
		call(lang.T("Balances"), func(ctx context.Context) (any, error) { return client.Balances(ctx) })
		call(lang.T("Open orders including protection"), func(ctx context.Context) (any, error) { return client.Orders(ctx, native, false) })
		call(lang.T("Order history"), func(ctx context.Context) (any, error) { return client.Orders(ctx, native, true) })
		call(lang.T("Positions and unrealized PnL"), func(ctx context.Context) (any, error) { return client.Positions(ctx, native) })
		call(lang.T("Account leverage settings"), func(ctx context.Context) (any, error) { return client.AccountLeverages(ctx, native) })
		call(lang.T("Account position mode"), func(ctx context.Context) (any, error) { return client.PositionMode(ctx) })
		for _, name := range []string{lang.T("Market entry"), lang.T("Limit entry and cancellation"), lang.T("Flatten"), lang.T("Set TP/SL"), lang.T("Edit TP/SL")} {
			a.Checks = append(a.Checks, check{Name: name, Status: "NOT_RUN", Error: "Read-only run; live mutations require a separately bounded test plan. Demo execution requires demo credentials."})
		}
		r.Accounts = append(r.Accounts, a)
	}
	r.Finished = time.Now().In(zone).Format(time.RFC3339)
	if err := writeReport(*out, r); err != nil {
		fmt.Fprintln(os.Stderr, "Could not save test report")
		os.Exit(1)
	}
	fmt.Println("Reports written:", *out+".json", *out+".md")
}

func writeReport(path string, r report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".json", append(b, '\n'), 0o600); err != nil {
		return err
	}
	var md strings.Builder
	fmt.Fprintf(&md, lang.T("# Exchange account query integration report\n\nStarted: %s  \nFinished: %s\n\nOnly authenticated read-only queries ran. No orders were placed, canceled, closed, or modified.\n\n"), r.Started, r.Finished)
	if len(r.Accounts) == 0 {
		md.WriteString(lang.T("No saved accounts matched the selected environment.\n"))
	}
	for _, a := range r.Accounts {
		env := lang.T("Live account")
		if a.Demo {
			env = lang.T("Demo account")
		}
		fmt.Fprintf(&md, lang.T("## %s / %s / %s / %s\n\n| Check | Result | Detail |\n|---|---|---|\n"), clean(a.Name), a.Exchange, clean(a.AccountMode), env)
		for _, c := range a.Checks {
			fmt.Fprintf(&md, "| %s | %s | %s |\n", clean(c.Name), c.Status, clean(c.Error))
		}
		for _, c := range a.Checks {
			if c.Status == "PASS" && c.Data != nil {
				b, _ := json.MarshalIndent(c.Data, "", "  ")
				fmt.Fprintf(&md, lang.T("\n### %s response\n\n```json\n%s\n```\n"), clean(c.Name), b)
			}
		}
	}
	return os.WriteFile(path+".md", []byte(md.String()), 0o600)
}
