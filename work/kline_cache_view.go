package main

import (
	"fmt"
	"strconv"
	"strings"

	"candle/lang"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type klineCacheView struct {
	rows     []klineCacheRow
	loading  bool
	err      string
	confirm  *klineCacheIdentity
	revision int
}

func (a *application) refreshKlineCache() {
	if a.klineView.loading {
		return
	}
	a.syncKlinePolicy()
	a.klineView.loading = true
	a.klineView.confirm = nil
	a.klineView.revision++
	a.spawn(func() {
		rows, err := a.klines.scan()
		a.post(func() {
			a.klineView.rows, a.klineView.loading, a.klineView.err = rows, false, ""
			if err != nil {
				a.klineView.err = err.Error()
			}
			a.klineView.revision++
		})
	})
}

func (a *application) clearKlineCache(id klineCacheIdentity) {
	if a.klineView.loading {
		return
	}
	a.klineView.loading = true
	a.klineView.confirm = nil
	a.klineView.revision++
	a.publishUI()
	a.spawn(func() {
		err := a.klines.clear(id)
		a.post(func() {
			a.klineView.loading = false
			if err != nil {
				a.klineView.err = err.Error()
				a.klineView.revision++
				return
			}
			a.notify(lang.T("Cache cleared immediately"), id.Symbol)
			a.refreshKlineCache()
		})
	})
}

func (a *application) klineCachePage(t *ui.Theme, k palette) {
	section(t, "Local bar cache")
	sectionNote(t, "Each symbol and interval has a file with its own limit; this is not a limit on the whole cache folder. Past it the newest bars are kept, and older history can still be downloaded on demand.")
	cacheInput := ui.NewSignal(a.klineCacheInput)
	row("Per-file limit", func() {
		ui.TextInput(cacheInput).OnChange(func() { a.klineCacheInput = cacheInput.Peek() }).
			Placeholder(strconv.Itoa(defaultKlineCacheMB)).Key("kline-cache-limit").
			Style(s.Width(120), s.Height(32), s.FontSize(13), s.FontFeatures("tnum"), s.Background(k.field)).Label(lang.T("Per-file limit"))
		ui.Text("MiB").Style(s.FontSize(13), s.TextColor(t.TextMuted))
		ui.Show(func() bool { _, ok := validateKlineCacheInput(cacheInput.Get()); return !ok }, func() {
			ui.Text(lang.F("Enter an integer from 1 to %d", maxKlineCacheMB)).Style(s.FontSize(12), s.TextColor(k.down), s.Grow(1), s.MinWidth(0))
		}, func() {
			ui.Text(lang.F("1–%d; blank uses %d", maxKlineCacheMB, defaultKlineCacheMB)).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0))
		})
	})

	section(t, "Cached symbols")
	sectionNote(t, "Only watchlisted symbols are cached. One removed from every list is cleared after 24 hours, unless it is added back. Clearing by hand takes effect at once, whatever OK or Cancel does.")
	revision := modelValue(a, func() int { return a.klineView.revision })
	ui.DynamicOn(revision.Get, func(int) {
		v := a.klineView
		var total int64
		for _, r := range v.rows {
			total += r.Bytes
		}
		title, desc := lang.F("%d symbols, %s total", len(v.rows), klineBytes(total)), ""
		switch {
		case v.loading:
			title = lang.T("Loading cache…")
		case v.err != "":
			title, desc = lang.T("Could not read or clear cache; please retry"), v.err
		case len(v.rows) == 0:
			title = lang.T("No cached bars")
		}
		infoRow(t, title, desc, func() {
			ui.Button(lang.T("Refresh")).Label(lang.T("Refresh cache list")).Key("kline-cache-refresh").Disabled(v.loading).OnClick(func() { a.refreshKlineCache(); a.publishUI() })
		})
		if v.loading {
			return
		}
		for _, r := range v.rows {
			a.klineCacheRow(t, r)
		}
	})
}

// klineCacheRow is a market's cached bars and the button clearing them,
// which asks first in the same row.
func (a *application) klineCacheRow(t *ui.Theme, r klineCacheRow) {
	id := r.Identity
	ask := func(confirm *klineCacheIdentity) {
		a.klineView.confirm = confirm
		a.klineView.revision++
		a.publishUI()
	}
	if c := a.klineView.confirm; c != nil && *c == id {
		infoRow(t, id.Symbol, lang.T("Clear this symbol's cache for every interval?"), func() {
			ui.Button(lang.T("Cancel")).Label(lang.T("Cancel clear")).OnClick(func() { ask(nil) })
			ui.Button(lang.T("Confirm clear")).OnClick(func() { a.clearKlineCache(id) })
		})
		return
	}
	periods := make([]string, 0, len(r.Intervals))
	for _, period := range r.Intervals {
		periods = append(periods, klinePeriodName(period))
	}
	desc := id.Source + " / " + id.Market + " · " + klineBytes(r.Bytes) + " · " + strings.Join(periods, ", ")
	switch {
	case r.Watched:
	case r.Deadline.IsZero():
		desc += "\n" + lang.T("Removal deadline unconfirmed")
	default:
		desc += "\n" + lang.F("Off every watchlist; cleared after %s", r.Deadline.Local().Format("2006-01-02 15:04"))
	}
	infoRow(t, id.Symbol, desc, func() {
		ui.Button(lang.T("Clear")).Label(lang.F("Clear %s cache", id.Symbol)).OnClick(func() { ask(&id) })
	})
}

func klinePeriodName(part string) string {
	n, unit, ok := strings.Cut(part, "-")
	if ok {
		suffix := map[string]string{"second": "s", "minute": "m", "hour": "h", "day": "d", "week": "w", "month": "M"}[unit]
		if iv, valid := intervalOf(n + suffix); suffix != "" && valid {
			return iv.name()
		}
	}
	return part
}

func klineBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}
