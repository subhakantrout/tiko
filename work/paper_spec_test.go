package main

import (
	"math"
	"testing"
)

func TestPaperSymbolSpecsAndPlaceQty(t *testing.T) {
	a := testAppFrom(defaultSettings())

	cases := []struct {
		sym      string
		badge    string
		unit     string
		contract float64
		tickLbl  string
	}{
		{"MT5:GOLD", "MT5 METAL", "lot", 100, "Tick"},
		{"FX:EURUSD", "FOREX", "lot", 100000, "Pip"},
		{"FX:USDJPY", "FOREX", "lot", 100000, "Pip"},
		{"CME:GC", "FUTURES", "ct", 100, "Tick"},
		{"CME:NQ", "FUTURES", "ct", 20, "Tick"},
		{"GATE:XAU_USDT.P", "PERP", "XAU", 1, "Tick"},
		{"US:AAPL", "STOCK", "sh", 1, "Tick"},
		{"NSE:NIFTY", "INDEX", "unit", 1, "Tick"},
	}
	for _, tc := range cases {
		sp := a.paperSpecOf(tc.sym)
		if sp.Badge != tc.badge || sp.Unit != tc.unit || math.Abs(sp.ContractSize-tc.contract) > 1e-9 || sp.TickLabel != tc.tickLbl {
			t.Errorf("%s spec = %+v, want badge=%s unit=%s contract=%g tickLbl=%s",
				tc.sym, sp, tc.badge, tc.unit, tc.contract, tc.tickLbl)
		}
	}

	// Verify exact fixed-unit order placement (e.g. 0.10 lot GOLD = 10 oz).
	acct := newPaperAccount(10000, 10)
	if !acct.placeQty("MT5:GOLD", orderLimit, 1, 10, 3500, 3550, 1) {
		t.Fatal("placeQty 0.10 lot GOLD should succeed with 10x leverage")
	}
	if len(acct.Orders) != 1 || acct.Orders[0].Qty != 10 {
		t.Fatalf("unexpected orders: %+v", acct.Orders)
	}
	// Oversized order exceeding buying power must fail cleanly.
	if acct.placeQty("MT5:GOLD", orderLimit, 1, 100, 3500, 3550, 2) {
		t.Fatal("placeQty 1.00 lot GOLD ($350k notional) should fail on $100k buying power")
	}
}
