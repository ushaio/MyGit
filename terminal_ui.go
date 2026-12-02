package main

import (
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// contentPage is the page beside the sidebar for the selected repository.
type contentPage int

const (
	contentGit contentPage = iota
	contentTerminal
)

// terminalPreset is a repository terminal's launch shortcut: the name on the
// list, the shell it runs, the command typed into that shell, and the working
// directory. Type is a terminalShell ID; empty runs the default shell.
type terminalPreset struct {
	Name    string `yaml:"name,omitempty"`
	Type    string `yaml:"type,omitempty"`
	Command string `yaml:"command,omitempty"`
	Dir     string `yaml:"dir,omitempty"`
}

// terminalTab is one running terminal of a repository. The session keeps
// running while the Git page shows, so switching pages never interrupts its
// programs, such as a development server or a coding agent.
type terminalTab struct {
	id     int
	preset terminalPreset
	term   *terminal.Terminal
}

// terminalDialog edits a launch shortcut, or makes one when its index is -1.
// common chooses the general list instead of the repository's.
type terminalDialog struct {
	open    bool
	common  bool
	key     string
	index   int
	name    string
	shell   string
	command string
	dir     string
}

// terminalDir is the directory a repository's terminals open in by default:
// the main worktree, the repository's own path.
func (s *settings) terminalDir() string {
	if s.selectedProject == nil || !s.selectedProject.Repository {
		return ""
	}
	return filepath.Clean(s.selectedProject.Path)
}

// terminalKey normalizes a repository path for the per-repository maps.
// Windows paths are case-insensitive, as samePath treats them.
func terminalKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func sameTerminalPreset(a, b terminalPreset) bool {
	return a.Name == b.Name && a.Type == b.Type && a.Command == b.Command && a.Dir == b.Dir
}

// terminalPresets lists a repository's saved launch shortcuts.
func (s *settings) terminalPresets(key string) []*terminalPreset {
	return s.state.TerminalPresets[key]
}

// terminalTabsOf lists a repository's open terminals.
func (s *settings) terminalTabsOf(key string) []*terminalTab {
	return s.terminalTabs[key]
}

// ensureTerminalMaps makes the per-repository terminal maps writable. Settings
// built before any terminal existed, or from tests, leave them nil.
func (s *settings) ensureTerminalMaps() {
	if s.terminalTabs == nil {
		s.terminalTabs = make(map[string][]*terminalTab)
	}
	if s.terminalActive == nil {
		s.terminalActive = make(map[string]int)
	}
	if s.terminalDrag == nil {
		s.terminalDrag = make(map[int]*ui.Point)
	}
	if s.terminalTabBounds == nil {
		s.terminalTabBounds = make(map[int]ui.Rect)
	}
}

// terminalActiveIndex clamps the remembered active tab of a repository.
func (s *settings) terminalActiveIndex(key string) int {
	tabs := s.terminalTabsOf(key)
	if len(tabs) == 0 {
		return -1
	}
	index := s.terminalActive[key]
	if index < 0 || index >= len(tabs) {
		return 0
	}
	return index
}

// activeTerminal returns the shown terminal of a repository, if any.
func (s *settings) activeTerminal(key string) *terminalTab {
	index := s.terminalActiveIndex(key)
	if index < 0 {
		return nil
	}
	return s.terminalTabsOf(key)[index]
}

// newTerminalTab starts one terminal of a preset. The command is typed into a
// login shell, so a finished command leaves an interactive shell in place; a
// preset without a command is just that shell.
func (s *settings) newTerminalTab(preset terminalPreset, dir string) *terminalTab {
	if preset.Dir != "" {
		dir = preset.Dir
	}
	dir = filepath.Clean(dir)
	// A shortcut saved on another machine may name a shell this one lacks, or
	// none at all: the tab runs and shows the preferred shell here.
	if !terminalShellAvailable(preset.Type) {
		preset.Type = preferredTerminalShell()
	}
	s.terminalNextTabID++
	tab := &terminalTab{id: s.terminalNextTabID, preset: preset}
	onMain := s.repositoryDispatch()
	opts := terminal.Options{
		Dir: dir,
		OnExit: func(int) {
			onMain(func() { s.invalidate() })
		},
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			// Ctrl+W inside the terminal closes the tab it belongs to, as
			// terminal apps do, instead of reaching the program.
			if key == ui.KeyW && mods&ui.Ctrl != 0 && mods&(ui.Shift|ui.Alt|ui.Super) == 0 {
				return s.closeTerminalByID(tab.id)
			}
			return false
		},
	}
	if args := terminalShellArgs(preset.Type); len(args) > 0 {
		opts.Command = append([]string{}, args...)
		if preset.Type == "wsl" {
			// Let the distribution translate the Windows directory itself.
			opts.Command = append(opts.Command, "--cd", dir)
		}
	}
	start := s.startTerminal
	if start == nil {
		start = terminal.New
	}
	term, err := start(opts)
	if err != nil {
		s.toast = &ui.Toast{Title: s.text("无法打开终端"), Description: err.Error(), Type: components.ToastError}
		s.invalidate()
		return nil
	}
	tab.term = term
	if preset.Command != "" {
		term.Send([]byte(preset.Command + "\r"))
	}
	return tab
}

