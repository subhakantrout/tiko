package main

import (
	"image/color"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestChromeDecoupledFromChartTheme(t *testing.T) {
	set := defaultSettings()
	set.Chart.Theme = "light"
	a := testAppFrom(set)
	tt := newTester(a, false) // light chart theme
	tt.Frame()
	tt.Frame()

	img := tt.Image()
	ck := chromePalette()
	// Chart plot area should stay pure white in light theme.
	plotWhite := countPixels(img, ui.Rect{X: chartLeft(a), Y: chartTop(a), W: a.plotW, H: a.plotH}, func(p color.RGBA) bool {
		return near8(p, mygostyle.Hex("#ffffff"), 2)
	})
	if plotWhite < int(a.plotW*a.plotH)/2 {
		t.Errorf("light chart plot has %d white pixels out of %d, expected >50%%", plotWhite, int(a.plotW*a.plotH))
	}
	// Right price axis should use fixed tinted chrome axisBg, not white.
	axisDark := countPixels(img, ui.Rect{X: chartLeft(a) + a.plotW + 4, Y: chartTop(a) + 4, W: axisW - 8, H: a.plotH - 8}, func(p color.RGBA) bool {
		return near8(p, ck.axisBg, 3)
	})
	if axisDark < int((axisW-8)*(a.plotH-8))/2 {
		t.Errorf("price axis has %d tinted pixels out of %d, expected >50%%", axisDark, int((axisW-8)*(a.plotH-8)))
	}
	// Top toolbar (far left drag/bar area) should use fixed chrome bg, not white.
	barDark := countPixels(img, ui.Rect{X: 8, Y: tabBarHeight + 4, W: 24, H: titleBarHeight - 8}, func(p color.RGBA) bool {
		return near8(p, ck.bg, 3)
	})
	if barDark < 100 {
		t.Errorf("top toolbar has %d chrome bg pixels, expected dark slate chrome", barDark)
	}
	// Tab strip should use deep chrome strip color.
	stripDark := countPixels(img, ui.Rect{X: 600, Y: 4, W: 40, H: tabBarHeight - 8}, func(p color.RGBA) bool {
		return near8(p, ck.strip, 3)
	})
	if stripDark < 500 {
		t.Errorf("tab strip has %d strip bg pixels, expected deep slate strip", stripDark)
	}
}
