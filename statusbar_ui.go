package main

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// bottomBar is the window's status strip: the shown path, what the app is
// reading, the list of every open terminal, and the change count. Every item
// keeps its place, with its own width and an empty face until it has
// something to say, so the row never reflows.
func (s *settings) bottomBar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		ui.Row(c).FillWidth().Height(t.Space(7)).Shrink(0).Background(t.Surface).
			AlignItems(ui.Center).Gap(t.Space(2.5)).
			// Padding is top, right, bottom, left: the right edge gets the
			// larger gap, so the last item never sits against the window.
			Padding(0, t.Space(3.5), 0, t.Space(2)).Children(func() {
			path := s.overview.SelectedPath
			if path == "" && s.selectedProject != nil {
				path = s.selectedProject.Path
			}
			label := path
			if label == "" {
				label = s.text("未选择项目")
			}
			components.Text(c, label).FontSize(11).TextColor(t.TextMuted).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Selectable()
			// The reading sits left of the two right-hand items, each in its own
			// slot: no item overlays another, and a reading appearing never
			// pushes them around.
			ui.Row(c).Key("footer-status").Shrink(0).Width(t.Space(26)).
				Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if status := s.footerStatus(); status != "" {
					components.Text(c, status).FontSize(11).TextColor(t.TextMuted).
						SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				}
			})
			s.footerTerminalSwitcher(c, s.openTerminalCount())
			s.footerChangeCount(c)
		})
	})
}

// footerChangeCount shows the selected worktree's change count. The slot keeps
// its width, drawn plainly until a worktree has changes, so it never jumps.
func (s *settings) footerChangeCount(c *ui.Context) {
	t := c.Theme()
	// The slot is wide enough for a count of several digits, so a growing count
	// never resizes it or moves its neighbours.
	ui.Row(c).Key("footer-changes").Shrink(0).Width(t.Space(17)).
		Justify(ui.End).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
		n := s.changeCount()
		components.Icon(c, lucide.FileDiff()).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
		components.Text(c, strconv.Itoa(n)+" "+s.text("项更改")).FontSize(11).
			TextColor(t.TextMuted).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
}

// changeCount is the selected worktree's number of changes. Tests replace
// changeCountFn to stand in for a worktree.
func (s *settings) changeCount() int {
	if s.changeCountFn != nil {
		return s.changeCountFn()
	}
	if s.selectedProject == nil {
		return 0
	}
	return s.gitView().ChangeCount()
}

// footerStatus names the work in progress, if any.
func (s *settings) footerStatus() string {
	switch {
	case s.scanning || s.choosingDirectory || s.projectImport != nil && s.projectImport.scanning:
		return s.text("正在扫描…")
	case s.overview.Loading:
		return s.text("正在读取…")
	case s.repo.view != nil && s.repo.view.Loading():
		return s.text("正在读取…")
	}
	return ""
}

// openTerminalCount counts the terminals open in every repository.
func (s *settings) openTerminalCount() int {
	total := 0
	for _, tabs := range s.terminalTabs {
		total += len(tabs)
	}
	return total
}