func (s *settings) createTerminal(dir string) {
	if dir == "" {
		dir = s.terminalDir()
	}
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	key := terminalKey(dir)
	tab := s.newTerminalTab(terminalPreset{Type: preferredTerminalShell(), Dir: dir}, dir)
	if tab == nil {
		return
	}
	s.addTerminalTab(key, tab)
	s.showOpenTerminal(key, tab.id)
	s.terminalReveal = tab.id
}

// openTerminal shows the repository's terminal page without creating a session.
func (s *settings) openTerminal(dir string) {
	if dir == "" {
		dir = s.terminalDir()
	}
	if tab := s.activeTerminal(terminalKey(dir)); tab != nil {
		s.showOpenTerminal(terminalKey(dir), tab.id)
	} else {
		s.gh.gridOpen, s.gh.browse = false, nil
		s.content = contentTerminal
		s.invalidate()
	}
}

// openTerminalPreset opens a saved launch shortcut or selects its existing tab.
func (s *settings) openTerminalPreset(key string, preset terminalPreset) {
	dir := s.terminalDir()
	if dir == "" {
		dir = preset.Dir
	}
	s.ensureTerminalMaps()
	tabs := s.terminalTabs[key]
	for _, tab := range tabs {
		if sameTerminalPreset(tab.preset, preset) {
			s.showOpenTerminal(key, tab.id)
			return
		}
	}
	if tab := s.newTerminalTab(preset, dir); tab != nil {
		s.addTerminalTab(key, tab)
	}
	if tab := s.activeTerminal(key); tab != nil {
		s.showOpenTerminal(key, tab.id)
	}
}

// addTerminalTab appends an open terminal and makes it the shown one.
func (s *settings) addTerminalTab(key string, tab *terminalTab) {
	s.ensureTerminalMaps()
	tabs := append(s.terminalTabs[key], tab)
	s.terminalTabs[key] = tabs
	s.terminalActive[key] = len(tabs) - 1
}

// closeTerminalTab closes one terminal of a repository and forgets it. The
// saved launch shortcut stays in the list.
func (s *settings) closeTerminalTab(key string, index int) {
	s.ensureTerminalMaps()
	tabs := s.terminalTabs[key]
	if index < 0 || index >= len(tabs) {
		return
	}
	closed := tabs[index]
	if closed.term != nil {
		_ = closed.term.Close()
	}
	delete(s.terminalDrag, closed.id)
	delete(s.terminalTabBounds, closed.id)
	active := s.terminalActive[key]
	tabs = append(tabs[:index], tabs[index+1:]...)
	if len(tabs) == 0 {
		delete(s.terminalTabs, key)
		delete(s.terminalActive, key)
	} else {
		if active > index {
			active--
		}
		if active >= len(tabs) {
			active = len(tabs) - 1
		}
		if active < 0 {
			active = 0
		}
		s.terminalTabs[key] = tabs
		s.terminalActive[key] = active
	}
	s.invalidate()
}

