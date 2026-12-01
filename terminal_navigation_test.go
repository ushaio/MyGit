package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestTerminalCreationIsExplicit(t *testing.T) {
	dir := t.TempDir()
	s := &settings{systemLanguage: "zh-CN", selectedProject: &projectNode{Path: dir, Repository: true}}
	started := 0
	s.startTerminal = func(options terminal.Options) (*terminal.Terminal, error) {
		started++
		if options.Dir != dir {
			t.Errorf("terminal started in %q, want %q", options.Dir, dir)
		}
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		options.Conn = terminalNavigationConn{reader}
		return terminal.New(options)
	}
	t.Cleanup(s.closeTerminals)
	page := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			s.pageTabSwitch(c)
			if s.content == contentTerminal {
				s.terminalPage(c)
			}
		})
	}, 1000, 600)
	if err := page.Click("终端"); err != nil {
		t.Fatal(err)
	}
	if started != 0 || s.openTerminalCount() != 0 {
		t.Fatal("entering terminal page created a process")
	}
	key := terminalKey(dir)
	for want := 1; want <= 2; want++ {
		if err := page.Click("新建终端页签"); err != nil {
			t.Fatal(err)
		}
		page.Frame()
		if started != want || len(s.terminalTabsOf(key)) != want || s.terminalActiveIndex(key) != want-1 {
			t.Fatalf("plus did not append/select terminal %d", want)
		}
		if !page.Focused("Terminal") {
			t.Fatal("new terminal was not focused")
		}
	}
	first := s.terminalTabsOf(key)[0]
	s.openTerminalPreset(key, terminalPreset{Name: "dev", Type: preferredTerminalShell(), Command: "echo ready", Dir: dir})
	page.Frame()
	if started != 3 || len(s.terminalTabsOf(key)) != 3 || s.terminalTabsOf(key)[0] != first {
		t.Fatal("preset replaced a manually created shell")
	}
	s.openTerminalPreset(key, s.activeTerminal(key).preset)
	if started != 3 {
		t.Fatal("existing preset started another process")
	}
	for _, tab := range append([]*terminalTab(nil), s.terminalTabsOf(key)...) {
		s.closeTerminalByID(tab.id)
	}
	page.Frame()
	s.openTerminal(dir)
	page.Frame()
	if started != 3 || s.openTerminalCount() != 0 || s.content != contentTerminal {
		t.Fatal("closing last terminal or revisiting recreated a shell")
	}
	if _, ok := page.Find("新建终端页签"); !ok {
		t.Fatal("empty page lost plus button")
	}
	if err := page.Click("新建终端"); err != nil {
		t.Fatal(err)
	}
	if started != 4 || s.openTerminalCount() != 1 {
		t.Fatal("empty-state creation did not start one terminal")
	}
}

func TestTerminalCreateFailurePreservesExistingSession(t *testing.T) {
	dir := t.TempDir()
	key := terminalKey(dir)
	first := &terminalTab{id: 1}
	s := &settings{systemLanguage: "zh-CN", selectedProject: &projectNode{Path: dir, Repository: true}, terminalNextTabID: 1}
	s.addTerminalTab(key, first)
	s.startTerminal = func(terminal.Options) (*terminal.Terminal, error) { return nil, errors.New("start failed") }
	page := ui.NewTester(func(c *ui.Context) { s.terminalTabStrip(c, key) }, 500, 60)
	if err := page.Click("新建终端页签"); err != nil {
		t.Fatal(err)
	}
	if len(s.terminalTabsOf(key)) != 1 || s.activeTerminal(key) != first {
		t.Fatal("failed creation changed existing session")
	}
	if s.toast == nil || s.toast.Description != "start failed" {
		t.Fatal("launch failure was not reported")
	}
}

