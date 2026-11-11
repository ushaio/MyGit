package main

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/launchers"
)

// detectLaunchers finds this computer's file manager, terminals and
// development tools off the main thread.
func (s *settings) detectLaunchers(onMain func(func())) {
	go func() {
		found := launchers.Detect()
		onMain(func() {
			s.installed = found
			s.invalidate()
		})
	}()
}

// launcher is the chosen launcher of kind. The file manager has no
// preference: it is the platform's own.
func (s *settings) launcher(kind string) *launchers.Installed {
	switch kind {
	case launchers.Terminal:
		return launchers.Resolve(s.installed, kind, s.values.Terminal)
	case launchers.Editor:
		return launchers.Resolve(s.installed, kind, s.values.Editor)
	}
	return launchers.Resolve(s.installed, kind, "")
}

// launcherButtons follow the Git actions with a split "open in" control that
// opens the selected worktree in the browser, the file manager, a terminal or
// VS Code, then the built-in/external terminal menu.
func (s *settings) launcherButtons(c *ui.Context) {
	dir := s.overview.SelectedPath
	if dir == "" {
		return
	}
	s.openSplitButton(c, dir)
	s.terminalButton(c, dir)
}

// openMethodDef is one choice of the "open in" split button.
type openMethodDef struct {
	id, full, short string
	icon            func() *ui.SVG
	available       bool
}

// installedLauncher finds an installed launcher by id and kind.
func (s *settings) installedLauncher(id, kind string) *launchers.Installed {
	for i := range s.installed {
		if s.installed[i].ID == id && s.installed[i].Kind == kind {
			return &s.installed[i]
		}
	}
	return nil
}

func (s *settings) openMethodDefs(dir string) []openMethodDef {
	page := ""
	if view := s.gitView(); view != nil {
		page = view.GitHubPage()
	}
	term := s.launcher(launchers.Terminal)
	code := s.installedLauncher("vscode", launchers.Editor)
	return []openMethodDef{
		{id: "browser", full: s.text("在浏览器中打开"), short: s.text("浏览器"), icon: lucide.Globe, available: page != ""},
		{id: "folder", full: s.text("在文件资源管理器中打开"), short: s.text("文件资源管理器"), icon: launchers.Glyph(launchers.Files), available: dir != ""},
		{id: "terminal", full: s.text("在终端中打开"), short: s.text("终端"), icon: launchers.Glyph(launchers.Terminal), available: term != nil},
		{id: "code", full: s.text("在 VS Code 中打开"), short: "VS Code", icon: launchers.Glyph(launchers.Editor), available: code != nil},
	}
}

// openSplitButton is the title bar's "open in" control: the chosen method runs
// on click, and a chevron beside it chooses another.
func (s *settings) openSplitButton(c *ui.Context, dir string) {
	t := c.Theme()
	methods := s.openMethodDefs(dir)
	chosen := s.openMethod
	selected := -1
	for i, method := range methods {
		if method.id == chosen {
			selected = i
		}
	}
	if selected < 0 || !methods[selected].available {
		selected = 1 // the file manager, available with any directory
		for i, method := range methods {
			if method.id == chosen && method.available {
				selected = i
			}
		}
	}
	method := methods[selected]
	ui.Row(c).Key("open-split").Shrink(0).AlignItems(ui.Center).Gap(0).Children(func() {
		button := components.Button(c, "", components.ButtonToolbar).Shrink(0).Label(method.full).Disabled(!method.available)
		button.Padding(t.Space(1.5), t.Space(2)).Children(func() {
			components.Icon(c, method.icon()).Size(15, 15).Shrink(0)
		})
		if button.Clicked() && method.available {
			s.openProject(c, method.id, dir)
		}
		chevron := components.IconButton(c, lucide.ChevronDown(), s.text("选择打开方式"), components.IconButtonToolbar)
		chevron.Menu(func(menu *ui.Menu) {
			for _, choice := range methods {
				label := choice.full
				if !choice.available {
					label += "（" + s.text("未安装") + "）"
				}
				if menu.Item(label).Checked(choice.id == method.id).Chosen() && choice.available {
					s.openMethod = choice.id
					c.Invalidate()
				}
			}
		})
	})
}