// closeTerminalByID closes one open terminal wherever it lives, reporting
// whether it was open. The tab's own key handler uses it for Ctrl+W.
func (s *settings) closeTerminalByID(id int) bool {
	for key, tabs := range s.terminalTabs {
		for index, tab := range tabs {
			if tab.id == id {
				s.closeTerminalTab(key, index)
				return true
			}
		}
	}
	return false
}

// closeOtherTerminalTabs closes every tab of a repository but keep.
func (s *settings) closeOtherTerminalTabs(key string, keep int) {
	s.ensureTerminalMaps()
	tabs := s.terminalTabs[key]
	if keep < 0 || keep >= len(tabs) {
		return
	}
	kept := tabs[keep]
	for index, tab := range tabs {
		if index == keep {
			continue
		}
		if tab.term != nil {
			_ = tab.term.Close()
		}
		delete(s.terminalDrag, tab.id)
		delete(s.terminalTabBounds, tab.id)
	}
	s.terminalTabs[key] = []*terminalTab{kept}
	s.terminalActive[key] = 0
	s.invalidate()
}

// closeTerminalTabsAfter closes the tabs after index.
func (s *settings) closeTerminalTabsAfter(key string, index int) {
	s.ensureTerminalMaps()
	tabs := s.terminalTabs[key]
	if index < 0 || index >= len(tabs) {
		return
	}
	for _, tab := range tabs[index+1:] {
		if tab.term != nil {
			_ = tab.term.Close()
		}
		delete(s.terminalDrag, tab.id)
		delete(s.terminalTabBounds, tab.id)
	}
	tabs = tabs[:index+1]
	s.terminalTabs[key] = tabs
	if s.terminalActive[key] > index {
		s.terminalActive[key] = index
	}
	s.invalidate()
}

// reorderTerminalTab moves the tab dragged from index by offset to the slot
// its pointer ended over, between the other tabs' last laid-out centers.
func (s *settings) reorderTerminalTab(key string, from int, offset ui.Point) {
	s.ensureTerminalMaps()
	tabs := s.terminalTabs[key]
	if from < 0 || from >= len(tabs) {
		return
	}
	moved := tabs[from]
	fromBounds, ok := s.terminalTabBounds[moved.id]
	if !ok {
		return
	}
	center := fromBounds.X + offset.X + fromBounds.W/2
	to := 0
	for index, tab := range tabs {
		if index == from {
			continue
		}
		if bounds, ok := s.terminalTabBounds[tab.id]; ok && bounds.X+bounds.W/2 < center {
			to++
		}
	}
	if to < 0 {
		to = 0
	}
	if to >= len(tabs) {
		to = len(tabs) - 1
	}
	if to == from {
		if pt := s.terminalDrag[moved.id]; pt != nil {
			*pt = ui.Point{}
		}
		return
	}
	next := make([]*terminalTab, 0, len(tabs))
	next = append(next, tabs[:from]...)
	next = append(next, tabs[from+1:]...)
	next = append(next, nil)
	copy(next[to+1:], next[to:])
	next[to] = moved
	s.terminalTabs[key] = next
	s.terminalActive[key] = to
	if pt := s.terminalDrag[moved.id]; pt != nil {
		*pt = ui.Point{}
	}
	s.invalidate()
}

// closeTerminals closes every terminal on the way out.
func (s *settings) closeTerminals() {
	for _, tabs := range s.terminalTabs {
		for _, tab := range tabs {
			if tab.term != nil {
				_ = tab.term.Close()
			}
		}
	}
	s.terminalTabs = nil
	s.terminalActive = nil
	s.terminalDrag = nil
	s.terminalTabBounds = nil
}

// enterTerminal opens a repository's built-in terminal, selecting the
// repository first when its sidebar row is not the shown one.
func (s *settings) enterTerminal(node *projectNode) {
	if node == nil || !node.Repository {
		return
	}
	onMain := s.repositoryDispatch()
	if node != s.selectedProject {
		s.selectProject(node, onMain)
	}
	s.openTerminal(node.Path)
}

