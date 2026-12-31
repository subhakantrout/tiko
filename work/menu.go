package main

import (
	"runtime"

	"github.com/egoist/mygo"

	"candle/lang"
)

// setMenu gives Tiko a menu bar on macOS, in the language it shows, with
// the settings in the app menu; it is set again when the language changes.
// Windows has none: the title bar is the app's own.
//
// It has no Edit menu. Its Undo, Copy and Paste would take Cmd+Z, Cmd+C and
// Cmd+V before the window sees them and hand them only to a text input with
// the focus, so the drawings' undo, copy and paste would never get them.
// Without it the keys reach the window as they do on Windows: a text input
// with the focus takes them first, the drawings the rest.
func (a *application) setMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	settings := func(*mygo.MenuItem, *mygo.Window) {
		a.post(func() {
			if !a.dialog && !a.indList && !a.indDialog {
				a.openSettings()
			}
		})
	}
	checkUpdate := func(*mygo.MenuItem, *mygo.Window) {
		a.post(func() {
			a.openAbout()
			if a.dialog {
				a.checkUpdate(true)
			}
		})
	}
	// The window's zoom, as a browser's: not while the settings preview theirs.
	zoom := func(dir int) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			a.post(func() {
				if !a.dialog {
					a.zoom(dir)
				}
			})
		}
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Tiko", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout, Label: lang.T("About Tiko")},
			{Label: lang.T("Check for Updates…"), Click: checkUpdate},
			mygo.Separator(),
			{Label: lang.T("Settings…"), Accelerator: keySettings.keys[0].Accelerator(), Click: settings},
			mygo.Separator(),
			{Role: mygo.RoleServices, Label: lang.T("Services")},
			mygo.Separator(),
			{Role: mygo.RoleHide, Label: lang.T("Hide Tiko")},
			{Role: mygo.RoleHideOthers, Label: lang.T("Hide Others")},
			{Role: mygo.RoleUnhide, Label: lang.T("Show All")},
			mygo.Separator(),
			{Role: mygo.RoleQuit, Label: lang.T("Quit Tiko")},
		}},
		{Label: lang.T("View"), Submenu: []*mygo.MenuItem{
			{Label: lang.T("Zoom In"), Accelerator: keyZoomIn.keys[0].Accelerator(), Click: zoom(1)},
			{Label: lang.T("Zoom Out"), Accelerator: keyZoomOut.keys[0].Accelerator(), Click: zoom(-1)},
			{Label: lang.T("Actual Size"), Accelerator: keyZoomReset.keys[0].Accelerator(), Click: zoom(0)},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen, Label: lang.T("Enter Full Screen")},
		}},
		{Label: lang.T("Window"), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize, Label: lang.T("Minimize")},
			{Role: mygo.RoleZoom, Label: lang.T("Zoom")},
			mygo.Separator(),
			{Role: mygo.RoleClose, Label: lang.T("Close")},
			{Role: mygo.RoleFront, Label: lang.T("Bring All to Front")},
		}},
	}))
}
