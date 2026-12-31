package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"candle/lang"
	"candle/pine"
)

// Full Pine Script IDE: docked bottom panel (resizable + maximizable) or
// floating dialog, multi-tab scripts, live compile diagnostics, runtime
// error & log.info console, built-in Pine API reference, templates, built-in
// script viewer/cloner, formatter, rich completions, and hover signatures.

const (
	pineEditorDefaultH = 360
	pineEditorMinH     = 220
	pineDrawerDefaultH = 136
	pineFontMin        = 11
	pineFontMax        = 22
	pineFontDefault    = 13
)

type scriptTab struct {
	key        string // "pine:<name>", "builtin:<file>", or "" for unsaved
	title      string
	file       string // full path for custom scripts
	readOnly   bool
	st         *editor.State
	ver        uint64
	err        string // formatted compile error with line number
	compileErr error
	script     *pine.Script
	compileUs  int64
	saved      string
	arming     string
	armed      time.Time
	message    string
	wantFocus  bool
}

type scriptEditor struct {
	// Mirror fields kept synced to tabs[active] for compatibility with tests
	// and MCP locks.
	key      string
	st       *editor.State
	ver      uint64
	err      string
	script   *pine.Script
	saved    string
	armed    time.Time
	arming   string
	message  string
	fromList bool

	tabs       []*scriptTab
	active     int
	docked     bool
	maximized  bool
	height     float32
	fontSize   float32
	wrap       bool
	drawerOpen bool
	drawerTab  string // "problems", "console", "reference"
	drawerH    float32
	logLevel   string // "", "info", "warning", "error"
	logFilter  string
	logCleared int
	refNS      string
	refQuery   string
	rev        int
	newMenu    bool
	openMenu   bool
	moreMenu   bool
}

func (ed *scriptEditor) cur() *scriptTab {
	if ed == nil || len(ed.tabs) == 0 {
		return nil
	}
	if ed.active < 0 || ed.active >= len(ed.tabs) {
		ed.active = 0
	}
	return ed.tabs[ed.active]
}

func (ed *scriptEditor) syncActive() {
	tab := ed.cur()
	if tab == nil {
		return
	}
	ed.key = tab.key
	ed.st = tab.st
	ed.ver = tab.ver
	ed.err = tab.err
	ed.script = tab.script
	ed.saved = tab.saved
	ed.arming = tab.arming
	ed.armed = tab.armed
	ed.message = tab.message
}

func (ed *scriptEditor) hasScript(key string) bool {
	if ed == nil || key == "" {
		return false
	}
	for _, tab := range ed.tabs {
		if tab.key == key {
			return true
		}
	}
	return false
}

func (a *application) newScriptEditor(docked, fromList bool) *scriptEditor {
	return &scriptEditor{
		docked:     docked,
		fromList:   fromList,
		height:     pineEditorDefaultH,
		fontSize:   pineFontDefault,
		wrap:       true,
		drawerOpen: true,
		drawerTab:  "problems",
		drawerH:    pineDrawerDefaultH,
	}
}

func (a *application) makeEditorTab(ed *scriptEditor, key, title, file, src string, readOnly bool) *scriptTab {
	buf := editor.NewBuffer(src)
	buf.SetLanguage(pineLanguage)
	tab := &scriptTab{
		key:      key,
		title:    title,
		file:     file,
		readOnly: readOnly,
		saved:    src,
		ver:      ^uint64(0),
	}
	if key == "" {
		tab.saved = ""
	}
	st := &editor.State{
		Buffer:          buf,
		Label:           lang.T("Pine code"),
		Font:            editor.Font{Size: ed.fontSize},
		TabSize:         4,
		Indent:          editor.IndentSpaces,
		SoftWrap:        ed.wrap,
		LineNumbers:     editor.LineNumbersOn,
		BracketColors:   true,
		KeepFoldMarkers: true,
		SmoothCaret:     true,
		ReadOnly:        readOnly,
		NoScrollPastEnd: true,
	}
	st.OnCompletion = func(r editor.CompletionRequest) {
		st.ShowCompletions(r.Offset-len(r.Prefix), completionsFor(buf.String(), r.Prefix))
	}
	st.OnHover = func(r editor.HoverRequest) {
		src := buf.String()
		start, end, word := wordAtOffset(src, r.Offset)
		if word == "" {
			return
		}
		if it, ok := pineRefMapOnce()[word]; ok {
			doc := it.sig
			if doc == "" {
				doc = it.name + " (" + it.ns + ")"
			}
			st.ShowHover(start, end, doc, nil)
		}
	}
	st.OnInput = func(ev editor.InputEvent) bool {
		if ev.Kind != editor.InputKeyDown {
			return false
		}
		cmdMod := ev.Mods&(ui.Cmd|ui.Ctrl) != 0
		shift := ev.Mods&ui.Shift != 0
		switch {
		case cmdMod && !shift && ev.Key == ui.KeyS:
			if !tab.readOnly {
				a.saveTab(ed, tab, false)
			}
			return true
		case cmdMod && !shift && ev.Key == ui.KeyEnter:
			if !tab.readOnly {
				a.saveAndApplyTab(ed, tab, false)
			}
			return true
		case cmdMod && shift && ev.Key == ui.KeyF:
			if !tab.readOnly {
				a.formatTab(ed, tab)
			}
			return true
		}
		return false
	}
	tab.st = st
	tab.check()
	return tab
}