// chooseTerminalDirectory asks for the launch shortcut's working directory,
// starting at the one the field shows, and fills the read-only field with the
// folder chosen.
func (s *settings) chooseTerminalDirectory() {
	open := s.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	d := &s.terminalDialog
	key := d.key
	opts := mygo.OpenDialogOptions{
		Parent: s.window, Title: s.text("选择工作目录"), Message: s.text("选择终端启动时所在的文件夹。"),
		ButtonLabel: s.text("选择"), Directory: true,
	}
	opts.DefaultPath = d.dir
	if opts.DefaultPath == "" {
		opts.DefaultPath = s.terminalDir()
	}
	onMain := s.repositoryDispatch()
	// Dialog.Open waits for dismissal. Never wait inside a UI frame.
	go func() {
		paths, err := open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		onMain(func() {
			if !s.terminalDialog.open || s.terminalDialog.key != key {
				return
			}
			s.terminalDialog.dir = filepath.Clean(paths[0])
			s.invalidate()
		})
	}()
}

// openTerminalDialog edits the shortcut at index, or makes a new one when it
// is -1.
func (s *settings) openTerminalDialog(key string, index int) {
	// A new shortcut starts as the preferred shell of this machine; there is
	// no generic type, so the chooser always names a concrete one.
	d := terminalDialog{open: true, key: key, index: index, shell: preferredTerminalShell()}
	if presets := s.terminalPresets(key); index >= 0 && index < len(presets) {
		d.name, d.shell, d.command, d.dir = presets[index].Name, presets[index].Type, presets[index].Command, presets[index].Dir
		if d.shell == "" {
			d.shell = preferredTerminalShell()
		}
		if d.dir == "" {
			d.dir = s.terminalDir()
		}
	} else {
		d.dir = s.terminalDir()
	}
	s.terminalDialog = d
	s.invalidate()
}

// openCommonTerminalDialog edits a general shortcut, shown in every repository.
func (s *settings) openCommonTerminalDialog(index int) {
	d := terminalDialog{open: true, common: true, index: index, shell: preferredTerminalShell()}
	if index >= 0 && index < len(s.state.TerminalCommon) {
		preset := s.state.TerminalCommon[index]
		d.name, d.shell, d.command, d.dir = preset.Name, preset.Type, preset.Command, preset.Dir
		if d.shell == "" {
			d.shell = preferredTerminalShell()
		}
	}
	if d.dir == "" {
		d.dir = s.terminalDir()
	}
	s.terminalDialog = d
	s.invalidate()
}

// submitTerminalDialog saves the shortcut the dialog filled in. It reports
// whether the shortcut is new, so the caller can show it run.
func (s *settings) submitTerminalDialog() (*terminalPreset, bool) {
	d := &s.terminalDialog
	name := strings.TrimSpace(d.name)
	if name == "" {
		return nil, false
	}
	shell := strings.TrimSpace(d.shell)
	if shell == "" || !terminalShellAvailable(shell) {
		// A shortcut moved from another machine keeps working with the
		// preferred shell here instead of failing to start.
		shell = preferredTerminalShell()
	}
	preset := &terminalPreset{
		Name:    name,
		Type:    shell,
		Command: strings.TrimSpace(d.command),
		Dir:     strings.TrimSpace(d.dir),
	}
	list := s.state.TerminalPresets[d.key]
	if d.common {
		list = s.state.TerminalCommon
	}
	created := d.index < 0 || d.index >= len(list)
	if created {
		list = append(list, preset)
		d.index = len(list) - 1
	} else {
		*list[d.index] = *preset
	}
	if d.common {
		s.state.TerminalCommon = list
	} else {
		if s.state.TerminalPresets == nil {
			s.state.TerminalPresets = make(map[string][]*terminalPreset)
		}
		s.state.TerminalPresets[d.key] = list
	}
	d.open = false
	s.saveSidebarState()
	s.invalidate()
	return preset, created
}

