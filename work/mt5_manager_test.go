package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"candle/market"
)

func TestMT5ManagerHelpers(t *testing.T) {
	a := testApp()
	if a.mt5Port() != 8765 {
		t.Fatalf("default mt5Port = %d, want 8765", a.mt5Port())
	}
	if p, ok := validateMT5PortInput(""); !ok || p != 8765 {
		t.Fatalf("blank port = (%d, %v)", p, ok)
	}
	if p, ok := validateMT5PortInput("9001"); !ok || p != 9001 {
		t.Fatalf("9001 port = (%d, %v)", p, ok)
	}
	if _, ok := validateMT5PortInput("80"); ok {
		t.Fatal("port 80 should be rejected")
	}
	if !a.mt5SamePath(`C:\Program Files\XM Global MT5\terminal64.exe`, `c:\program files\xm global mt5`) {
		t.Fatal("mt5SamePath should match exe against directory case-insensitively")
	}
	if a.mt5SamePath(`C:\Program Files\XM Global MT5\terminal64.exe`, `C:\Program Files\IC Markets MT5`) {
		t.Fatal("mt5SamePath matched different terminals")
	}

	a.mt5.discoverFn = func() []mt5Terminal {
		return []mt5Terminal{
			{Path: `C:\Program Files\XM Global MT5\terminal64.exe`, Name: "XM Global MT5", Running: true},
			{Path: `C:\Program Files\IC Markets MT5\terminal64.exe`, Name: "IC Markets MT5", Running: false},
		}
	}
	a.refreshMT5Terminals()
	a.set.MT5Path = `D:\Portable\FTMO MT5\terminal64.exe`
	opts := a.mt5TerminalOptions()
	if len(opts) != 4 || opts[0].key != "" || opts[1].label != "XM Global MT5 (Running)" || opts[3].label != "FTMO MT5" {
		t.Fatalf("mt5TerminalOptions = %+v", opts)
	}

	py, script, ok := findMT5Bridge()
	if !ok || py == "" || script == "" {
		t.Fatalf("findMT5Bridge = (%q, %q, %v), want bundled bridge", py, script, ok)
	}
}

func TestMT5StatusClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"connected":true,"name":"XM Global MT5","company":"XM Global Limited","path":"C:\\Program Files\\XM Global MT5","server_tz":"UTC+2/+3"}`))
	}))
	defer srv.Close()
	m := market.MT5{Base: srv.URL}
	st, err := m.Status(context.Background())
	if err != nil || !st.OK || !st.Connected || st.Company != "XM Global Limited" {
		t.Fatalf("Status = %+v, err = %v", st, err)
	}
}