func (a *application) addTabToEditor(ed *scriptEditor, tab *scriptTab) {
	ed.tabs = append(ed.tabs, tab)
	ed.active = len(ed.tabs) - 1
	ed.syncActive()
	ed.rev++
}

func (a *application) switchEditorTab(ed *scriptEditor, idx int) {
	if idx < 0 || idx >= len(ed.tabs) {
		return
	}
	ed.active = idx
	ed.logCleared = 0
	ed.syncActive()
	ed.rev++
	a.publishUI()
}

// openEditor opens the script keyed key, or a new one holding src.
func (a *application) openEditor(key, src string) {
	defer a.publishUI()
	fromList := a.indList
	file, title := "", lang.T("Untitled")
	if k := customs[key]; k != nil && k.custom != "" {
		data, err := os.ReadFile(k.custom)
		if err != nil {
			a.notify(lang.F("Cannot read %s: %s", filepath.Base(k.custom), err.Error()), "")
			return
		}
		src = string(data)
		file = k.custom
		title = filepath.Base(k.custom)
	} else {
		key = ""
	}
	if a.ed == nil {
		a.ed = a.newScriptEditor(!fromList, fromList)
	} else if fromList {
		a.ed.fromList = true
	}
	if key != "" {
		for i, tab := range a.ed.tabs {
			if tab.key == key {
				a.ed.active = i
				a.ed.syncActive()
				a.ed.rev++
				a.indList = false
				return
			}
		}
	}
	tab := a.makeEditorTab(a.ed, key, title, file, src, false)
	tab.wantFocus = true
	a.addTabToEditor(a.ed, tab)
	a.indList = false
}

// openPineEditor opens (or focuses) the docked bottom Pine IDE.
func (a *application) openPineEditor() {
	defer a.publishUI()
	if a.ed != nil {
		a.ed.docked = true
		a.ed.rev++
		return
	}
	a.ed = a.newScriptEditor(true, false)
	// Prefer opening the user's most recent custom script if any, else a starter template.
	if list := customList(); len(list) > 0 && list[0].custom != "" {
		if data, err := os.ReadFile(list[0].custom); err == nil {
			tab := a.makeEditorTab(a.ed, list[0].key, filepath.Base(list[0].custom), list[0].custom, string(data), false)
			a.addTabToEditor(a.ed, tab)
			return
		}
	}
	tab := a.makeEditorTab(a.ed, "", lang.T("Untitled"), "", newScript(), false)
	a.addTabToEditor(a.ed, tab)
}

func (a *application) togglePineEditor() {
	if a.ed != nil && a.ed.docked {
		a.closeEditor(false)
		return
	}
	a.openPineEditor()
}

func (a *application) openBuiltinTab(ed *scriptEditor, file, label string) {
	key := "builtin:" + file
	for i, tab := range ed.tabs {
		if tab.key == key {
			a.switchEditorTab(ed, i)
			return
		}
	}
	src, err := builtinScriptSource(file)
	if err != nil {
		ed.message = lang.F("Could not read built-in script: %s", err.Error())
		ed.rev++
		a.publishUI()
		return
	}
	tab := a.makeEditorTab(ed, key, label+" ("+lang.T("Read-only")+")", file+".pine", src, true)
	a.addTabToEditor(ed, tab)
	a.publishUI()
}

// leaveEditor closes the editor, back to the indicator list when it was
// opened from there.
func (a *application) leaveEditor() {
	defer a.publishUI()
	if a.ed != nil {
		a.indList = a.ed.fromList
	}
	a.ed = nil
}

func (a *application) closeEditor(force bool) {
	defer a.publishUI()
	ed := a.ed
	if ed == nil {
		return
	}
	tab := ed.cur()
	if !force && tab != nil && !tab.readOnly && tab.st.Buffer.String() != tab.saved && !(tab.arming == "cancel" && a.chartTime().Sub(tab.armed) < 4*time.Second) {
		a.armTab(ed, tab, "cancel")
		return
	}
	a.leaveEditor()
}

func (a *application) closeEditorTab(ed *scriptEditor, idx int) {
	if idx < 0 || idx >= len(ed.tabs) {
		return
	}
	tab := ed.tabs[idx]
	if !tab.readOnly && tab.st.Buffer.String() != tab.saved && !(tab.arming == "cancel" && a.chartTime().Sub(tab.armed) < 4*time.Second) {
		ed.active = idx
		ed.syncActive()
		a.armTab(ed, tab, "cancel")
		return
	}
	ed.tabs = append(ed.tabs[:idx], ed.tabs[idx+1:]...)
	if len(ed.tabs) == 0 {
		a.leaveEditor()
		return
	}
	if ed.active >= len(ed.tabs) {
		ed.active = len(ed.tabs) - 1
	}
	ed.syncActive()
	ed.rev++
	a.publishUI()
}

