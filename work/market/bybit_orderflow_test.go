package market

import (
	"testing"
)

func TestParseBybitTradesAndRecent(t *testing.T) {
	raw := []byte(`[
		{"T":1700000000100,"s":"BTCUSDT","S":"Buy","v":"0.25","p":"90000.5","seq":101},
		{"T":1700000000100,"s":"BTCUSDT","S":"Sell","v":"0.50","p":"90000.0","seq":102},
		{"T":1700000000200,"s":"BTCUSDT","S":"Buy","v":"0","p":"90001.0","seq":103},
		{"time":"1700000000300","side":"Sell","size":"1.2","price":"89999.5","execId":"555"}
	]`)
	trades, err := parseBybitTrades(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(trades) != 3 {
		t.Fatalf("got %d trades, want 3 (zero-qty row dropped): %+v", len(trades), trades)
	}
	if !trades[0].Buy || trades[0].Price != 90000.5 || trades[0].Qty != 0.25 || trades[0].ID != 101 {
		t.Fatalf("unexpected trade[0]: %+v", trades[0])
	}
	if trades[1].Buy || trades[1].Qty != 0.50 || trades[1].ID != 102 {
		t.Fatalf("unexpected trade[1]: %+v", trades[1])
	}
	if trades[2].Buy || trades[2].Price != 89999.5 || trades[2].Qty != 1.2 || trades[2].ID != 555 {
		t.Fatalf("unexpected trade[2]: %+v", trades[2])
	}
}

func TestApplyBybitBookSnapshotAndDelta(t *testing.T) {
	snap := []byte(`{"s":"BTCUSDT","b":[["90000","1.5"],["89999","2.0"]],"a":[["90001","1.0"],["90002","3.0"]],"u":10,"seq":100}`)
	b, ok, err := applyBybitBookMsg(nil, "snapshot", snap)
	if err != nil || !ok || len(b.Bids) != 2 || len(b.Asks) != 2 || b.ID != 100 {
		t.Fatalf("snapshot failed: b=%+v ok=%v err=%v", b, ok, err)
	}
	delta := []byte(`{"s":"BTCUSDT","b":[["90000","0"],["89998","4.0"]],"a":[["90001","2.5"]],"u":11,"seq":101}`)
	b, ok, err = applyBybitBookMsg(b, "delta", delta)
	if err != nil || !ok || b.ID != 101 {
		t.Fatalf("delta failed: b=%+v ok=%v err=%v", b, ok, err)
	}
	if _, exists := b.Bids[90000]; exists {
		t.Fatal("zero-qty bid level should be removed")
	}
	if b.Bids[89998] != 4.0 || b.Asks[90001] != 2.5 {
		t.Fatalf("delta levels wrong: bids=%v asks=%v", b.Bids, b.Asks)
	}
	// Re-snapshot resets previous state.
	snap2 := []byte(`{"s":"BTCUSDT","b":[["91000","1.0"]],"a":[["91001","1.0"]],"u":1,"seq":200}`)
	b, ok, err = applyBybitBookMsg(b, "snapshot", snap2)
	if err != nil || !ok || len(b.Bids) != 1 || b.Bids[91000] != 1.0 || b.ID != 200 {
		t.Fatalf("re-snapshot did not reset book: b=%+v ok=%v err=%v", b, ok, err)
	}
}
