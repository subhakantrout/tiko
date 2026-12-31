package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// China's futures have seconds' bars once a 快期 account is confirmed, which
// opens Shinnytech's (TqSdk) to them: before, the menu leaves 5, 15 and 30
// seconds out and a chart opened at 15 seconds shows minutes; after, the
// menu offers them and the chart takes them (#113).
func TestCnFutureSecondsFollowTheAccount(t *testing.T) {
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(a, true)
	a.open("SHFE:au", "15s")
	tt.Frame()
	if a.interval != "1m" {
		t.Fatalf("with no account, opened at 15 seconds: showing %s", a.interval)
	}
	click(t, tt, "Change interval")
	if tt.HasText("15s") || tt.HasText("5s") || tt.HasText("30s") {
		t.Fatal("the menu offers seconds on a future with no account")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	openSettings(t, tt, "Data source")
	a.set.TqUser, a.set.TqPass = "me", "secret"
	click(t, tt, "OK")
	if !a.tq.HasLogin() {
		t.Fatal("确认 did not log TqSdk in")
	}
	click(t, tt, "Change interval")
	for _, s := range []string{"5s", "15s", "30s"} {
		if !tt.HasText(s) {
			t.Fatalf("no %s in the menu on a future with an account", s)
		}
	}
	click(t, tt, "30s")
	if a.interval != "30s" || a.symbol != "SHFE:au" {
		t.Fatalf("30秒 picked on SHFE:au: showing %s %s", a.symbol, a.interval)
	}
	a.open("SHFE:au2608", "5s")
	if a.interval != "5s" {
		t.Fatalf("a month opened at 5 seconds shows %s", a.interval)
	}
}
