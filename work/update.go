package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// Tiko disables the upstream Tiko GitHub auto-updater so custom builds
// are never checked against or overwritten by another repository.
const releasesPage = ""

type updateStage int

const (
	updateIdle updateStage = iota // not asked yet, or up to date
	updateChecking
	updateAvailable
	updateDownloading
	updateReady // the new version is in place, to start
)

// release is a newer version, and how to install it.
type release struct {
	Version string
	install func(ctx context.Context, progress func(done, total int64)) error
}

// updates is where updating is at. Like the rest of application it belongs
// to the main thread: checks and downloads run with spawn and post back.
type updates struct {
	enabled  bool
	check    func(context.Context) (*release, error) // nil when up to date
	relaunch func()

	stage    updateStage
	found    *release
	progress float64 // of the download, 0–1
	err      string  // why the last check or download the user asked for failed
	detail   string  // and what it said
	checked  time.Time
	latest   bool // the last check found nothing newer
	autoPick choice[bool]
}

// myGoUpdates is disabled in Tiko builds so upstream Tiko releases do not
// overwrite custom features.
func myGoUpdates() updates {
	return updates{enabled: false}
}

// checkUpdate asks whether there is a newer version. manual is the user
// asking, who is told why it failed; a check of its own fails quietly.
func (a *application) checkUpdate(manual bool) {
	u := &a.upd
	if !u.enabled || u.stage == updateChecking || u.stage == updateDownloading || u.stage == updateReady {
		return
	}
	before, check := u.stage, u.check
	u.stage, u.err, u.detail = updateChecking, "", ""
	a.publishUI()
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		found, err := check(ctx)
		a.post(func() {
			defer a.publishUI()

			u.checked = time.Now()
			switch {
			case err != nil:
				u.stage = before // a version found before is still there
				if manual {
					u.err, u.detail = lang.F("Checking for updates failed: %s", updateError(err)), err.Error()
				}
			case found == nil:
				u.stage, u.found, u.latest = updateIdle, nil, true
			default:
				u.stage, u.found, u.latest = updateAvailable, found, false
			}
		})
	})
}

// installUpdate downloads the update, checks its signature and puts it in
// place of this copy on the disk, then starts it. The version shown may have
// been found hours ago, and a release only installs the version it was found
// with, so it asks again first and installs the newest.
func (a *application) installUpdate() {
	u := &a.upd
	found, check := u.found, u.check
	if u.stage != updateAvailable || found == nil {
		return
	}
	u.stage, u.progress, u.err, u.detail = updateDownloading, 0, "", ""
	a.spawn(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		if newest, err := check(cctx); err == nil && newest != nil {
			found = newest
			a.post(func() {
				defer a.publishUI()
				u.found = newest
			})
		}
		ccancel()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		shown := -1
		err := found.install(ctx, func(done, total int64) {
			if total <= 0 {
				return
			}
			if pct := int(done * 100 / total); pct != shown { // a frame a percent, not a chunk
				shown = pct
				a.post(func() {
					defer a.publishUI()

					if u.stage == updateDownloading {
						u.progress = float64(pct) / 100
					}
				})
			}
		})
		a.post(func() {
			defer a.publishUI()

			if err != nil {
				u.stage, u.err, u.detail = updateAvailable, lang.F("The update did not install: %s", updateError(err)), err.Error()
				return
			}
			u.stage = updateReady
			a.restartForUpdate()
		})
	})
}

// restartForUpdate starts the new version. What the settings dialog shows
// and 确认 did not keep goes, as it would with 取消; the rest is saved as it
// changes.
func (a *application) restartForUpdate() {
	if a.editing {
		a.closeSettings(false)
	}
	a.upd.relaunch()
}

// watchUpdates checks a while after opening and every 12 hours after,
// unless the settings say not to.
func (a *application) watchUpdates() {
	if !a.upd.enabled {
		return
	}
	a.spawn(func() {
		time.Sleep(10 * time.Second)
		for {
			a.post(func() {
				defer a.publishUI()

				if a.set.AutoUpdate {
					a.checkUpdate(false)
				}
			})
			time.Sleep(12 * time.Hour)
		}
	})
}

// updateError says why, for people.
func updateError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return lang.T("Timed out connecting to update server")
	case strings.Contains(err.Error(), "404"):
		return lang.T("No package found for the latest version on the update server")
	}
	return lang.T("Could not reach update server; check your network or proxy")
}

// appVersion is the version of mygo.json, or Tiko's build version.
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "1.0.0"
}

