package main

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// twelveSettings are the user's own Twelve Data account (#136): its API key,
// this machine's alone (machineOwn), and whether the currency pairs and the
// markets the free sources have late come from it.
type twelveSettings struct {
	Key   string `json:",omitempty"` // in the vault where there is one, as TqPass is
	KeyIn string `json:",omitempty"`
	First bool   `json:",omitempty"` // 优先用于外汇与延迟市场
}

// key is what Twelve Data is asked with: the user's key while they prefer
// it, else "", which leaves every market on its free source.
func (t twelveSettings) key() string {
	if !t.First {
		return ""
	}
	return strings.TrimSpace(t.Key)
}

// twelveCheck is the settings' 测试连接: asking, and what came back.
type twelveCheck struct {
	busy bool
	ok   bool
	text string
}

// twelveServes is whether sym's bars and prices come from Twelve Data: a key
// in use, and a market it is asked for.
func (a *application) twelveServes(sym string) bool {
	return a.twelve.Key != "" && market.TwelveServes(sym)
}

// feedMeta is where sym's prices come from as the chart has them, and how
// late: Twelve Data's as they trade where it serves sym, else the free
// source's.
func (a *application) feedMeta(sym string) market.FeedMeta {
	if a.twelveServes(sym) {
		return market.TwelveMeta
	}
	if market.IsAShare(sym) {
		if a.east.AShareSource == market.AShareAuto {
			return market.FeedMeta{Source: "Auto (Eastmoney / Tencent / TDX)"}
		}
		return market.FeedMeta{Source: a.east.AShareSource.Label()}
	}
	return market.FeedMetaOf(sym)
}

// feedGroups are names by the feed each comes from, as byFeed parts them,
// those Twelve Data serves apart.
func (a *application) feedGroups(names []string) [][]string {
	var out [][]string
	for _, g := range byFeed(names) {
		rest := slices.DeleteFunc(slices.Clone(g), a.twelveServes)
		twelve := slices.DeleteFunc(slices.Clone(g), func(n string) bool { return !a.twelveServes(n) })
		for _, part := range [][]string{rest, twelve} {
			if len(part) > 0 {
				out = append(out, part)
			}
		}
	}
	return out
}

// applyTwelve puts the settings' Twelve Data account to use: the quotes
// follow again, and the charts it now serves, or no longer does, load again.
func (a *application) applyTwelve() {
	a.twelve.Key = a.set.TwelveData.key()
	a.searchGen++
	a.watchQuotes()
	for _, cl := range a.allCells() {
		if market.TwelveServes(cl.symbol) {
			a.on(cl, func() { a.open(cl.symbol, cl.interval) })
		}
	}
}

// checkTwelve asks Twelve Data whether the key typed is good, spending none
// of its credits, and says so beside the button.
func (a *application) checkTwelve() {
	td := a.twelve
	td.Key = strings.TrimSpace(a.set.TwelveData.Key)
	if td.Key == "" {
		a.twelveCheck = twelveCheck{text: lang.T("Enter an API key first")}
		return
	}
	a.twelveCheck = twelveCheck{busy: true, text: lang.T("Connecting to Twelve Data…")}
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		u, err := td.Usage(ctx)
		a.post(func() {
			defer a.publishUI()
			if strings.TrimSpace(a.set.TwelveData.Key) != td.Key { // typed on meanwhile
				return
			}
			if err != nil {
				a.twelveCheck = twelveCheck{text: errText(err)}
				return
			}
			text := lang.F("Connected · %s plan", u.Plan)
			if u.DayLimit > 0 {
				text += " · " + lang.F("%d / %d credits used today", u.UsedToday, u.DayLimit)
			}
			a.twelveCheck = twelveCheck{ok: true, text: text}
		})
	})
}

// twelveSection is the settings' Twelve Data account, under 国内期货's, in
// the same shape: the key, masked, whether to prefer it, and its test.
func (a *application) twelveSection(t *ui.Theme, k palette) {
	section(t, "Twelve Data (your own API key)")
	sectionNote(t, "With your own Twelve Data API key, forex and the markets the free sources have late (European, Japanese, Korean and Brazilian stocks) come from Twelve Data instead: real-time prices and longer bar history. With no key, or the option off, everything stays on the free sources.")
	row("API Key", func() {
		key := ui.NewSignal(a.set.TwelveData.Key)
		ui.TextInput(key).OnChange(func() {
			a.set.TwelveData.Key = key.Peek()
			a.twelveCheck = twelveCheck{}
		}).Password(true).Key("twelve-key").
			Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T("Twelve Data API Key"))
	})
	a.checkRow(&a.set.TwelveData.First, "Prefer for forex and delayed markets", nil)
	row("Connection", func() {
		ui.DynamicOn(modelValue(a, func() twelveCheck { return a.twelveCheck }).Get, func(c twelveCheck) {
			b := ui.Button(lang.T("Test connection")).Key("twelve-check").OnClick(a.checkTwelve)
			if c.busy {
				b.Disabled(true)
			}
			if c.text == "" {
				return
			}
			col := k.down
			switch {
			case c.ok:
				col = paletteFor(t.Dark).up
			case c.busy:
				col = t.TextMuted
			}
			ui.Text(c.text).Style(s.FontSize(12), s.TextColor(col), s.Grow(1), s.MinWidth(0))
		})
	})
	rowHint(func() {
		ui.Text(lang.T("The key stays in this computer's credential store, or in the settings file where there is none; exports never carry it, and it syncs, encrypted, only with a sync password set. The free plan has real-time forex and 800 credits a day; European and other exchanges need a paid Twelve Data plan.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ui.Link(lang.T("No key? Sign up free at Twelve Data"), "https://twelvedata.com/register")
	})
}