// armEditor keeps the confirmation visible for four seconds or until another action replaces it.
func (a *application) armEditor(ed *scriptEditor, action string) {
	if tab := ed.cur(); tab != nil {
		a.armTab(ed, tab, action)
	}
}

func (a *application) armTab(ed *scriptEditor, tab *scriptTab, action string) {
	now := a.chartTime()
	tab.arming, tab.armed = action, now
	ed.syncActive()
	ed.rev++
	a.publishUI()
	if a.chartContext != nil {
		a.chartContext.After(4*time.Second, func() {
			if a.ed == ed && tab.arming == action && tab.armed == now {
				tab.arming = ""
				ed.syncActive()
				ed.rev++
				a.publishUI()
			}
		})
	}
}

// check compiles the text when it changed.
func (tab *scriptTab) check() {
	v := tab.st.Buffer.Version()
	if v == tab.ver {
		return
	}
	tab.ver = v
	src := tab.st.Buffer.String()
	t0 := time.Now()
	s, err := pine.Compile(src)
	tab.compileUs = time.Since(t0).Microseconds()
	tab.script, tab.compileErr, tab.err = s, err, ""
	var diags []editor.Diagnostic
	if err != nil {
		tab.err = errorText(src, err)
		if e, ok := err.(*pine.Error); ok {
			diags = append(diags, editor.Diagnostic{Start: e.Start, End: max(e.End, e.Start+1), Severity: editor.SeverityError, Message: e.Msg})
		}
	} else {
		for _, w := range s.Warnings {
			diags = append(diags, editor.Diagnostic{Start: w.Start, End: max(w.End, w.Start+1), Severity: editor.SeverityWarning, Message: w.Msg})
		}
	}
	tab.st.SetDiagnostics(v, diags)
}

func (ed *scriptEditor) check() {
	if tab := ed.cur(); tab != nil {
		tab.check()
		ed.syncActive()
	}
}

func (a *application) formatTab(ed *scriptEditor, tab *scriptTab) {
	if tab.readOnly {
		return
	}
	src := tab.st.Buffer.String()
	out := formatPine(src)
	if out != src {
		tab.st.Buffer.Set(out)
		tab.message = lang.T("Formatted code")
		tab.check()
		ed.syncActive()
		ed.rev++
		a.publishUI()
	}
}

func (a *application) applyFontSize(ed *scriptEditor, delta float32) {
	next := min(max(ed.fontSize+delta, pineFontMin), pineFontMax)
	if next == ed.fontSize {
		return
	}
	ed.fontSize = next
	for _, tab := range ed.tabs {
		tab.st.Font.Size = next
		tab.st.Refresh()
	}
	ed.rev++
	a.publishUI()
}

func (a *application) toggleWrap(ed *scriptEditor) {
	ed.wrap = !ed.wrap
	for _, tab := range ed.tabs {
		tab.st.SoftWrap = ed.wrap
		tab.st.Refresh()
	}
	ed.rev++
	a.publishUI()
}

func (a *application) saveTab(ed *scriptEditor, tab *scriptTab, saveAs bool) bool {
	if tab.readOnly {
		return false
	}
	defer a.publishUI()
	src := tab.st.Buffer.String()
	keyArg := tab.key
	if saveAs {
		keyArg = ""
	}
	key, err := a.saveScript(keyArg, src)
	if err != nil {
		tab.message = lang.F("Not saved: %s", err.Error())
		ed.syncActive()
		ed.rev++
		return false
	}
	tab.key, tab.saved = key, src
	k, _ := kindOf(key)
	tab.file = k.custom
	tab.title = filepath.Base(k.custom)
	tab.message = lang.F("Saved to %s", tab.title)
	ed.syncActive()
	ed.rev++
	return true
}

func (a *application) saveAndApplyTab(ed *scriptEditor, tab *scriptTab, closeAfter bool) {
	if !a.saveTab(ed, tab, false) {
		return
	}
	k, _ := kindOf(tab.key)
	if k != nil && k.broken == "" && !a.isOnActiveChart(tab.key) {
		a.addIndicator(k)
	}
	if closeAfter {
		a.leaveEditor()
	}
}

func (a *application) isOnActiveChart(key string) bool {
	if key == "" {
		return false
	}
	for _, ind := range a.indicators {
		if ind.Kind == key {
			return true
		}
	}
	return false
}

