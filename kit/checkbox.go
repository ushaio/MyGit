package components

import "github.com/egoist/mygo/ui"

// Checkbox creates a check box toggling *checked, with a label. The label
// is also the accessible name.
func Checkbox(c *ui.Context, checked *bool, label string) ui.Element {
	row := ui.CheckboxBase(c, checked)
	state := ui.CheckOff
	if *checked {
		state = ui.CheckOn
	}
	return styleCheckbox(c, row, state, label)
}

func CheckboxState(c *ui.Context, state *ui.CheckState, label string) ui.Element {
	row := ui.CheckboxStateBase(c, state)
	return styleCheckbox(c, row, *state, label)
}

func styleCheckbox(c *ui.Context, row ui.Element, state ui.CheckState, label string) ui.Element {
	t := c.Theme()
	row.Gap(t.Space(2)).FocusRing(false)
	// Paint runs after the build pass that owns row, so its focus is read
	// now.
	on, mixed, focus := state == ui.CheckOn, state == ui.CheckMixed, row.FocusVisible()
	row.Children(func() {
		box := ui.Box(c).Size(t.Space(4), t.Space(4)).Radius(t.Space(1)).Shrink(0).PassThrough()
		border := t.Border.Mix(t.Text, 0.25)
		if !on && !mixed && row.Hovered() {
			border = t.Accent
		}
		if on || mixed {
			box.Background(t.Accent)
		} else {
			box.Background(t.Surface).Border(1, border)
		}
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if mixed {
				p.Fill(ui.Rect{X: r.X + r.W*.25, Y: r.Y + r.H*.4375, W: r.W * .5, H: r.H * .125}, t.AccentText, t.Space(.25))
			} else if on {
				var path ui.Path
				path.MoveTo(r.X+r.W*0.22, r.Y+r.H*0.52).
					LineTo(r.X+r.W*0.42, r.Y+r.H*0.71).
					LineTo(r.X+r.W*0.78, r.Y+r.H*0.31)
				p.StrokePath(&path, t.Space(0.5), t.AccentText)
			}
			if focus {
				p.FocusRing(r, [4]float32{t.Radius, t.Radius, t.Radius, t.Radius})
			}
		})
		if label != "" {
			row.Label(label)
			Text(c, label)
		}
	})
	return dimmed(row)
}