// deleteTerminalPreset removes a shortcut from a repository's list.
func (s *settings) deleteTerminalPreset(key string, index int) {
	list := s.state.TerminalPresets[key]
	if index < 0 || index >= len(list) {
		return
	}
	list = append(list[:index], list[index+1:]...)
	if len(list) == 0 {
		delete(s.state.TerminalPresets, key)
	} else {
		s.state.TerminalPresets[key] = list
	}
	s.saveSidebarState()
	s.invalidate()
}

// deleteCommonTerminalPreset removes a general shortcut.
func (s *settings) deleteCommonTerminalPreset(index int) {
	list := s.state.TerminalCommon
	if index < 0 || index >= len(list) {
		return
	}
	s.state.TerminalCommon = append(list[:index], list[index+1:]...)
	s.saveSidebarState()
	s.invalidate()
}

// terminalName labels a tab: a shortcut's name, or the default shell.
func (s *settings) terminalName(preset terminalPreset) string {
	if preset.Name == "" {
		return s.text("终端")
	}
	return preset.Name
}

// pageTabSwitch switches the content between the Git page and the terminal,
// whose sessions stay alive.
func (s *settings) pageTabSwitch(c *ui.Context) {
	selected := 0
	switch s.content {
	case contentTerminal:
		selected = 1
	}
	tabs := components.Tabs(c, &selected, components.TabsSegmented, s.text("Git"), s.text("终端"))
	if tabs.List.Changed() {
		switch selected {
		case 1:
			s.openTerminal(s.terminalDir())
		default:
			s.content = contentGit
		}
		c.Invalidate()
	}
}

// terminalPage shows the terminals of the selected repository beside its list
// of saved launch shortcuts.
func (s *settings) terminalPage(c *ui.Context) {
	dir := s.terminalDir()
	if dir == "" {
		return
	}
	key := terminalKey(dir)
	t := c.Theme()
	region := ui.Row(c).Bind(&s.terminalRegion).Grow(1).FillWidth().MinHeight(0)
	if s.terminalSwitcherOpen {
		region.OnShortcut(0, ui.KeyEscape, func() {
			s.terminalSwitcherOpen = false
			c.Invalidate()
		})
	}
	region.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			s.terminalTabStrip(c, key)
			if tab := s.activeTerminal(key); tab != nil {
				ui.Column(c).Key("terminal-view:" + strconv.Itoa(tab.id)).Fill().Children(func() {
					view := terminal.View(c, tab.term).Fill().AutoFocus()
					if s.terminalFocus == tab.id {
						view.Focus()
						s.terminalFocus = 0
					}
				})
				return
			}
			// A repository picked while this page showed may have no terminal
			// yet: offer the shell instead of starting one unasked.
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).
				Gap(t.Space(1.5)).Children(func() {
				components.Text(c, s.text("选择或新建终端")).TextColor(t.TextMuted)
				if components.Button(c, s.text("新建终端"), components.ButtonSecondary).Clicked() {
					s.createTerminal(dir)
				}
			})
		})
		ui.Box(c).Width(1).Shrink(0).FillHeight().Background(t.Border)
		s.terminalList(c, key)
	})
}

