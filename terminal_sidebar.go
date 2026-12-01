package main

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// terminalRowsExpanded reports whether a repository's terminal list is open in
// the sidebar. It starts closed, so the tree stays as calm as before until the
// user asks for the terminals.
func (s *settings) terminalRowsExpanded(key string) bool {
	return s.state.TerminalRowsOpen != nil && s.state.TerminalRowsOpen[key]
}

// toggleTerminalRows opens or closes a repository's terminal list.
func (s *settings) toggleTerminalRows(key string) {
	if s.state.TerminalRowsOpen == nil {
		s.state.TerminalRowsOpen = make(map[string]bool)
	}
	s.state.TerminalRowsOpen[key] = !s.state.TerminalRowsOpen[key]
	s.saveSidebarState()
	s.invalidate()
}

// projectTerminalBadge is the control a repository row carries on its right
// while terminals run: the number of open terminals and a disclosure arrow.
// Clicking either part toggles the list, so the pair reads as one control.
func (s *settings) projectTerminalBadge(c *ui.Context, node *projectNode, key string, count int) {
	if count == 0 {
		return
	}
	t := c.Theme()
	expanded := s.terminalRowsExpanded(key)
	badge := ui.ButtonBase(c).Key("terminal-badge:"+key).
		Label(s.text("终端")+" "+strconv.Itoa(count)).
		Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.5)).
		Padding(t.Space(0.25), t.Space(1)).Radius(t.Radius).
		Background(t.Accent.Alpha(.14))
	badge.Children(func() {
		components.Text(c, strconv.Itoa(count)).FontSize(10).Bold().
			TextColor(t.Accent).Shrink(0).Padding(0, t.Space(0.5))
		arrow := lucide.ChevronRight
		if expanded {
			arrow = lucide.ChevronDown
		}
		components.Icon(c, arrow()).Size(12, 12).Shrink(0).TextColor(t.Accent)
	})
	// The badge is its own control inside the row, so it opens the list
	// without also switching the shown project.
	if badge.Clicked() {
		s.toggleTerminalRows(key)
	}
}

// projectTerminalRows lists the terminals a repository has open: each open
// session, and the whole list only while the row's badge is expanded. Saved
// shortcuts that are not running are not listed here; they live in the
// terminal page's rail and each row's menu.
func (s *settings) projectTerminalRows(c *ui.Context, node *projectNode, depth int) {
	key := terminalKey(node.Path)
	tabs := s.terminalTabsOf(key)
	if len(tabs) == 0 {
		return
	}
	t := c.Theme()
	indent := t.Space(2) + t.Space(4)*float32(depth)
	if !s.terminalRowsExpanded(key) {
		return
	}
	active := s.terminalActiveIndex(key)
	selected := s.content == contentTerminal && !s.showingGitHub() &&
		s.terminalDir() != "" && terminalKey(s.terminalDir()) == key
	ui.Column(c).Key("terminals:"+key).FillWidth().Shrink(0).Gap(t.Space(0.25)).
		Padding(t.Space(0.5), 0, t.Space(1), 0).Children(func() {
		for index, tab := range tabs {
			index, tab := index, tab
			shown := selected && index == active
			nameColor, iconColor := t.TextMuted, t.TextMuted
			if shown {
				nameColor, iconColor = t.Accent, t.Accent
			}
			// The row's indents live on a wrapper rather than a margin: a
			// margin on a full-width row pushes its contents past the
			// sidebar's edge, where the close control was cut off. The right
			// inset also keeps the glyph clear of a scrollbar that appears
			// over the list.
			ui.Column(c).Key("sidebar-terminal:"+key+":"+strconv.Itoa(tab.id)).FillWidth().Shrink(0).
				Padding(0, t.Space(2), 0, indent).Children(func() {
				row := ui.ButtonBase(c).
					Label(s.terminalName(tab.preset)).Role(ui.RoleTreeItem).AccessSelected(shown).FillWidth().Shrink(0).
					Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).
					Gap(t.Space(1.5)).AlignItems(ui.Center)
				switch {
				case shown:
					// The shown terminal carries the accent rail; its row keeps the
					// page's surface so it reads as a list row, not a second card.
					row.Background(t.Text.Alpha(.04))
				case row.Hovered():
					row.Background(t.SurfaceHover)
				}
				row.Children(func() {
					s.terminalTypeGlyph(c, tab.preset.Type, 14, iconColor)
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						components.Text(c, s.terminalName(tab.preset)).FontSize(12).SingleLine().
							Ellipsis("…").TextColor(nameColor)
						if detail := strings.TrimSpace(tab.preset.Command); detail != "" {
							components.Text(c, detail).FontSize(10).TextColor(t.TextMuted).
								SingleLine().Ellipsis("…")
						}
					})
					// The row's close control asks twice, like the others.
					s.terminalCloseButton(c, tab, func() { s.closeTerminalByID(tab.id) })
				})
				if shown {
					row.DrawOver(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X, Y: r.Y + t.Space(1), W: 2, H: r.H - 2*t.Space(1)}, t.Accent, 1)
					})
				}
				if row.Clicked() {
					s.showOpenTerminal(key, tab.id)
				}
				row.ContextMenu(func(m *ui.Menu) {
					if m.Item(s.text("关闭")).Chosen() {
						s.closeTerminalByID(tab.id)
					}
					if m.Item(s.text("关闭其他")).Chosen() {
						s.closeOtherTerminalTabs(key, index)
					}
				})
			})
		}
	})
}

// showOpenTerminal makes an already-open terminal the shown one on the terminal
// page.
func (s *settings) showOpenTerminal(key string, id int) {
	for index, tab := range s.terminalTabs[key] {
		if tab.id == id {
			if s.terminalDir() == "" || terminalKey(s.terminalDir()) != key {
				var target *projectNode
				walkProjects(s.projectTree, func(node *projectNode) {
					if target == nil && node.Repository && terminalKey(node.Path) == key {
						target = node
					}
				})
				if target == nil {
					return
				}
				s.selectProject(target, s.repositoryDispatch())
			}
			s.ensureTerminalMaps()
			s.terminalActive[key] = index
			s.terminalFocus = id
			s.clearTerminalCloseAsk()
			s.gh.gridOpen, s.gh.browse = false, nil
			s.content = contentTerminal
			s.invalidate()
			return
		}
	}
}
