package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

type lokiPalette struct {
	iconAccent     ui.Color
	statusActive   ui.Color
	statusUnlocked ui.Color
	statusPaused   ui.Color
	statusCurfew   ui.Color
}

var (
	themeOnce     sync.Once
	lokiDark      *ui.Theme
	lokiLight     *ui.Theme
	darkPalette   lokiPalette
	lightPalette  lokiPalette
)

func initLokiThemes() {
	themeOnce.Do(func() {
		pine := ui.Hex("#01796F")

		d := *ui.DarkTheme()
		d.Accent = pine
		d.AccentHover = ui.Hex("#019386")
		d.AccentPressed = ui.Hex("#015D55")
		d.AccentText = ui.Hex("#FFFFFF")
		d.Focus = ui.Hex("#2BA89C")
		d.Selection = ui.RGBA(1, 121, 111, 0.35)
		d.Success = ui.Hex("#3BBFA9")
		d.Warning = ui.Hex("#E0A458")
		d.Danger = ui.Hex("#D15B5B")
		lokiDark = &d
		darkPalette = lokiPalette{
			iconAccent:     ui.Hex("#2BA89C"),
			statusActive:   d.Success,
			statusUnlocked: ui.Hex("#9AB06E"),
			statusPaused:   d.Warning,
			statusCurfew:   d.Danger,
		}

		l := *ui.LightTheme()
		l.Accent = pine
		l.AccentHover = ui.Hex("#01665E")
		l.AccentPressed = ui.Hex("#01524B")
		l.AccentText = ui.Hex("#FFFFFF")
		l.Focus = pine
		l.Selection = ui.RGBA(1, 121, 111, 0.22)
		l.Success = pine
		l.Warning = ui.Hex("#B87314")
		l.Danger = ui.Hex("#B83B3B")
		lokiLight = &l
		lightPalette = lokiPalette{
			iconAccent:     pine,
			statusActive:   l.Success,
			statusUnlocked: ui.Hex("#5F7338"),
			statusPaused:   l.Warning,
			statusCurfew:   l.Danger,
		}
	})
}

func applyLokiTheme(c *ui.Context) (*ui.Theme, lokiPalette) {
	initLokiThemes()
	if c.Theme().Dark {
		c.SetTheme(lokiDark)
		return lokiDark, darkPalette
	}
	c.SetTheme(lokiLight)
	return lokiLight, lightPalette
}

func currentPalette(c *ui.Context) lokiPalette {
	initLokiThemes()
	if c.Theme().Dark {
		return darkPalette
	}
	return lightPalette
}
