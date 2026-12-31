package main

import (
	"strings"
	"testing"

	"candle/lang"
)

func TestDrawingAPISettingsInstructions(t *testing.T) {
	for _, tc := range []struct {
		language, drawingText string
	}{
		{"en", "discover and use every UI drawing tool"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			lang.Set(tc.language)
			t.Cleanup(func() { lang.Set("") })
			a := testApp()
			tt := newTester(a, true)
			a.openSettingsPage("Local API")
			tt.Frame()
			tt.Frame()
			if !strings.Contains(strings.Join(tt.Texts(), "\n"), tc.drawingText) {
				t.Fatalf("missing drawing instructions: %v", tt.Texts())
			}
			if !tt.HasText("/api/drawing/tools  /api/drawing") {
				t.Fatalf("missing drawing endpoints: %v", tt.Texts())
			}
			if !tt.HasText(lang.F("Tools: %s", mcpToolNames())) {
				t.Fatalf("missing MCP tool list: %v", tt.Texts())
			}
			click(t, tt, lang.T("Let AI change scripts"))
			if !a.set.AIScripts {
				t.Fatal("drawing instructions made the script permission control inaccessible")
			}
		})
	}
}