func TestTerminalPlusRemainsVisibleWithManyTabs(t *testing.T) {
	dir := t.TempDir()
	key := terminalKey(dir)
	s := &settings{systemLanguage: "zh-CN", selectedProject: &projectNode{Path: dir, Repository: true}}
	for id := 1; id <= 12; id++ {
		s.addTerminalTab(key, &terminalTab{id: id, preset: terminalPreset{Name: fmt.Sprintf("Terminal %d", id)}})
	}
	s.terminalNextTabID = 12
	s.startTerminal = func(options terminal.Options) (*terminal.Terminal, error) {
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		options.Conn = terminalNavigationConn{reader}
		return terminal.New(options)
	}
	t.Cleanup(s.closeTerminals)
	page := ui.NewTester(func(c *ui.Context) { s.terminalTabStrip(c, key) }, 340, 60)
	area, found := page.Find("新建终端页签")
	if !found || area.W <= 0 || area.X < 0 || area.X+area.W > 340 {
		t.Fatalf("plus hidden by tabs: %+v", area)
	}
	if err := page.Click("新建终端页签"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	added, found := page.Find("终端")
	if !found || added.W <= 0 || added.X < 0 || added.X+added.W > area.X {
		t.Fatalf("new tab not revealed: %+v", added)
	}
}

func TestSidebarTerminalNavigation(t *testing.T) {
	dir := t.TempDir()
	a := &projectNode{Path: filepath.Join(dir, "a"), Repository: true}
	b := &projectNode{Path: filepath.Join(dir, "b"), Repository: true}
	keyA, keyB := terminalKey(a.Path), terminalKey(b.Path)
	s := &settings{
		systemLanguage: "en", selectedProject: a,
		projectTree: &projectNode{Children: []*projectNode{a, b}},
		repo:        repositoryState{dispatch: func(func()) {}},
		terminalTabs: map[string][]*terminalTab{
			keyA: {{id: 1, preset: terminalPreset{Name: "A dev"}}},
			keyB: {{id: 2, preset: terminalPreset{Name: "B dev"}}, {id: 3, preset: terminalPreset{Name: "B test"}}},
		},
		terminalActive: map[string]int{keyA: 0, keyB: 0},
		state:          sidebarState{TerminalRowsOpen: map[string]bool{keyA: true, keyB: true}},
	}
	t.Cleanup(s.cancelWorktrees)
	page := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			s.projectTerminalRows(c, a, 0)
			s.projectTerminalRows(c, b, 0)
		})
	}, 300, 400)
	checkSelected := func(want string) {
		t.Helper()
		for _, name := range []string{"A dev", "B dev", "B test"} {
			info, ok := page.Access(name)
			if !ok || info.Selected != (name == want) {
				t.Fatalf("%s selected = %v, want %v", name, info.Selected, name == want)
			}
		}
	}
	checkSelected("")
	for _, step := range []struct {
		name string
		node *projectNode
		id   int
	}{{"B test", b, 3}, {"B dev", b, 2}, {"A dev", a, 1}} {
		if err := page.Click(step.name); err != nil {
			t.Fatal(err)
		}
		page.Frame()
		if s.selectedProject != step.node || s.content != contentTerminal {
			t.Fatalf("clicking %s did not show its repository terminal page", step.name)
		}
		if got := s.activeTerminal(terminalKey(s.terminalDir())); got == nil || got.id != step.id {
			t.Fatalf("clicking %s showed the wrong terminal: %+v", step.name, got)
		}
		checkSelected(step.name)
	}
	s.gh.gridOpen = true
	page.Frame()
	checkSelected("")
	if err := page.Click("B test"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	if s.showingGitHub() || s.selectedProject != b {
		t.Fatal("terminal navigation did not leave the GitHub page for its project")
	}
	checkSelected("B test")
	s.overview.SelectedPath = filepath.Join(b.Path, "linked-worktree")
	version := s.overview.version
	s.showOpenTerminal(keyB, 2)
	if s.overview.version != version {
		t.Fatal("selecting a terminal in the same project reloaded its worktrees")
	}
	s.showOpenTerminal(keyB, 999)
	if s.activeTerminal(keyB).id != 2 {
		t.Fatal("an unknown terminal ID changed the active terminal")
	}
}

type terminalNavigationConn struct{ *io.PipeReader }

func (terminalNavigationConn) Write(p []byte) (int, error) { return len(p), nil }

func TestTerminalNavigationFocus(t *testing.T) {
	for _, entry := range []string{"tabs", "sidebar", "footer", "presets"} {
		t.Run(entry, func(t *testing.T) { testTerminalNavigationFocus(t, entry) })
	}
}