// terminalTabStrip switches between a repository's open terminals, reorders
// them by dragging, and closes them from each tab's menu or the active tab's
// close button.
func (s *settings) terminalTabStrip(c *ui.Context, key string) {
	s.ensureTerminalMaps()
	tabs := s.terminalTabsOf(key)
	selected := s.terminalActiveIndex(key)
	t := c.Theme()
	buttons := make([]ui.Element, len(tabs))
	offsets := make([]*ui.Point, len(tabs))
	closed := false
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(1)).Padding(t.Space(1), 0, t.Space(1), 0).Children(func() {
		components.ScrollView(c, components.ScrollViewOptions{Axes: components.ScrollHorizontal}).Grow(1).MinWidth(0).Height(t.Space(9)).Children(func() {
			if len(tabs) == 0 {
				return
			}
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.5)).Padding(t.Space(0.5)).Radius(t.Radius).Background(t.Surface).Children(func() {
				for i, tab := range tabs {
					i, tab := i, tab
					offset := s.terminalDrag[tab.id]
					if offset == nil {
						offset = &ui.Point{}
						s.terminalDrag[tab.id] = offset
					}
					offsets[i] = offset
					variant := components.ButtonGhost
					if i == selected {
						variant = components.ButtonToolbar
					}
					button := components.Button(c.Key(tab.id), "", variant)
					button.Label(s.terminalName(tab.preset)).Gap(t.Space(1.5)).AlignItems(ui.Center)
					button.Children(func() {
						iconColor := t.TextMuted
						if i == selected {
							iconColor = t.Text
						}
						s.terminalTypeGlyph(c, tab.preset.Type, 14, iconColor)
						components.Text(c, s.terminalName(tab.preset)).FontSize(12).SingleLine()
					})
					button.Draggable(offset, ui.DraggableOptions{Axis: ui.Horizontal})
					if s.terminalReveal == tab.id {
						button.ScrollIntoView(ui.ScrollIntoViewOptions{Inline: ui.ScrollEnd})
						s.terminalReveal = 0
					}
					if button.Clicked() {
						s.showOpenTerminal(key, tab.id)
						c.Invalidate()
					}
					button.ContextMenu(func(m *ui.Menu) {
						if m.Item(s.text("关闭")).Chosen() {
							s.closeTerminalTab(key, i)
						}
						if m.Item(s.text("关闭其他")).Chosen() {
							s.closeOtherTerminalTabs(key, i)
						}
						if m.Item(s.text("关闭右侧")).Chosen() {
							s.closeTerminalTabsAfter(key, i)
						}
					})
					buttons[i] = button
				}
			})
		})
		if components.IconButton(c, lucide.Plus(), s.text("新建终端页签"), components.IconButtonCompact).Shrink(0).Clicked() {
			s.createTerminal(s.terminalDir())
		}
		// The strip's own close control asks twice as well, so a stray click
		// never ends a running shell.
		if active := s.activeTerminal(key); active != nil {
			s.terminalCloseButton(c, active, func() {
				s.closeTerminalTab(key, selected)
				closed = true
			})
		}
	})
	if closed {
		return
	}
	for i := range buttons {
		if _, _, ended := buttons[i].DragEnded(); ended {
			s.reorderTerminalTab(key, i, *offsets[i])
			return
		}
		if bounds := buttons[i].LayoutBounds(); bounds.W > 0 || bounds.H > 0 {
			s.terminalTabBounds[tabs[i].id] = bounds
		}
	}
}

// terminalList is the right side of the terminal page: a repository's saved
// launch shortcuts, with a button making another one.
// terminalList is the right rail of the terminal page: general shortcuts shown
// everywhere, then this repository's own, each a single clickable row.
func (s *settings) terminalList(c *ui.Context, key string) {
	t := c.Theme()
	common := s.state.TerminalCommon
	project := s.terminalPresets(key)
	total := len(common) + len(project)
	ui.Column(c).Width(t.Space(54)).FillHeight().Shrink(0).Background(t.Surface).Gap(t.Space(1.5)).
		Padding(t.Space(2), t.Space(1.5), t.Space(1.5), t.Space(1.5)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Text(c, s.text("快捷终端")).FontSize(13).Bold().Grow(1).MinWidth(0).SingleLine()
			if total > 0 {
				components.Text(c, strconv.Itoa(total)).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			}
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		if total == 0 {
			s.terminalListEmpty(c, key)
			return
		}
		// The project's shortcuts scroll; the general ones stay pinned to the
		// bottom of the rail, as the Wails app showed them.
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1.5)).Children(func() {
				s.terminalSection(c, key, s.text("本项目"), project, false)
			})
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		commonList := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().
			Shrink(0).MaxHeight(t.Space(40))
		commonList.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Children(func() {
				s.terminalSection(c, key, s.text("通用"), common, true)
			})
		})
	})
}