// pineEditorDocked renders the IDE docked inside the central chart column.
func (a *application) pineEditorDocked(t *ui.Theme, k palette) {
	ed := a.ed
	if ed == nil || !ed.docked {
		return
	}
	ed.check()
	c := ui.Current()
	size := c.Size()
	h := ui.NewSignal(ed.height)
	panelStyle := mygostyle.Width(mygostyle.Fill)
	if ed.maximized {
		panelStyle = mygostyle.Of(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0))
	}
	box := ui.Column().Key("pine-editor-docked").Style(panelStyle, mygostyle.Background(k.bg), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line))
	if !ed.maximized {
		box.Style(mygostyle.Height(func() float32 {
			maxH := max(pineEditorMinH, size.Get().Height-180)
			return min(max(h.Get(), pineEditorMinH), maxH)
		}), mygostyle.NoShrink(true))
	}
	box.Children(func() {
		if !ed.maximized {
			grip := ui.Box().Key("pine-editor-grip").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(a.gripW(5)), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorResizeRow)).Label(lang.T("Drag to resize Pine Editor"))
			grip.Draw(func(p *ui.Painter, r ui.Rect) {
				if p.Hovered() || p.Pressed() {
					r.H = 3
					p.Fill(r, k.accent.Alpha(.6), 0)
				}
			})
			onHandleDrag(grip, func(_, dy float32) {
				maxH := max(pineEditorMinH, size.Peek().Height-180)
				next := min(max(h.Peek()-dy, pineEditorMinH), maxH)
				ed.height = next
				h.Set(next)
			}, nil, nil)
		}
		a.pineEditorBody(t, k, ed)
	})
}

func (a *application) editorDialog(t *ui.Theme, k palette) {
	c := ui.Current()
	ed := a.ed
	if ed == nil || ed.docked {
		return
	}
	ed.check()
	open := true
	size := c.Size()
	title := lang.T("New indicator")
	if tab := ed.cur(); tab != nil && tab.key != "" {
		if kind := customs[tab.key]; kind != nil {
			title = lang.F("Edit indicator · %s", filepath.Base(kind.custom))
		} else {
			title = tab.title
		}
	}
	dialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.45)))
		panel.Style(
			mygostyle.Width(func() float32 { return min(1080, size.Get().Width-48) }),
			mygostyle.Height(func() float32 { return min(800, size.Get().Height-36) }),
			mygostyle.Radius(10),
			mygostyle.Background(k.bg),
			mygostyle.BorderWidth(1),
			mygostyle.BorderColor(k.line),
			mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 40, Color: mygostyle.RGBA(0, 0, 0, 0.35)}),
		).Label(title)
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			a.pineEditorBody(t, k, ed)
		})
	}, func() { a.closeEditor(false); open = a.ed != nil })
	if !open {
		a.closeEditor(false)
	}
}

func (a *application) pineEditorBody(t *ui.Theme, k palette, ed *scriptEditor) {
	type editorBodyKey struct {
		ver    uint64
		rev    int
		active int
		docked bool
		maxed  bool
		key    string
		arming string
		logs   int
		runErr string
	}
	state := modelValue(a, func() editorBodyKey {
		var ver uint64
		var key, arming, runErr string
		var logs int
		if tab := ed.cur(); tab != nil {
			ver = tab.st.Version()
			key, arming = tab.key, tab.arming
			_, errText, entries := a.liveScriptInfo(key)
			runErr, logs = errText, len(entries)
		}
		return editorBodyKey{
			ver: ver, rev: ed.rev, active: ed.active,
			docked: ed.docked, maxed: ed.maximized,
			key: key, arming: arming, logs: logs, runErr: runErr,
		}
	})
	ui.DynamicOn(func() editorBodyKey {
		s := state.Get()
		if tab := ed.cur(); tab != nil {
			s.ver = tab.st.Version()
		}
		return s
	}, func(editorBodyKey) {
		tab := ed.cur()
		if tab == nil {
			return
		}
		tab.check()
		ed.syncActive()

		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
			a.editorTabBar(t, k, ed, tab)
			a.editorToolbar(t, k, ed, tab)
			ui.Box().Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Width(mygostyle.Fill), mygostyle.Overflow(mygostyle.Clip)).Children(func() {
				v := editor.View(tab.st).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				if tab.wantFocus {
					v.Focus()
					tab.wantFocus = false
				}
			})
			a.ideDrawer(t, k, ed, tab)
			a.editorStatus(t, k, ed)
			a.editorButtons(t, k, ed)
		})
	})
}

