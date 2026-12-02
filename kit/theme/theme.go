package theme

import "github.com/egoist/mygo/ui"

// MyGit's palette, "Ink & Iris": cool paper and ink text with a single
// iris accent. Green, red and amber are left free to mean what they mean in a
// Git client — added, deleted, modified, and CI state — so the accent is a
// violet-indigo rather than any of those. Geometry stays crisp (4 DIP radii,
// hairlines) so structure reads as structure, not as decoration.

// LightPalette returns MyGit's light palette.
func LightPalette() *ui.Theme {
	t := ui.LightTheme()
	accent := ui.Hex("#4b45c6")
	black := ui.RGB(0, 0, 0)
	t.Background = ui.Hex("#fdfdfe")
	t.Surface = ui.Hex("#f2f3f7")
	t.SurfaceHover = ui.Hex("#ecedf3")
	t.SurfacePressed = ui.Hex("#dfe1ea")
	t.Border = ui.Hex("#dcdee7")
	t.Text = ui.Hex("#16181f")
	t.TextMuted = ui.Hex("#646b7a")
	t.Accent = accent
	t.AccentHover = accent.Mix(black, 0.12)
	t.AccentPressed = accent.Mix(black, 0.24)
	t.AccentText = ui.Hex("#ffffff")
	t.Danger = ui.Hex("#b23a48")
	t.Warning = ui.Hex("#a86412")
	t.Success = ui.Hex("#1f7a54")
	t.Selection = accent.Alpha(0.18)
	t.Focus = accent.Alpha(0.55)
	t.Scrollbar = t.Text.Alpha(0.28)
	t.Radius = 4
	return t
}

// DarkPalette returns MyGit's dark palette. MyGo widgets branch on the Dark
// flag, so it stays set.
func DarkPalette() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	accent := ui.Hex("#9b94ff")
	black := ui.RGB(0, 0, 0)
	white := ui.RGB(255, 255, 255)
	t.Background = ui.Hex("#181a21")
	t.Surface = ui.Hex("#20222c")
	t.SurfaceHover = ui.Hex("#2c2f3b")
	t.SurfacePressed = ui.Hex("#2c303b")
	t.Border = ui.Hex("#383c49")
	t.Text = ui.Hex("#e6e8f0")
	t.TextMuted = ui.Hex("#9aa1b2")
	t.Accent = accent
	t.AccentHover = accent.Mix(white, 0.12)
	t.AccentPressed = accent.Mix(black, 0.12)
	t.AccentText = ui.Hex("#14121f")
	t.Danger = ui.Hex("#e9878f")
	t.Warning = ui.Hex("#e0b15e")
	t.Success = ui.Hex("#6fbf9a")
	t.Selection = accent.Alpha(0.24)
	t.Focus = accent.Alpha(0.80)
	t.Scrollbar = t.Text.Alpha(0.34)
	t.Radius = 4
	return t
}

// Palette returns the dark palette when dark is set, and the light palette
// otherwise.
func Palette(dark bool) *ui.Theme {
	if dark {
		return DarkPalette()
	}
	return LightPalette()
}

// Default returns the palette matching the frame's light or dark appearance,
// following mygo.Theme's source. Like MyGo's default theme it follows the
// desktop's text scale and higher-contrast preference, keeping MyGit's own
// accent. Its signature fits a Shell's Theme option; windows a Shell does not
// create install it with Apply.
func Default(c *ui.Context) *ui.Theme {
	t := Palette(c.Theme().Dark)
	p := c.Preferences()
	if p.HighContrast {
		t.Border = t.Border.Mix(t.Text, 0.45)
		t.TextMuted = t.TextMuted.Mix(t.Text, 0.4)
		t.Focus.A = 255
		t.Scrollbar = t.Scrollbar.Alpha(1.6)
	}
	if s := p.TextScale; s > 0 && s != 1 {
		t.FontSize *= s
	}
	return t
}

// Onevra is kept as the old name of Default for callers that still use it.
func Onevra(c *ui.Context) *ui.Theme { return Default(c) }

// Apply installs MyGit's palette for the current frame. Call it at the start
// of the root content builder, before creating any widgets: SetTheme only
// affects the window root and the widgets created after the call.
func Apply(c *ui.Context) { c.SetTheme(Default(c)) }
