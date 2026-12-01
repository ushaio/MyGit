package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// terminalCloseAskTimeout drops a confirmation the user did not complete, so a
// stray first click cannot leave a close button armed for good.
const terminalCloseAskTimeout = 3 * time.Second

// terminalCloseButton is the close control of one open terminal, which asks
// twice: the first click turns it into a confirmation glyph, and only the
// second closes the terminal.
func (s *settings) terminalCloseButton(c *ui.Context, tab *terminalTab, close func()) {
	t := c.Theme()
	asking := s.terminalCloseAsk == tab.id
	if asking && time.Since(s.terminalCloseAt) > terminalCloseAskTimeout {
		s.terminalCloseAsk = 0
		asking = false
	}
	icon, label := lucide.X, s.text("关闭终端")
	if asking {
		icon, label = lucide.Check, s.text("确认关闭")
	}
	button := components.IconButton(c, icon(), label, components.IconButtonCompact)
	// The glyph owns its square: in a crowded row the label gives way, so the
	// close control is never squeezed into a sliver at the row's edge.
	button.Shrink(0)
	if asking {
		button.Background(t.Danger.Alpha(.16)).TextColor(t.Danger)
	}
	if button.Clicked() {
		if asking {
			s.terminalCloseAsk = 0
			close()
			return
		}
		s.terminalCloseAsk = tab.id
		s.terminalCloseAt = time.Now()
		c.Invalidate()
	}
}

// clearTerminalCloseAsk drops a pending confirmation, which choosing another
// terminal or closing its list does.
func (s *settings) clearTerminalCloseAsk() {
	s.terminalCloseAsk = 0
}