// terminalSection is one headed group of shortcuts with its own add action.
func (s *settings) terminalSection(c *ui.Context, key, title string, presets []*terminalPreset, common bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).
		Padding(t.Space(1), t.Space(1), 0, t.Space(1)).Children(func() {
		components.Text(c, title).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
		components.Text(c, strconv.Itoa(len(presets))).FontSize(10).TextColor(t.TextMuted)
		if components.IconButton(c, lucide.Plus(), s.text("新建终端"), components.IconButtonCompact).Clicked() {
			if common {
				s.openCommonTerminalDialog(-1)
			} else {
				s.openTerminalDialog(key, -1)
			}
		}
	})
	if len(presets) == 0 {
		components.Text(c, s.text("暂无")).FontSize(11).TextColor(t.TextMuted.Alpha(.8)).
			Padding(t.Space(0.5), t.Space(2), t.Space(1.5), t.Space(2))
		return
	}
	for index, preset := range presets {
		s.terminalPresetRow(c, key, index, *preset, common, s.presetRunning(*preset))
	}
}

// terminalPresetRow is one saved shortcut: terminal glyph, name and command,
// highlighted while a terminal it started is open.
func (s *settings) terminalPresetRow(c *ui.Context, key string, index int, preset terminalPreset, common, running bool) {
	t := c.Theme()
	scope := "project"
	if common {
		scope = "common"
	}
	row := ui.ButtonBase(c).Key("terminal-preset:"+scope+":"+strconv.Itoa(index)+":"+preset.Name).Label(s.terminalName(preset)).
		FillWidth().Shrink(0).Padding(t.Space(1.5), t.Space(2)).Radius(t.Radius).
		Gap(t.Space(2)).AlignItems(ui.Center)
	switch {
	case running:
		row.Background(t.Accent.Alpha(.12))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	nameColor, iconColor := t.Text, t.TextMuted
	if running {
		nameColor, iconColor = t.Accent, t.Accent
	}
	row.Children(func() {
		s.terminalTypeGlyph(c, preset.Type, 16, iconColor)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			components.Text(c, s.terminalName(preset)).FontSize(13).SingleLine().Ellipsis("…").TextColor(nameColor)
			// The glyph already names the shell, so the second line carries only
			// the command (or the working directory when there is none).
			detail := preset.Command
			if strings.TrimSpace(detail) == "" {
				detail = filepath.Base(preset.Dir)
			}
			components.Text(c, detail).FontSize(11).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
		})
		if running {
			ui.Box(c).Size(t.Space(1.5), t.Space(1.5)).Radius(t.Space(0.75)).Shrink(0).Background(t.Accent)
		}
	})
	if row.Clicked() {
		s.openTerminalPreset(key, preset)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(s.text("编辑")).Chosen() {
			if common {
				s.openCommonTerminalDialog(index)
			} else {
				s.openTerminalDialog(key, index)
			}
		}
		if m.Item(s.text("删除")).Chosen() {
			if common {
				s.deleteCommonTerminalPreset(index)
			} else {
				s.deleteTerminalPreset(key, index)
			}
		}
	})
}

// presetRunning reports whether any open terminal was started from preset.
func (s *settings) presetRunning(preset terminalPreset) bool {
	for _, tabs := range s.terminalTabs {
		for _, tab := range tabs {
			if sameTerminalPreset(tab.preset, preset) {
				return true
			}
		}
	}
	return false
}

// terminalListEmpty invites the first shortcut instead of stating emptiness.
func (s *settings) terminalListEmpty(c *ui.Context, key string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).
		Padding(t.Space(4), t.Space(2)).Children(func() {
		components.Icon(c, lucide.SquareTerminal()).Size(t.Space(7), t.Space(7)).TextColor(t.TextMuted.Alpha(.45))
		components.Text(c, s.text("还没有快捷终端")).FontSize(12).Bold().TextColor(t.Text)
		components.Text(c, s.text("保存常用命令，点一下就能启动。")).FontSize(11).Wrap().TextColor(t.TextMuted)
		if components.Button(c, s.text("新建终端"), components.ButtonPrimary).Clicked() {
			s.openTerminalDialog(key, -1)
		}
	})
}