// footerTerminalSwitcher opens a floating list of every open terminal, grouped
// by project, with search and per-terminal close, as the Wails app showed it.
// The button holds a fixed width so the status bar never shifts while the
// terminals open and close.
func (s *settings) footerTerminalSwitcher(c *ui.Context, total int) {
	t := c.Theme()
	// The button always shows its glyph and count slot, and holds the same
	// width with no terminal open, wide enough for a two-digit count, so the
	// row does not reflow as terminals come and go.
	button := components.Button(c, "", components.ButtonGhost).Shrink(0).
		Width(t.Space(10)).Justify(ui.Center).
		Label(s.text("已打开的终端")).Padding(t.Space(0.5), t.Space(1))
	button.Tooltip(s.text("已打开的终端"))
	button.Gap(t.Space(1)).Children(func() {
		components.Icon(c, lucide.SquareTerminal()).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
		components.Text(c, strconv.Itoa(total)).FontSize(11).TextColor(t.TextMuted).Shrink(0)
	})
	if s.terminalSwitcherOpen {
		button.Background(t.Text.Alpha(.06))
	}
	if button.Clicked() {
		s.terminalSwitcherOpen = !s.terminalSwitcherOpen
		s.terminalSwitcherQuery = ""
		s.terminalSwitcherFocus = true
	}
	if total == 0 {
		// Nothing to list, so the popover stays closed.
		s.terminalSwitcherOpen = false
		return
	}
	panel := components.Popover(c, button, &s.terminalSwitcherOpen, func(panel ui.Element) {
		panel.Width(t.Space(84)).Gap(t.Space(1.5))
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Text(c, s.text("已打开的终端")).FontSize(12).Bold().Grow(1).MinWidth(0).SingleLine()
			components.Text(c, strconv.Itoa(s.openTerminalCount())).FontSize(11).TextColor(t.TextMuted)
		})
		search := components.TextBox(c, &s.terminalSwitcherQuery, components.TextBoxOptions{
			LeadingIcon: lucide.Search(),
		}).FillWidth().Placeholder(s.text("搜索终端…"))
		if s.terminalSwitcherFocus {
			search.AutoFocus()
			s.terminalSwitcherFocus = false
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		query := strings.ToLower(strings.TrimSpace(s.terminalSwitcherQuery))
		keys := make([]string, 0, len(s.terminalTabs))
		for key, tabs := range s.terminalTabs {
			if len(tabs) > 0 {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		shown := 0
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Height(t.Space(70))
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1.5)).Children(func() {
				for _, key := range keys {
					key := key
					tabs := s.terminalTabs[key]
					label := s.terminalProjectLabel(key)
					path := s.terminalProjectPath(key)
					matches := make([]*terminalTab, 0, len(tabs))
					for _, tab := range tabs {
						name := strings.ToLower(s.terminalName(tab.preset))
						if query == "" || strings.Contains(name, query) ||
							strings.Contains(strings.ToLower(label), query) || strings.Contains(strings.ToLower(path), query) {
							matches = append(matches, tab)
						}
					}
					if len(matches) == 0 {
						continue
					}
					shown += len(matches)
					ui.Column(c).FillWidth().Shrink(0).Gap(1).Children(func() {
						components.Text(c, label).FontSize(11).Bold().SingleLine().Ellipsis("…")
						components.Text(c, path).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
						for index, tab := range tabs {
							index, tab := index, tab
							included := false
							for _, match := range matches {
								if match == tab {
									included = true
								}
							}
							if !included {
								continue
							}
							row := ui.ButtonBase(c).Key("footer-terminal:"+key+":"+strconv.Itoa(tab.id)).
								Label(s.terminalName(tab.preset)).FillWidth().Shrink(0).
								Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).
								Gap(t.Space(1.5)).AlignItems(ui.Center)
							if row.Hovered() {
								row.Background(t.SurfaceHover)
							}
							row.Children(func() {
								s.terminalTypeGlyph(c, tab.preset.Type, 15, t.TextMuted)
								ui.Column(c).Grow(1).MinWidth(0).Children(func() {
									components.Text(c, s.terminalName(tab.preset)).FontSize(12).SingleLine().Ellipsis("…")
									if detail := strings.TrimSpace(tab.preset.Command); detail != "" {
										components.Text(c, detail).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
									}
								})
								s.terminalCloseButton(c, tab, func() {
									s.closeTerminalTab(key, index)
									if s.openTerminalCount() == 0 {
										s.terminalSwitcherOpen = false
									}
								})
							})
							if row.Clicked() {
								s.showOpenTerminal(key, tab.id)
							}
						}
					})
				}
			})
		})
		if shown == 0 {
			components.Text(c, s.text("没有匹配的终端")).FontSize(11).TextColor(t.TextMuted).Padding(t.Space(2), 0)
		}
	})
	region := c.Resolve(s.terminalRegion)
	if panel.Dismissed() && region.Valid() && region.PressedInside() {
		s.terminalSwitcherOpen = true
	}
}

// terminalProjectPath is the real path of a terminal key, for display.
func (s *settings) terminalProjectPath(key string) string {
	path := ""
	walkProjects(s.projectTree, func(n *projectNode) {
		if path == "" && n.Repository && terminalKey(n.Path) == key {
			path = n.Path
		}
	})
	if path == "" {
		path = key
	}
	return path
}

// terminalProjectLabel names the project a terminal key belongs to.
func (s *settings) terminalProjectLabel(key string) string {
	label := ""
	walkProjects(s.projectTree, func(n *projectNode) {
		if label == "" && n.Repository && terminalKey(n.Path) == key {
			label = filepath.Base(n.Path)
		}
	})
	if label == "" {
		label = filepath.Base(key)
	}
	return label
}