func testTerminalNavigationFocus(t *testing.T, entry string) {
	dir := t.TempDir()
	node := &projectNode{Path: dir, Repository: true}
	key := terminalKey(dir)
	s := &settings{systemLanguage: "en", selectedProject: node, content: contentTerminal}
	s.state.TerminalRowsOpen = map[string]bool{key: true}
	s.ensureTerminalMaps()
	var received int
	for id, name := range []string{"dev", "test"} {
		id := id + 1
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		term, err := terminal.New(terminal.Options{
			Conn:  terminalNavigationConn{reader},
			OnKey: func(ui.Modifiers, ui.Key) bool { received = id; return true },
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = term.Close() })
		s.terminalTabs[key] = append(s.terminalTabs[key], &terminalTab{id: id, term: term, preset: terminalPreset{Name: name}})
	}
	if entry == "presets" {
		s.state.TerminalPresets = map[string][]*terminalPreset{key: {&s.terminalTabs[key][0].preset, &s.terminalTabs[key][1].preset}}
	}
	page := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Button(c, "Other control")
			ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
				if entry == "sidebar" {
					ui.Column(c).Width(220).FillHeight().Children(func() { s.projectTerminalRows(c, node, 0) })
				}
				s.terminalPage(c)
			})
			if entry == "footer" {
				ui.Row(c).FillWidth().Shrink(0).Children(func() {
					ui.Box(c).Grow(1)
					s.footerTerminalSwitcher(c, s.openTerminalCount())
				})
			}
		})
	}, 1000, 600)
	for _, step := range []struct {
		name string
		id   int
	}{{"test", 2}, {"dev", 1}, {"dev", 1}} {
		if err := page.Click("Other control"); err != nil {
			t.Fatal(err)
		}
		page.Frame()
		if !page.Focused("Other control") {
			t.Fatal("terminal stole focus without a navigation action")
		}
		if entry == "footer" {
			if err := page.Click(s.text("已打开的终端")); err != nil {
				t.Fatal(err)
			}
		}
		var target ui.Rect
		for _, info := range page.AccessAll() {
			if info.Name == step.name && info.Focusable {
				target = info.Bounds
				if entry == "tabs" || entry == "sidebar" {
					break
				}
			}
		}
		if target.W <= 0 || target.H <= 0 {
			t.Fatalf("%s terminal entry missing", step.name)
		}
		page.ClickAt(target.X+target.W/2, target.Y+target.H/2)
		page.Frame()
		if !page.Focused("Terminal") {
			t.Fatalf("clicking %s did not focus terminal input", step.name)
		}
		if entry == "footer" && !s.terminalSwitcherOpen {
			t.Fatal("selecting a terminal closed the terminal switcher")
		}
		received = 0
		page.Key(0, ui.KeyA)
		if received != step.id {
			t.Fatalf("input reached terminal %d, want %d", received, step.id)
		}
	}
	if entry == "footer" {
		if !s.terminalSwitcherOpen {
			t.Fatal("terminal switcher did not open")
		}
		bounds, ok := page.Find("Terminal")
		if !ok {
			t.Fatal("terminal view missing")
		}
		page.ClickAt(bounds.X+20, bounds.Y+20)
		if !s.terminalSwitcherOpen {
			t.Fatal("clicking terminal input closed the terminal switcher")
		}
		if !page.Focused("Terminal") {
			t.Fatal("clicking terminal input did not focus it")
		}
		received = 0
		page.Key(0, ui.KeyA)
		if !s.terminalSwitcherOpen || received != 1 {
			t.Fatal("terminal typing did not preserve the switcher and reach the active session")
		}
		page.Key(0, ui.KeyEscape)
		if s.terminalSwitcherOpen {
			t.Fatal("Escape in the terminal did not close the switcher")
		}
		received = 0
		page.Key(0, ui.KeyEscape)
		if received != 1 {
			t.Fatal("closed switcher intercepted the terminal's Escape key")
		}
		if err := page.Click(s.text("已打开的终端")); err != nil {
			t.Fatal(err)
		}
		if err := page.Click("Other control"); err != nil {
			t.Fatal(err)
		}
		if s.terminalSwitcherOpen || !page.Focused("Other control") {
			t.Fatal("clicking outside the terminal did not close the switcher and activate the target")
		}
		for range 2 {
			if err := page.Click(s.text("已打开的终端")); err != nil {
				t.Fatal(err)
			}
		}
		if s.terminalSwitcherOpen {
			t.Fatal("clicking the switcher button again did not close it")
		}
	}
}