// terminalDialogView is the form making or editing a launch shortcut.
func (s *settings) terminalDialogView(c *ui.Context) {
	d := &s.terminalDialog
	if !d.open {
		return
	}
	title, action := s.text("新建终端"), s.text("创建")
	if d.index >= 0 {
		title, action = s.text("编辑终端"), s.text("保存")
	}
	ui.Box(c).Key("terminal-dialog").Absolute().Children(func() {
		components.Dialog(c, &d.open, components.DialogOptions{Label: title}, func(panel ui.Element) {
			t := c.Theme()
			panel.Width(t.Space(100))
			components.Text(c, title).Bold().FontSize(t.Rem(1.1))
			field := func(label string, value *string, placeholder string, focus bool) {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Text(c, label).Width(t.Space(16)).Shrink(0).TextColor(t.TextMuted)
					box := components.TextBox(c, value, components.TextBoxOptions{}).
						Grow(1).Label(label).Placeholder(placeholder)
					if focus {
						box.AutoFocus()
					}
				})
			}
			dirField := func(label string, value *string) {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Text(c, label).Width(t.Space(16)).Shrink(0).TextColor(t.TextMuted)
					ui.Box(c).Grow(1).MinWidth(0).Children(func() {
						components.TextBox(c, value, components.TextBoxOptions{ReadOnly: true, LeadingIcon: lucide.Folder()}).
							FillWidth().Label(label)
						// The folder icon inside the field opens the picker; the
						// field stays read-only so only the picker sets its path.
						pick := ui.ButtonBase(c).Absolute().Left(t.Space(1.5)).Top(t.Space(1.5)).
							Width(t.Space(7)).Height(t.Space(6)).Cursor(ui.CursorPointer).
							Label(s.text("选择工作目录")).Tooltip(s.text("选择工作目录"))
						if pick.Clicked() {
							s.chooseTerminalDirectory()
						}
					})
				})
			}
			// The type chooser leads the form: it decides which shell runs
			// the command, and each shell carries its own real icon.
			typeField := func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Text(c, s.text("终端类型")).Width(t.Space(16)).Shrink(0).TextColor(t.TextMuted)
					shell := d.shell
					sel := components.Select(c, &shell)
					sel.Trigger.Grow(1).Basis(0).MinWidth(0).Gap(t.Space(1.5)).AlignItems(ui.Center).
						Label(s.text("终端类型")).Children(func() {
						s.terminalTypeGlyph(c, shell, 16, t.TextMuted)
						components.Text(c, s.terminalShellLabel(shell)).SingleLine().MinWidth(0).Ellipsis("…")
					})
					sel.Popup(func(panel ui.Element) {
						for _, option := range terminalShellCatalog() {
							option := option
							item := sel.Item(option.ID)
							item.Disabled(!option.Available).Gap(t.Space(1.5)).AlignItems(ui.Center).
								Label(s.text(option.Label))
							item.Children(func() {
								s.terminalTypeGlyph(c, option.ID, 16, t.TextMuted)
								components.Text(c, s.text(option.Label)).SingleLine().Grow(1).MinWidth(0)
								if !option.Available {
									components.Text(c, s.text("未安装")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
								}
							})
						}
					})
					if sel.Trigger.Changed() {
						d.shell = shell
						c.Invalidate()
					}
				})
			}
			ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
				typeField()
				field(s.text("名称"), &d.name, s.text("名称"), true)
				field(s.text("启动命令"), &d.command, "npm run dev", false)
				dirField(s.text("工作目录"), &d.dir)
			})
			ready := strings.TrimSpace(d.name) != ""
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(t.Space(2)).Children(func() {
				if components.Button(c, s.text("取消"), components.ButtonSecondary).Clicked() {
					d.open = false
				}
				if components.Button(c, action, components.ButtonPrimary).Disabled(!ready).Clicked() {
					if preset, created := s.submitTerminalDialog(); created && preset != nil {
						s.openTerminalPreset(s.terminalDialog.key, *preset)
					}
				}
			})
		})
	})
}