func (a *application) editorTabBar(t *ui.Theme, k palette, ed *scriptEditor, curTab *scriptTab) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(34), mygostyle.NoShrink(true), mygostyle.Padding(0, 10), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
		ui.Text("Pine").Style(mygostyle.FontSize(12), mygostyle.FontWeight(700), mygostyle.TextColor(k.accent), mygostyle.Padding(0, 6, 0, 2), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
		for i, tab := range ed.tabs {
			idx, tb := i, tab
			active := idx == ed.active
			dirty := !tb.readOnly && tb.st.Buffer.String() != tb.saved
			label := tb.title
			if tb.key == "" {
				if tb.script != nil && tb.script.Title != "" {
					label = tb.script.Title
				} else {
					label = lang.T("Untitled")
				}
			}
			row := ui.Row().Key(fmt.Sprintf("pine-tab-%d", idx)).Style(mygostyle.Height(26), mygostyle.Padding(0, 8), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.Radius(5), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorPointer))
			if active {
				row.Style(mygostyle.Background(k.chosen))
			} else {
				row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
			}
			row.Children(func() {
				if tb.err != "" {
					ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Background(k.down), mygostyle.NoShrink(true))
				} else if dirty {
					ui.Box().Style(mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Background(k.accent), mygostyle.NoShrink(true))
				}
				ink := t.TextMuted
				if active {
					ink = t.Text
				}
				ui.ButtonBase().Label(label).Style(mygostyle.Height(24), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Children(func() {
					ui.Text(label).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
				}).OnClick(func() { a.switchEditorTab(ed, idx) })
				ui.ButtonBase().Key(fmt.Sprintf("pine-tab-close-%d", idx)).Label(lang.T("Close tab")).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(3), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
					ui.Text("×").Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
				}).OnClick(func() { a.closeEditorTab(ed, idx) })
			})
		}

		// New / template menu.
		newOpen := ui.NewSignal(ed.newMenu)
		ui.Watch(newOpen.Get, func(v, _ bool) { ed.newMenu = v })
		nb := ui.ButtonBase().Key("pine-new-menu").Label(lang.T("New script or template")).Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
		nb.Children(func() { ui.Icon(plusIcon).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(t.TextMuted)) })
		nb.OnClick(func() { newOpen.Set(!newOpen.Peek()) })
		a.popover(nb, newOpen, func(panel ui.Element, m *menuKeys) {
			ui.Column().Style(mygostyle.Width(230), mygostyle.Padding(4), mygostyle.Gap(2)).Children(func() {
				for _, tpl := range pineTemplates {
					tpl := tpl
					row := m.row(ui.Row().Key("pine-tpl-"+tpl.id).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))))
					row.Children(func() { ui.Text(lang.T(tpl.label)).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true)) })
					row.OnClick(func() {
						newOpen.Set(false)
						tab := a.makeEditorTab(ed, "", lang.T(tpl.label), "", tpl.source(), false)
						tab.wantFocus = true
						a.addTabToEditor(ed, tab)
						a.publishUI()
					})
				}
				ui.Box().Style(mygostyle.Height(1), mygostyle.Margin(2, 6), mygostyle.Background(k.line))
				addItem := func(key, label string, fn func()) {
					row := m.row(ui.Row().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))))
					row.Children(func() { ui.Text(label).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true)) })
					row.OnClick(func() { newOpen.Set(false); fn() })
				}
				addItem("pine-import-clip", lang.T("Import from clipboard"), a.importClipboard)
				addItem("pine-import-url", lang.T("Import from URL / Gist…"), a.openScriptImport)
			})
		})

		// Open saved or built-in script menu.
		openPop := ui.NewSignal(ed.openMenu)
		ui.Watch(openPop.Get, func(v, _ bool) { ed.openMenu = v })
		ob := ui.ButtonBase().Key("pine-open-menu").Label(lang.T("Open script")).Style(mygostyle.Height(24), mygostyle.Padding(0, 8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
		ob.Children(func() { ui.Text(lang.T("Open")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true)) })
		ob.OnClick(func() { openPop.Set(!openPop.Peek()) })
		a.popover(ob, openPop, func(panel ui.Element, m *menuKeys) {
			ui.ScrollView().Style(mygostyle.Width(270), mygostyle.MaxHeight(380)).Children(func() {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4), mygostyle.Gap(2)).Children(func() {
					ui.Text(lang.T("My scripts")).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 10))
					saved := customList()
					if len(saved) == 0 {
						ui.Text(lang.T("No saved scripts yet")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 10))
					}
					for _, sk := range saved {
						sk := sk
						row := m.row(ui.Row().Key("pine-open-"+sk.key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(26), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))))
						row.Children(func() {
							ui.Text(sk.name).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
						})
						row.OnClick(func() { openPop.Set(false); a.openEditor(sk.key, "") })
					}
					ui.Box().Style(mygostyle.Height(1), mygostyle.Margin(4, 6), mygostyle.Background(k.line))
					ui.Text(lang.T("Built-in scripts (read-only, clone to edit)")).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(4, 10))
					for _, sh := range shippedScripts {
						sh := sh
						label := sh.file
						if k, ok := kindOf(sh.file); ok {
							label = k.short
						}
						row := m.row(ui.Row().Key("pine-builtin-"+sh.file).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(26), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))))
						row.Children(func() {
							ui.Text(label).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
							ui.Text(sh.file + ".pine").Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
						})
						row.OnClick(func() { openPop.Set(false); a.openBuiltinTab(ed, sh.file, label) })
					}
				})
			})
		})

		ui.Box().Style(mygostyle.Grow(1))
		// Strategy Tester quick link when current script is a strategy.
		if curTab.script != nil && curTab.script.IsStrategy {
			ui.ButtonBase().Key("pine-open-strategy").Label(lang.T("Strategy tester")).Style(mygostyle.Height(22), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
				ui.Text(lang.T("Strategy tester")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(k.accent), mygostyle.SingleLine(true))
			}).OnClick(func() { a.openStrategyTester(0) })
		}
		// Dock / Float toggle.
		dockLabel := lang.T("Pop out")
		if !ed.docked {
			dockLabel = lang.T("Dock to bottom")
		}
		ui.ButtonBase().Key("pine-dock-toggle").Label(dockLabel).Style(mygostyle.Height(22), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
			ui.Text(dockLabel).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
		}).OnClick(func() {
			ed.docked = !ed.docked
			ed.maximized = false
			ed.rev++
			a.publishUI()
		})
		if ed.docked {
			maxLabel := lang.T("Maximize")
			if ed.maximized {
				maxLabel = lang.T("Restore")
			}
			ui.ButtonBase().Key("pine-maximize").Label(maxLabel).Style(mygostyle.Height(22), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
				ui.Text(maxLabel).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
			}).OnClick(func() {
				ed.maximized = !ed.maximized
				ed.rev++
				a.publishUI()
			})
		}
		ui.ButtonBase().Key("close-pine-editor").Label(lang.T("Close the editor")).Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).Children(func() {
			ui.Icon(clearIcon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(t.TextMuted))
		}).OnClick(func() { a.closeEditor(false) })
	})
}