// openAbout shows the settings' 关于 page, where updating is.
func (a *application) openAbout() {
	defer a.publishUI()
	if a.indList || a.indDialog {
		return
	}
	if !a.dialog {
		a.openSettings()
	}
	for i, pg := range settingsPages {
		if pg.label == "About" {
			a.page = i
		}
	}
}

// aboutPage is the version and updating.
func (a *application) aboutPage(t *ui.Theme, k palette) {
	u := &a.upd
	section(t, "Tiko")
	infoRow(t, lang.F("Version %s", appVersion()), lang.T("Native desktop candlestick charting and order-flow terminal with real-time MT5 data and Pine Script. Not investment advice."), nil)
	section(t, "Updates")
	type updateInfo struct {
		stage    updateStage
		progress float64
		checked  time.Time
		err      string
		found    *release
	}
	ui.DynamicOn(modelValue(a, func() updateInfo { return updateInfo{u.stage, u.progress, u.checked, u.err, u.found} }).Get, func(updateInfo) {
		switch {
		case !u.enabled:
			infoRow(t, lang.T("Local custom build"), lang.T("Upstream auto-updates are disabled so custom features and settings are never overwritten."), nil)
		case u.stage == updateAvailable:
			infoRow(t, lang.F("New version %s", u.found.Version), lang.F("You have %s; Tiko reopens to update", appVersion()), func() {
				ui.PrimaryButton(lang.T("Update and restart")).Key("install-update").Style(s.MinWidth(96)).OnClick(func() {
					a.installUpdate()
				})
			})
		case u.stage == updateDownloading:
			infoRow(t, lang.F("Downloading %s", u.found.Version), lang.F("%d%%; Tiko reopens once it is installed", int(u.progress*100)), func() {
				ui.ProgressBar(u.progress).Style(s.Width(160))
			})
		case u.stage == updateReady:
			infoRow(t, lang.F("%s is installed", u.found.Version), lang.T("Takes effect when Tiko reopens"), func() {
				ui.PrimaryButton(lang.T("Restart now")).Key("restart-update").Style(s.MinWidth(96)).OnClick(func() {
					a.restartForUpdate()
				})
			})
		default: // not asked, up to date, asking
			title, desc := lang.T("New versions"), lang.T("Not checked yet")
			if u.latest {
				now := time.Now()
				at := u.checked.Format("15:04")
				if y, m, d := u.checked.Date(); y != now.Year() || m != now.Month() || d != now.Day() {
					at = u.checked.Format("01-02 15:04")
				}
				title, desc = lang.T("Up to date"), lang.F("Checked at %s", at)
			}
			infoRow(t, title, desc, func() {
				label := "Check for updates"
				if u.stage == updateChecking {
					label = "Checking…"
				}
				ui.Button(lang.T(label)).Key("check-update").Disabled(u.stage == updateChecking).OnClick(func() {
					a.checkUpdate(true)
				})
			})
		}
		if u.err != "" {
			ui.Text(u.err).Style(s.FontSize(12), s.TextColor(k.down), s.Padding(0, 0, 8, 0)).Tooltip(u.detail)
		}
	})
	if u.enabled {
		// Kept at once, whatever 确认 or 取消 do to the chart's settings.
		a.checkRow(&a.set.AutoUpdate, "Check for updates automatically", func() {
			ui.Text(lang.T("Checks for updates on launch and every 12 hours; notifies only")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		}, func() {
			a.save()
			if a.set.AutoUpdate {
				a.checkUpdate(false)
			}
		})
	}
}

// infoRow is a line of what is, with what it says below it and the controls
// on the right.
func infoRow(t *ui.Theme, title, desc string, controls func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(52), s.Gap(16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(13))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			}
		})
		if controls != nil {
			ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(controls)
		}
	})
}

// updateBadge sits beside the gear when there is a new version, and opens
// the 关于 page.
func (a *application) updateBadge(t *ui.Theme, k palette) {
	u := &a.upd
	if u.found == nil || u.stage != updateAvailable && u.stage != updateDownloading && u.stage != updateReady {
		return
	}
	text := lang.F("New version %s", u.found.Version)
	b := ui.ButtonBase().Key("update-badge").Style(s.Height(26), s.Padding(0, 10), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(13), s.Cursor(s.CursorPointer), s.Background(k.chosen)).Label(text).Tooltip(lang.T("Open Settings › About to update Tiko"))
	b.Style(s.Hover(s.Background(k.hover)))
	b.Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(k.accent), s.SingleLine(true))
	}).OnClick(func() {
		a.openAbout()
	})
}