// openProject performs one "open in" method, showing a toast on failure.
func (s *settings) openProject(c *ui.Context, id, dir string) {
	switch id {
	case "browser":
		if page := s.gitView().GitHubPage(); page != "" {
			c.OpenURL(page)
		}
	case "folder":
		go func() {
			if err := mygo.Shell.OpenPath(dir); err != nil {
				s.repositoryDispatch()(func() {
					s.toast = &ui.Toast{Title: s.text("无法打开目录"), Description: err.Error(), Type: components.ToastError}
					s.invalidate()
				})
			}
		}()
	case "terminal":
		if l := s.launcher(launchers.Terminal); l != nil {
			s.openWith(l, dir)
		}
	case "code":
		if l := s.installedLauncher("vscode", launchers.Editor); l != nil {
			s.openWith(l, dir)
		}
	}
}

// terminalButton is the title bar's terminal menu: the chosen external
// terminal, when one is installed, and the built-in terminal of the
// repository's main worktree. It stays visible even without an external
// terminal, so the built-in one is always reachable.
func (s *settings) terminalButton(c *ui.Context, dir string) {
	terminalDir := s.terminalDir()
	if terminalDir == "" {
		return
	}
	ui.Box(c).Key("launcher-" + launchers.Terminal).Children(func() {
		button := components.IconButton(c, launchers.Glyph(launchers.Terminal)(), s.text("终端菜单"), components.IconButtonToolbar)
		button.Menu(func(m *ui.Menu) {
			if dir != "" {
				if l := s.launcher(launchers.Terminal); l != nil {
					if m.Item(fmt.Sprintf(s.text("在 %s 中打开"), l.Name)).Chosen() {
						s.openWith(l, dir)
					}
				}
			}
			if m.Item(s.text("在内置终端中打开")).Chosen() {
				s.openTerminal(terminalDir)
			}
		})
	})
}

// openWith opens dir with the launcher off the main thread, showing a toast
// when it fails.
func (s *settings) openWith(l *launchers.Installed, dir string) {
	run := s.runLauncher
	if run == nil {
		run = launchers.Run
	}
	cmd, name, onMain := l.Command(dir), l.Name, s.repositoryDispatch()
	go func() {
		if err := run(cmd); err != nil {
			onMain(func() {
				s.toast = &ui.Toast{Title: fmt.Sprintf(s.text("无法打开 %s"), name), Description: err.Error(), Type: components.ToastError}
				s.invalidate()
			})
		}
	}()
}

// launcherSetting offers automatic choice, the installed launchers of kind
// and hiding the button. A saved launcher that is not installed stays listed.
func (s *settings) launcherSetting(c *ui.Context, value *string, kind, label string) {
	choices := []string{""}
	for _, l := range s.installed {
		if l.Kind == kind {
			choices = append(choices, l.ID)
		}
	}
	if *value != "" && *value != launchers.None && !slices.Contains(choices, *value) {
		choices = append(choices, *value)
	}
	choices = append(choices, launchers.None)
	chosen := *value
	if settingsSelect(c, &chosen, label, choices, func(id string) string { return s.launcherName(kind, id) }).Changed() {
		next := s.values
		if kind == launchers.Terminal {
			next.Terminal = chosen
		} else {
			next.Editor = chosen
		}
		s.save(next)
		c.Invalidate()
	}
}

// launcherName labels a choice; automatic names the launcher it resolves to.
func (s *settings) launcherName(kind, id string) string {
	switch id {
	case launchers.None:
		return s.text("不显示")
	case "":
		if l := launchers.Resolve(s.installed, kind, ""); l != nil {
			return fmt.Sprintf(s.text("自动（%s）"), l.Name)
		}
		return s.text("自动")
	}
	if l := launchers.Resolve(s.installed, kind, id); l != nil && l.ID == id {
		return l.Name
	}
	if l, ok := launchers.ByID(id); ok {
		return fmt.Sprintf(s.text("%s（未安装）"), l.Name)
	}
	return id
}
