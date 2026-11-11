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
// reading, a switcher for every open terminal, and the change count.
func (s *settings) bottomBar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		ui.Row(c).FillWidth().Height(t.Space(7)).Shrink(0).Background(t.Surface).
			AlignItems(ui.Center).Gap(t.Space(2)).Padding(0, t.Space(2)).Children(func() {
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
			if status := s.footerStatus(); status != "" {
				components.Text(c, status).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			}
			if total := s.openTerminalCount(); total > 0 {
				s.footerTerminalSwitcher(c, total)
			}
			if s.selectedProject != nil {
				if n := s.gitView().ChangeCount(); n > 0 {
					components.Icon(c, lucide.FileDiff()).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
					components.Text(c, strconv.Itoa(n)+" "+s.text("项更改")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
				}
			}
		})
	})
}

// footerStatus names the work in progress, if any.
func (s *settings) footerStatus() string {
	switch {
	case s.scanning:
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
// by project, with search and per-terminal close, like the Wails panel.
func (s *settings) footerTerminalSwitcher(c *ui.Context, total int) {
	t := c.Theme()
	button := components.Button(c, "", components.ButtonGhost).Shrink(0).
		Label(s.text("已打开的终端")).Padding(t.Space(0.5), t.Space(1))
	button.Children(func() {
		components.Icon(c, lucide.SquareTerminal()).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
		components.Text(c, strconv.Itoa(total)).FontSize(11).TextColor(t.TextMuted)
	})
	if button.Clicked() {
		s.terminalSwitcherOpen = !s.terminalSwitcherOpen
		s.terminalSwitcherQuery = ""
		s.terminalSwitcherFocus = true
	}
	components.Popover(c, button, &s.terminalSwitcherOpen, func(panel ui.Element) {
		panel.Width(t.Space(80)).Gap(t.Space(1.5))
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
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1)).Children(func() {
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
								components.Icon(c, lucide.SquareTerminal()).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
								ui.Column(c).Grow(1).MinWidth(0).Children(func() {
									components.Text(c, s.terminalName(tab.preset)).FontSize(12).SingleLine().Ellipsis("…")
									if detail := strings.TrimSpace(tab.preset.Command); detail != "" {
										components.Text(c, detail).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
									}
								})
								if components.IconButton(c, lucide.X(), s.text("关闭终端"), components.IconButtonCompact).Clicked() {
									s.closeTerminalTab(key, index)
									if s.openTerminalCount() == 0 {
										s.terminalSwitcherOpen = false
									}
								}
							})
							if row.Clicked() {
								s.openTerminalFromFooter(key, tab.id)
								s.terminalSwitcherOpen = false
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

// openTerminalFromFooter shows a terminal from the status bar, switching to its
// project first when it belongs to another one.
func (s *settings) openTerminalFromFooter(key string, id int) {
	if terminalKey(s.overview.SelectedPath) != key {
		var target *projectNode
		walkProjects(s.projectTree, func(n *projectNode) {
			if target == nil && n.Repository && terminalKey(n.Path) == key {
				target = n
			}
		})
		if target != nil {
			s.selectProject(target, s.repositoryDispatch())
		}
	}
	tabs := s.terminalTabs[key]
	for index, tab := range tabs {
		if tab.id == id {
			s.terminalActive[key] = index
			break
		}
	}
	s.content = contentTerminal
	s.invalidate()
}
