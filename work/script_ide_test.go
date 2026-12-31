package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/pine"
)

func TestPineTemplatesCompile(t *testing.T) {
	for _, tpl := range pineTemplates {
		s, err := pine.Compile(tpl.en)
		if err != nil {
			t.Errorf("template %s failed to compile: %v", tpl.id, err)
			continue
		}
		if s.Title == "" {
			t.Errorf("template %s has empty title", tpl.id)
		}
	}
}

func TestPineFormatterAndCompletions(t *testing.T) {
	raw := "//@version=6\r\nindicator(\"Fmt\", overlay = true)   \r\n\t\r\n\r\n\r\nif close > open  \r\n\tx = close\t\r\nplot(close)\r\n\r\n"
	got := formatPine(raw)
	if strings.Contains(got, "\r") || strings.Contains(got, "\t") || strings.Contains(got, "   \n") {
		t.Fatalf("unexpected formatting artifacts: %q", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("missing trailing newline: %q", got)
	}
	sample := "//@version=6\nindicator(\"Local\")\ntype Pivot\n    float p\nenum Dir\n    up\nmethod twice(Pivot pv) => pv.p * 2\nmyHelper(x) => x + 1\nmyFactor = 2.0\nplot(myFactor)\n"
	items := completionsFor(sample, "my")
	foundFn, foundVar := false, false
	for _, it := range items {
		if it.Label == "myHelper" {
			foundFn = true
		}
		if it.Label == "myFactor" {
			foundVar = true
		}
	}
	if !foundFn || !foundVar {
		t.Fatalf("expected local completions (fn=%v var=%v), got %+v", foundFn, foundVar, items)
	}
	_, _, w := wordAtOffset("plot(ta.ema(close, 9))", 8)
	if w != "ta.ema" {
		t.Fatalf("wordAtOffset got %q, want ta.ema", w)
	}
}

func TestPineIDEDockTabsAndDrawers(t *testing.T) {
	a, _ := customApp(t)
	tt := newTester(a, true)
	defer tt.Close()

	// Open docked Pine Editor via Alt+E shortcut.
	tt.Key(ui.Alt, ui.KeyE)
	tt.Frame()
	if a.ed == nil || !a.ed.docked {
		t.Fatalf("Alt+E did not open docked Pine Editor: %+v", a.ed)
	}

	// Open a built-in script read-only, then clone it into an editable tab.
	a.openBuiltinTab(a.ed, "supertrend", "SuperTrend")
	tt.Frame()
	if !a.ed.cur().readOnly || !strings.HasPrefix(a.ed.key, "builtin:") {
		t.Fatalf("expected read-only built-in tab, got %+v", a.ed.cur())
	}
	click(t, tt, lang.T("Clone to my scripts"))
	if a.ed.cur().readOnly || len(a.ed.tabs) != 3 {
		t.Fatalf("clone failed: readOnly=%v tabs=%d", a.ed.cur().readOnly, len(a.ed.tabs))
	}

	// Jump to a compile error line from the Problems drawer.
	a.ed.st.Buffer.Set("//@version=6\nindicator(\"Bad\")\nplot(ta.rsi(close, 14)\n")
	a.ed.drawerOpen, a.ed.drawerTab = true, "problems"
	a.ed.rev++
	tt.Frame()
	tt.Frame()
	click(t, tt, lang.F("Line %d", 3))
	if pos := a.ed.st.CursorPos(); pos.Line != 2 {
		t.Fatalf("expected cursor on line 3 (idx 2), got %+v", pos)
	}

	// Insert a built-in function from the Reference drawer.
	a.ed.st.Buffer.Set("")
	a.ed.drawerTab = "reference"
	a.ed.refQuery = "ta.ema"
	a.ed.rev++
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("ta.ema"); !ok {
		t.Fatalf("reference drawer did not show ta.ema; texts=%v", tt.Texts())
	}
	click(t, tt, "ta.ema")
	if !strings.Contains(a.ed.st.Buffer.String(), "ta.ema(") {
		t.Fatalf("expected ta.ema( inserted, got %q", a.ed.st.Buffer.String())
	}

	// Toggle Maximize and Float/Dock cleanly without losing tabs.
	click(t, tt, lang.T("Maximize"))
	if !a.ed.maximized {
		t.Fatal("expected maximized state")
	}
	click(t, tt, lang.T("Restore"))
	if a.ed.maximized {
		t.Fatal("expected restored state")
	}
	click(t, tt, lang.T("Pop out"))
	if a.ed.docked {
		t.Fatal("expected floating dialog mode")
	}
	click(t, tt, lang.T("Dock to bottom"))
	if !a.ed.docked {
		t.Fatal("expected docked mode")
	}
}

func TestPineIDEConsoleShowsLogs(t *testing.T) {
	a, dir := customApp(t)
	src := "//@version=6\nindicator(\"Logger\", overlay = true)\nif barstate.islast\n    log.info(\"hello pine\")\n    log.warning(\"watch out\")\nplot(close)\n"
	write(t, filepath.Join(dir, "Logger.pine"), src)
	files, _ := readScripts(dir, nil)
	a.takeScripts(files, true)
	k, _ := kindOf("pine:Logger")
	a.addIndicator(k)
	tt := newTester(a, true)
	defer tt.Close()

	a.openEditor("pine:Logger", "")
	a.ed.drawerOpen, a.ed.drawerTab = true, "console"
	a.ed.rev++
	tt.Frame()
	tt.Frame()

	if !tt.HasText("hello pine") || !tt.HasText("watch out") {
		t.Fatalf("expected live console logs in %v", tt.Texts())
	}
	click(t, tt, "WARN")
	if tt.HasText("hello pine") || !tt.HasText("watch out") {
		t.Fatalf("WARN filter failed in %v", tt.Texts())
	}
	click(t, tt, lang.T("Clear console"))
	if tt.HasText("watch out") {
		t.Fatalf("clear button did not clear console logs: %v", tt.Texts())
	}
}
