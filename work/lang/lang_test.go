package lang

import "testing"

func TestEnglishOnly(t *testing.T) {
	Set("zh-Hans")
	if Shown() != "en" || Chinese() || Traditional() || RightToLeft() {
		t.Fatalf("expected English-only mode, got %q", Shown())
	}
	if got := T("Scales|drawing"); got != "Scales" {
		t.Fatalf("T disambiguation = %q, want Scales", got)
	}
	if got := F("%d bars · %s", -20, "3h"); got != "-20 bars · 3h" {
		t.Fatalf("F = %q", got)
	}
	if got := Signed("-1.5%"); got != "-1.5%" {
		t.Fatalf("Signed = %q", got)
	}
}
