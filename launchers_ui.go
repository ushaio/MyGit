package main

import (
	"fmt"
	"slices"
	"strings"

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

// launcherButtons is the title bar's "open in" split control: it opens the
// selected worktree in the browser, the file manager, a terminal or the
// editor, with a chevron beside it choosing which.
func (s *settings) launcherButtons(c *ui.Context) {
	dir := s.overview.SelectedPath
	if dir == "" {
		return
	}
	s.openSplitButton(c, dir)
}

// openMethodDef is one choice of the "open in" control.
type openMethodDef struct {
	id, full, short string
	// path is the program or bundle whose own icon the choice shows, empty
	// for the browser, which has no program of its own.
	path string
	icon func() *ui.SVG
	// available reports whether the method can run now: the browser needs a
	// repository page, the others an installed program.
	available bool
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
	files := s.launcher(launchers.Files)
	term := s.launcher(launchers.Terminal)
	code := s.installedLauncher("vscode", launchers.Editor)
	filesPath, termPath, codePath := "", "", ""
	if files != nil {
		filesPath = files.Path
	}
	if term != nil {
		termPath = term.Path
	}
	if code != nil {
		codePath = code.Path
	}
	return []openMethodDef{
		{id: "browser", full: s.text("在浏览器中打开"), short: s.text("浏览器"),
			icon: lucide.Globe, available: page != ""},
		{id: "folder", full: s.text("在文件资源管理器中打开"), short: s.text("文件资源管理器"),
			path: filesPath, icon: launchers.Glyph(launchers.Files), available: dir != ""},
		{id: "terminal", full: s.text("在终端中打开"), short: s.text("终端"),
			path: termPath, icon: launchers.Glyph(launchers.Terminal), available: term != nil},
		{id: "code", full: s.text("在 VS Code 中打开"), short: "VS Code",
			path: codePath, icon: launchers.Glyph(launchers.Editor), available: code != nil},
	}
}

// splitFace returns the shell color of the split control and its hover,
// pressed and shadow shades: the raised face a toolbar button has, so the
// control matches the segmented tabs beside it.
func splitFace(t *ui.Theme) (face, hover, pressed, shadow ui.Color) {
	if t.Dark {
		return t.SurfaceHover, t.SurfaceHover.Mix(t.Text, 0.08), t.SurfacePressed, ui.RGBA(0, 0, 0, 0.4)
	}
	return t.Surface, t.SurfaceHover, t.SurfacePressed, ui.RGBA(0, 0, 0, 0.14)
}

// splitRadius is the corner radius of each half of the split control: the
// halves join at the middle with square corners, so the two read as one
// control, and keep the outer edge of a toolbar button.
func splitRadius(radius float32, left bool) (tl, tr, br, bl float32) {
	if left {
		return radius, 0, 0, radius
	}
	return 0, radius, radius, 0
}

// openSplitButton is the title bar's "open in" control: pressing the main half
// runs the chosen method, and the chevron half lists the others in a panel
// drawn inside the window, each with the real icon of the program it starts.
func (s *settings) openSplitButton(c *ui.Context, dir string) {
	t := c.Theme()
	methods := s.openMethodDefs(dir)
	// Without a saved choice, the file manager leads: it is the one method
	// that always works, and the one a project is opened with most often.
	selected := -1
	for i, method := range methods {
		if method.id == s.openMethod && method.available {
			selected = i
		}
	}
	if selected < 0 {
		// A method that cannot run here, such as a browser with no repository
		// page, gives way to the file manager, which always can.
		for i, method := range methods {
			if method.id == "folder" {
				selected = i
			}
		}
	}
	method := methods[selected]
	face, hover, pressed, shadow := splitFace(t)
	// One shell holds both halves: a single border and shadow, so no seam and
	// no clipped edge shows between them.
	ui.Row(c).Key("open-split").Shrink(0).Height(t.Space(9)).
		AlignItems(ui.Center).Background(face).Radius(t.Radius).
		Border(1, t.Border.Alpha(0.8)).Shadow(0, 1, 2, 0, shadow.Alpha(0.5)).Children(func() {
		main := ui.ButtonBase(c).Key("open-split-main").Label(method.full).Shrink(0).FillHeight().
			Padding(0, t.Space(2.5)).Gap(t.Space(1.5)).AlignItems(ui.Center).
			Radius(splitRadius(t.Radius, true))
		switch {
		case main.Pressed():
			main.Background(pressed)
		case main.Hovered():
			main.Background(hover)
		}
		main.Children(func() {
			s.launcherGlyph(c, method.path, method.icon, 15)
		})
		if main.Clicked() && method.available {
			s.openProject(c, method.id, dir)
		}
		// A hairline marks the join without cutting the shell in two.
		ui.Box(c).Width(1).Height(t.Space(4.5)).Shrink(0).Background(t.Border.Alpha(0.8))
		chevron := ui.ButtonBase(c).Key("open-split-chevron").Label(s.text("选择打开方式")).
			Shrink(0).FillHeight().Padding(0, t.Space(1.5)).AlignItems(ui.Center).
			Radius(splitRadius(t.Radius, false))
		switch {
		case chevron.Pressed(), s.openMenuOpen && chevron.Hovered():
			chevron.Background(pressed)
		case chevron.Hovered():
			chevron.Background(hover)
		}
		chevron.Children(func() { components.Icon(c, lucide.ChevronDown()).Size(15, 15) })
		if chevron.Clicked() {
			s.openMenuOpen = !s.openMenuOpen
			c.Invalidate()
		}
		s.openMethodMenu(c, chevron, methods, method.id)
	})
}

// openMethodMenu draws the list of "open in" methods under the chevron. The
// panel is a popover, so it flips above the control and stays inside the
// window rather than spilling past its edge as a system menu does.
func (s *settings) openMethodMenu(c *ui.Context, anchor ui.Element, methods []openMethodDef, chosen string) {
	if !s.openMenuOpen {
		// PopoverBase rebuilds the panel each frame; calling it closed keeps
		// the anchor's own state in step with the app's.
		return
	}
	t := c.Theme()
	components.Popover(c, anchor, &s.openMenuOpen, func(panel ui.Element) {
		// The panel is wider than the labels need, so a long method name is
		// never cut off and the marks line up in their own column.
		panel.Width(t.Space(66)).Padding(t.Space(1)).Gap(t.Space(0.5))
		for _, choice := range methods {
			choice := choice
			row := ui.ButtonBase(c).Key("open-method:"+choice.id).Label(choice.full).
				FillWidth().Shrink(0).Padding(t.Space(1.5), t.Space(2)).
				Radius(t.Radius).Gap(t.Space(1.5)).AlignItems(ui.Center).
				Disabled(!choice.available)
			switch {
			case choice.id == chosen:
				row.Background(t.Text.Alpha(.08))
			case row.Hovered() && choice.available:
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				// The real icon of the program, so the list reads like the
				// system's own "open with".
				s.launcherGlyph(c, choice.path, choice.icon, 16)
				label := choice.full
				if !choice.available {
					// The brackets belong to the sentence, so each language
					// gets its own, not the Chinese pair in English UI.
					label = s.unavailableLabel(choice.full)
				}
				components.Text(c, label).FontSize(12).Grow(1).MinWidth(0).
					SingleLine().Ellipsis("…")
				// A fixed mark column keeps every label's start aligned,
				// whether or not its row is the chosen one.
				ui.Box(c).Key("open-method-mark:"+choice.id).Size(t.Space(4), t.Space(4)).
					Shrink(0).Children(func() {
					if choice.id == chosen {
						components.Icon(c, lucide.Check()).Size(14, 14)
					}
				})
			})
			if row.Clicked() && choice.available {
				s.chooseOpenMethod(choice.id)
			}
		}
	})
}

// unavailableLabel marks a method that cannot run here, in the bracket pair
// the language uses.
func (s *settings) unavailableLabel(name string) string {
	if strings.HasPrefix(strings.ToLower(s.language()), "zh") {
		return name + "（" + s.text("未安装") + "）"
	}
	return name + " (" + s.text("未安装") + ")"
}

// chooseOpenMethod remembers the method the main half runs and closes the
// list, which a chosen row does. It returns without drawing anything.
func (s *settings) chooseOpenMethod(id string) {
	s.openMethod = id
	s.openMenuOpen = false
	s.invalidate()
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

// openMethodPath is the program a method shows the icon of, empty for the
// browser.
func openMethodPath(methods []openMethodDef, id string) string {
	for _, method := range methods {
		if method.id == id {
			return method.path
		}
	}
	return ""
}

// openMethodLabel names a method's program, for tests and tooltips.
func openMethodLabel(methods []openMethodDef, id string) string {
	for _, method := range methods {
		if method.id == id {
			return method.full
		}
	}
	return ""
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