func (a *application) editorToolbar(t *ui.Theme, k palette, ed *scriptEditor, tab *scriptTab) {
	tool := func(key, label string, active bool, fn func()) {
		b := ui.ButtonBase().Key(key).Label(label).Style(mygostyle.Height(22), mygostyle.Padding(0, 7), mygostyle.Align(mygostyle.Center), mygostyle.Radius(3), mygostyle.NoShrink(true), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover)))
		if active {
			b.Style(mygostyle.Background(k.chosen))
		}
		ink := t.TextMuted
		if active {
			ink = k.accent
		}
		b.Children(func() { ui.Text(label).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(ink), mygostyle.SingleLine(true)) }).OnClick(fn)
	}
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(28), mygostyle.NoShrink(true), mygostyle.Padding(0, 12), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
		tool("pine-find", lang.T("Find"), false, func() { tab.st.Run(editor.Find); tab.wantFocus = true; ed.rev++; a.publishUI() })
		tool("pine-replace", lang.T("Replace"), false, func() { tab.st.Run(editor.FindReplace); tab.wantFocus = true; ed.rev++; a.publishUI() })
		tool("pine-goto", lang.T("Go to line"), false, func() { tab.st.Run(editor.GoToLine); tab.wantFocus = true; ed.rev++; a.publishUI() })
		ui.Box().Style(mygostyle.Width(1), mygostyle.Height(14), mygostyle.Margin(0, 4), mygostyle.Background(k.line))
		tool("pine-comment", lang.T("Comment"), false, func() { tab.st.Run(editor.ToggleComment); tab.wantFocus = true; ed.rev++; a.publishUI() })
		tool("pine-fold-all", lang.T("Fold all"), false, func() { tab.st.Run(editor.FoldAll) })
		tool("pine-unfold-all", lang.T("Unfold all"), false, func() { tab.st.Run(editor.UnfoldAll) })
		if !tab.readOnly {
			tool("pine-format", lang.T("Format"), false, func() { a.formatTab(ed, tab) })
		}
		ui.Box().Style(mygostyle.Width(1), mygostyle.Height(14), mygostyle.Margin(0, 4), mygostyle.Background(k.line))
		tool("pine-wrap", lang.T("Wrap"), ed.wrap, func() { a.toggleWrap(ed) })
		tool("pine-font-dec", "A-", false, func() { a.applyFontSize(ed, -1) })
		ui.Text(itoa(int(ed.fontSize))).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
		tool("pine-font-inc", "A+", false, func() { a.applyFontSize(ed, 1) })
		ui.Box().Style(mygostyle.Grow(1))
		pos := tab.st.CursorPos()
		ui.Text(lang.F("Ln %d, Col %d", pos.Line+1, pos.Col+1)).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
		if tab.script != nil && tab.script.Version > 0 {
			ui.Text(fmt.Sprintf("v%d", tab.script.Version)).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(mygostyle.Pad(0, 0, 0, 8).Logical()), mygostyle.NoShrink(true), mygostyle.SingleLine(true))
		}
	})
}

