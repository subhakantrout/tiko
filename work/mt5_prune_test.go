package main

import (
	"slices"
	"testing"

	"candle/market"
)

func TestPruneMT5Watch(t *testing.T) {
	set := defaultSettings()
	set.Watch = []string{"MT5:GOLD", "MT5:XAUUSD", "BYBIT:BTCUSDT", "CME:GC"}
	set.WatchDecks = []watchDeck{{
		Name: "Metals",
		Groups: []watchGroup{{
			Name:    "Main",
			Symbols: []string{"MT5:GOLD", "MT5:XAUUSD", "MT5:EURUSD.raw", "CME:SI"},
		}},
	}}
	a := testAppFrom(set)
	a.quotes["MT5:XAUUSD"] = market.Ticker{Symbol: "MT5:XAUUSD", Last: 1}
	a.mt5.status = market.MT5Status{Connected: true, Company: "XM Global Limited"}

	// Empty catalog must never wipe watchlist symbols.
	if n := a.pruneMT5Watch(nil); n != 0 || len(a.set.Watch) != 4 {
		t.Fatalf("empty catalog pruned %d, watch=%v", n, a.set.Watch)
	}

	byID := map[string]int{"MT5:GOLD": 0, "MT5:EURUSD": 1}
	if n := a.pruneMT5Watch(byID); n != 2 {
		t.Fatalf("pruned %d, want 2 (XAUUSD + EURUSD.raw)", n)
	}
	if want := []string{"MT5:GOLD", "BYBIT:BTCUSDT", "CME:GC"}; !slices.Equal(a.set.Watch, want) {
		t.Fatalf("Watch = %v, want %v", a.set.Watch, want)
	}
	if want := []string{"MT5:GOLD", "CME:SI"}; !slices.Equal(a.set.WatchDecks[0].Groups[0].Symbols, want) {
		t.Fatalf("Deck symbols = %v, want %v", a.set.WatchDecks[0].Groups[0].Symbols, want)
	}
	if _, still := a.quotes["MT5:XAUUSD"]; still {
		t.Fatalf("stale quote for pruned MT5:XAUUSD remained")
	}
}