func (a *application) editorStatus(t *ui.Theme, k palette, ed *scriptEditor) {
	tab := ed.cur()
	if tab == nil {
		return
	}
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(30), mygostyle.NoShrink(true), mygostyle.Padding(4, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
		switch {
		case tab.err != "":
			ui.Text(tab.err).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Grow(1), mygostyle.MinWidth(0))
		case tab.script != nil:
			s := tab.script
			where := lang.T("Drawn over the bars")
			if !s.Overlay {
				where = lang.T("Drawn in a pane of its own under the bars")
			}
			text := lang.F("Runs · %s", where)
			if s.IsStrategy {
				text += " · " + lang.T("Strategies")
			}
			if n := len(s.Inputs); n > 0 {
				text += " · " + lang.F("%d inputs", n)
			}
			if n := len(s.Plots); n > 0 {
				text += " · " + lang.F("%d plots", n)
			}
			if tab.compileUs > 0 {
				text += fmt.Sprintf(" · %.1f ms", float64(tab.compileUs)/1000.0)
			}
			if len(s.Warnings) > 0 {
				text += " · " + errorText(s.Source(), s.Warnings[0])
			}
			if n := len(s.Warnings) - 1; n > 0 {
				text += lang.F(" (%d more notes)", n)
			}
			ui.Text(text).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(0))
		}
		if tab.message != "" {
			ui.Text(tab.message).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.accent), mygostyle.NoShrink(true))
		}
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

func (a *application) editorButtons(t *ui.Theme, k palette, ed *scriptEditor) {
	tab := ed.cur()
	if tab == nil {
		return
	}
	kind := customs[tab.key]
	onChart := a.isOnActiveChart(tab.key)
	armed := func(what string) bool { return tab.arming == what && a.chartTime().Sub(tab.armed) < 4*time.Second }
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(50), mygostyle.NoShrink(true), mygostyle.Padding(0, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		if kind != nil {
			del := lang.T("Delete")
			if armed("delete") {
				del = lang.T("Click again to delete")
			}
			b := ui.Button(del).Label(lang.T("Remove indicator"))
			if armed("delete") {
				b.Style(mygostyle.TextColor(k.down))
			}
			b.OnClick(func() {
				if armed("delete") {
					key := tab.key
					if err := a.deleteScript(key); err != nil {
						tab.message = lang.F("Not deleted: %s", err.Error())
						ed.syncActive()
						ed.rev++
						a.publishUI()
						return
					}
					// Remove this tab; close editor if it was the last tab.
					for i, tb := range ed.tabs {
						if tb.key == key {
							ed.tabs = append(ed.tabs[:i], ed.tabs[i+1:]...)
							break
						}
					}
					if len(ed.tabs) == 0 {
						a.leaveEditor()
						return
					}
					if ed.active >= len(ed.tabs) {
						ed.active = len(ed.tabs) - 1
					}
					ed.syncActive()
					ed.rev++
					a.publishUI()
				} else {
					a.armTab(ed, tab, "delete")
				}
			})
			ui.Button(lang.T("Show in folder")).OnClick(func() {
				showInFolder(kind.custom)
			})
		}
		if tab.readOnly {
			ui.PrimaryButton(lang.T("Clone to my scripts")).OnClick(func() {
				cloned := a.makeEditorTab(ed, "", lang.T("Untitled"), "", tab.st.Buffer.String(), false)
				cloned.wantFocus = true
				a.addTabToEditor(ed, cloned)
				a.publishUI()
			})
		}
		ui.Button(lang.T("Copy code")).Label(lang.T("Copy script code")).OnClick(func() {
			defer a.publishUI()
			a.copyText(tab.st.Buffer.String())
			tab.message = lang.T("Code copied, ready to share")
			ed.syncActive()
			ed.rev++
		})
		ui.Box().Style(mygostyle.Grow(1))
		cancel := lang.T("Cancel")
		if armed("cancel") {
			cancel = lang.T("Discard changes")
		}
		ui.Button(cancel).OnClick(func() {
			a.closeEditor(armed("cancel"))
		})
		if tab.readOnly {
			return
		}
		if kind != nil {
			ui.Button(lang.T("Save as")).OnClick(func() {
				a.saveTab(ed, tab, true)
			})
		}
		ui.Button(lang.T("Save")).Label(lang.T("Save indicator")).OnClick(func() {
			a.saveTab(ed, tab, false)
		})
		if tab.err == "" {
			if ed.docked && onChart {
				ui.Button(lang.T("Update on chart")).OnClick(func() {
					a.saveAndApplyTab(ed, tab, false)
				})
			}
			label := lang.T("Save and add to chart")
			if onChart {
				label = lang.T("Save and close")
			}
			ui.PrimaryButton(label).OnClick(func() {
				a.saveAndApplyTab(ed, tab, true)
			})
		}
	})
}

var showInFolder = func(path string) { mygo.Shell.ShowItemInFolder(path) }

// completionsFor returns matching built-in names, keywords/types, and symbols
// declared inside the current script buffer.
func completionsFor(src, prefix string) []editor.Completion {
	if prefix == "" {
		return nil
	}
	var out []editor.Completion
	seen := map[string]bool{}
	for _, c := range localPineCompletions(src, prefix) {
		seen[c.Label] = true
		out = append(out, c)
		if len(out) == 80 {
			return out
		}
	}
	for _, it := range pineCatalogOnce() {
		if !strings.HasPrefix(it.name, prefix) || seen[it.name] {
			continue
		}
		seen[it.name] = true
		kind := editor.CompletionVariable
		if it.isFunc {
			kind = editor.CompletionFunction
		}
		out = append(out, editor.Completion{
			Label:  it.name,
			Detail: it.sig,
			Kind:   kind,
			Insert: it.name,
		})
		if len(out) == 80 {
			return out
		}
	}
	for kw := range pineKeywords {
		if strings.HasPrefix(kw, prefix) && !seen[kw] {
			out = append(out, editor.Completion{Label: kw, Kind: editor.CompletionKeyword})
		}
	}
	for tp := range pineTypes {
		if strings.HasPrefix(tp, prefix) && !seen[tp] {
			out = append(out, editor.Completion{Label: tp, Kind: editor.CompletionType})
		}
	}
	return out
}

// The language: Pine Script v4–v6 words, highlighted.
var (
	pineKeywords = map[string]bool{
		"if": true, "else": true, "for": true, "to": true, "by": true, "while": true, "switch": true,
		"var": true, "varip": true, "and": true, "or": true, "not": true, "break": true, "continue": true,
		"import": true, "export": true, "method": true, "type": true, "enum": true, "in": true, "as": true,
	}
	pineTypes = map[string]bool{
		"int": true, "float": true, "bool": true, "color": true, "string": true, "series": true,
		"simple": true, "const": true, "line": true, "label": true, "box": true, "linefill": true,
		"polyline": true, "table": true, "array": true, "matrix": true, "map": true, "chart.point": true,
	}
	pineConsts = map[string]bool{"true": true, "false": true, "na": true}
)

var pineLanguage = &editor.Language{
	Name: "Pine Script", Extensions: []string{".pine"}, LineComment: "//", TabSize: 4, WordChars: ".",
	Brackets:       []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}},
	AutoClose:      []editor.BracketPair{{Open: "(", Close: ")"}, {Open: "[", Close: "]"}, {Open: `"`, Close: `"`, NotIn: []editor.TokenKind{editor.TokenString}}},
	IncreaseIndent: regexp.MustCompile(`(=>\s*(//.*)?$)|(^\s*(if|else|for|while|switch|type|enum)\b)`),
	Tokenizer:      editor.TokenizerFunc(tokenizePine),
}

func tokenizePine(line string, state uint64, toks []editor.Token) ([]editor.Token, uint64) {
	add := func(end int, kind editor.TokenKind) { toks = append(toks, editor.Token{End: end, Kind: kind}) }
	i := 0
	for i < len(line) {
		c := line[i]
		switch {
		case strings.HasPrefix(line[i:], "//@"):
			add(len(line), editor.TokenAttribute)
			return toks, 0
		case strings.HasPrefix(line[i:], "//"):
			add(len(line), editor.TokenComment)
			return toks, 0
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(line) && line[j] != c {
				if line[j] == '\\' {
					j++
				}
				j++
			}
			i = min(j+1, len(line))
			add(i, editor.TokenString)
		case c == '#':
			j := i + 1
			for j < len(line) && isHexDigit(line[j]) {
				j++
			}
			i = j
			add(i, editor.TokenConstant)
		case c >= '0' && c <= '9':
			j := i
			for j < len(line) && (line[j] >= '0' && line[j] <= '9' || line[j] == '.' || line[j] == '_' || line[j] == 'e' || line[j] == 'E') {
				j++
			}
			i = j
			add(i, editor.TokenNumber)
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			j := i
			for j < len(line) && (line[j] == '_' || line[j] == '.' || line[j] >= 'a' && line[j] <= 'z' || line[j] >= 'A' && line[j] <= 'Z' || line[j] >= '0' && line[j] <= '9') {
				j++
			}
			w := line[i:j]
			k := 0
			for k = j; k < len(line) && line[k] == ' '; k++ {
			}
			kind := editor.TokenVariable
			switch {
			case pineKeywords[w]:
				kind = editor.TokenKeyword
			case pineTypes[w] && (k >= len(line) || line[k] != '('):
				kind = editor.TokenType
			case pineConsts[w]:
				kind = editor.TokenConstant
			case k < len(line) && line[k] == '(':
				kind = editor.TokenFunction
			case strings.Contains(w, "."):
				kind = editor.TokenProperty
			}
			i = j
			add(i, kind)
		case strings.ContainsRune("+-*/%=<>!?:", rune(c)):
			i++
			add(i, editor.TokenOperator)
		case c == ' ' || c == '\t':
			j := i
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			i = j
			add(i, editor.TokenText)
		default:
			i++
			add(i, editor.TokenPunctuation)
		}
	}
	return toks, 0
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
