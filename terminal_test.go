package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestTerminalDir(t *testing.T) {
	s := &settings{}
	if got := s.terminalDir(); got != "" {
		t.Fatalf("no repository: %q", got)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	if got := s.terminalDir(); got != filepath.Clean(repo) {
		t.Fatalf("terminal dir: %q", got)
	}
	s.selectedProject = &projectNode{Path: repo}
	if got := s.terminalDir(); got != "" {
		t.Fatalf("a folder is not a repository: %q", got)
	}
}

func TestTerminalKey(t *testing.T) {
	got := terminalKey(filepath.Join("a", "b", "..", "c"))
	want := filepath.Clean(filepath.Join("a", "c"))
	if runtime.GOOS == "windows" {
		want = strings.ToLower(want)
	}
	if got != want {
		t.Fatalf("terminal key: %q want %q", got, want)
	}
}

// Switching the content tabs changes the page, and the terminal session lives
// outside the page so switching back does not restart it.
func TestPageTabsSwitch(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.pageTabSwitch(c) })
	}, 400, 80)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if s.content != contentGit {
		t.Fatalf("initial page: %v", s.content)
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.content != contentTerminal {
		t.Fatalf("Terminal tab did not switch the page: %v", s.content)
	}
	if err := tt.Click("Git"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.content != contentGit {
		t.Fatalf("Git tab did not switch the page: %v", s.content)
	}
}

// A shortcut made in the dialog is saved to state.yaml and listed again.
func TestTerminalPresetDialogSaves(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	key := terminalKey(repo)
	s.openTerminalDialog(key, -1)
	if s.terminalDialog.dir != filepath.Clean(repo) {
		t.Fatalf("new shortcut starts at the repository: %q", s.terminalDialog.dir)
	}
	s.terminalDialog.name = " dev "
	s.terminalDialog.command = " npm run dev "
	preset, created := s.submitTerminalDialog()
	if !created || preset == nil {
		t.Fatalf("the first shortcut should be new: %v %v", created, preset)
	}
	list := s.terminalPresets(key)
	if len(list) != 1 || list[0].Name != "dev" || list[0].Command != "npm run dev" {
		t.Fatalf("saved shortcut: %+v", list)
	}
	data, err := os.ReadFile(s.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "npm run dev") {
		t.Fatalf("state.yaml does not hold the shortcut:\n%s", data)
	}
}

// Editing a shortcut replaces it, and deleting one empties the list.
func TestTerminalPresetEditAndDelete(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	key := terminalKey(repo)
	s.state.TerminalPresets = map[string][]*terminalPreset{key: {
		{Name: "dev", Command: "npm run dev", Dir: repo},
	}}
	s.openTerminalDialog(key, 0)
	s.terminalDialog.command = "npm run build"
	if preset, created := s.submitTerminalDialog(); created || preset == nil {
		t.Fatalf("editing should not create: %v %v", created, preset)
	}
	if list := s.terminalPresets(key); len(list) != 1 || list[0].Command != "npm run build" {
		t.Fatalf("edited shortcut: %+v", list)
	}
	s.deleteTerminalPreset(key, 0)
	if list := s.terminalPresets(key); len(list) != 0 {
		t.Fatalf("deleted shortcut remains: %+v", list)
	}
}

// The active tab is clamped to the open terminals.
func TestTerminalActiveTab(t *testing.T) {
	s := &settings{}
	key := terminalKey(t.TempDir())
	s.terminalTabs = map[string][]*terminalTab{key: {{}, {}}}
	s.terminalActive = map[string]int{key: 5}
	if got := s.terminalActiveIndex(key); got != 0 {
		t.Fatalf("active index: %d", got)
	}
	s.terminalActive[key] = 1
	if tab := s.activeTerminal(key); tab != s.terminalTabs[key][1] {
		t.Fatalf("active tab: %+v", tab)
	}
}

// The terminal list shows saved shortcuts, and its New Terminal button opens
// the form.
func TestTerminalListOpensDialog(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	key := terminalKey(t.TempDir())
	s.state.TerminalPresets = map[string][]*terminalPreset{key: {
		{Name: "dev", Command: "npm run dev"},
	}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() { s.terminalList(c, key) })
	}, 320, 200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("dev") || !tt.HasText("npm run dev") {
		t.Fatal("the list does not show the shortcut")
	}
	if err := tt.Click("New Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.terminalDialog.open {
		t.Fatal("New Terminal did not open the form")
	}
}

// Adding a terminal from settings that never opened one
// initializes the maps instead of panicking on a nil one.
func TestTerminalTabMapsInitialize(t *testing.T) {
	s := &settings{}
	key := terminalKey(t.TempDir())
	first := &terminalTab{}
	s.addTerminalTab(key, first)
	if got := s.terminalActive[key]; got != 0 || len(s.terminalTabs[key]) != 1 {
		t.Fatalf("after add: active %d tabs %d", got, len(s.terminalTabs[key]))
	}
	second := &terminalTab{id: 2}
	s.addTerminalTab(key, second)
	if len(s.terminalTabs[key]) != 2 || s.activeTerminal(key) != second || s.terminalTabs[key][0] != first {
		t.Fatalf("after second add: %+v", s.terminalTabs[key])
	}
}

// Dragging a tab past its neighbor's center moves it into that slot and makes
// it the shown tab.
func TestTerminalReorderTab(t *testing.T) {
	s := &settings{}
	key := "repo"
	first := &terminalTab{id: 1}
	second := &terminalTab{id: 2}
	third := &terminalTab{id: 3}
	s.terminalTabs = map[string][]*terminalTab{key: {first, second, third}}
	s.terminalActive = map[string]int{key: 0}
	s.terminalTabBounds = map[int]ui.Rect{
		1: {X: 0, W: 100},
		2: {X: 100, W: 100},
		3: {X: 200, W: 100},
	}
	s.terminalDrag = map[int]*ui.Point{1: {}}
	s.reorderTerminalTab(key, 0, ui.Point{X: 150})
	got := s.terminalTabs[key]
	if len(got) != 3 || got[0] != second || got[1] != first || got[2] != third {
		t.Fatalf("reordered tabs: %+v", got)
	}
	if s.terminalActive[key] != 1 {
		t.Fatalf("active tab after reorder: %d", s.terminalActive[key])
	}
	if *s.terminalDrag[1] != (ui.Point{}) {
		t.Fatalf("drag offset not reset: %+v", *s.terminalDrag[1])
	}
}

// The tab menu closes the other tabs, or the ones to the right, and keeps the
// shown tab valid.
func TestTerminalCloseTabMenus(t *testing.T) {
	s := &settings{}
	key := "repo"
	first := &terminalTab{id: 1}
	second := &terminalTab{id: 2}
	third := &terminalTab{id: 3}
	s.terminalTabs = map[string][]*terminalTab{key: {first, second, third}}
	s.terminalActive = map[string]int{key: 1}
	s.closeTerminalTabsAfter(key, 0)
	if got := s.terminalTabs[key]; len(got) != 1 || got[0] != first || s.terminalActive[key] != 0 {
		t.Fatalf("after close to the right: %+v active %d", got, s.terminalActive[key])
	}
	s.terminalTabs[key] = []*terminalTab{first, second, third}
	s.terminalActive[key] = 2
	s.closeOtherTerminalTabs(key, 1)
	if got := s.terminalTabs[key]; len(got) != 1 || got[0] != second || s.terminalActive[key] != 0 {
		t.Fatalf("after close others: %+v active %d", got, s.terminalActive[key])
	}
}

// Dragging a tab in the strip past its neighbor reorders the open terminals.
func TestTerminalTabStripDrag(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	key := "repo"
	first := &terminalTab{id: 1, preset: terminalPreset{Name: "Alpha"}}
	second := &terminalTab{id: 2, preset: terminalPreset{Name: "Beta"}}
	s.terminalTabs = map[string][]*terminalTab{key: {first, second}}
	s.terminalActive = map[string]int{key: 0}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.terminalTabStrip(c, key) })
	}, 400, 80)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	rect, ok := tt.Find("Alpha")
	if !ok {
		t.Fatal("the first tab is not shown")
	}
	x, y := rect.X+rect.W/2, rect.Y+rect.H/2
	tt.Press(x, y)
	tt.Frame()
	tt.Move(x+rect.W+20, y)
	tt.Frame()
	tt.Release(x+rect.W+20, y)
	tt.Frame()
	got := s.terminalTabs[key]
	if len(got) != 2 || got[0] != second || got[1] != first {
		t.Fatalf("dragged tabs: %+v", got)
	}
	if s.terminalActive[key] != 1 {
		t.Fatalf("active tab after drag: %d", s.terminalActive[key])
	}
}

// The folder icon picks a working directory at the one already shown, and the
// read-only field takes the folder chosen.
func TestTerminalDialogDirectoryPicker(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	other := filepath.Join(t.TempDir(), "other")
	s := &settings{systemLanguage: "en"}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	s.repo.dispatch = func(fn func()) { fn() }
	key := terminalKey(repo)
	s.openTerminalDialog(key, -1)
	var got mygo.OpenDialogOptions
	s.openDialog = func(opts mygo.OpenDialogOptions) ([]string, error) {
		got = opts
		return []string{other}, nil
	}
	s.chooseTerminalDirectory()
	want := filepath.Clean(other)
	deadline := time.Now().Add(2 * time.Second)
	for s.terminalDialog.dir != want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.terminalDialog.dir != want {
		t.Fatalf("picked directory: %q want %q", s.terminalDialog.dir, want)
	}
	if !got.Directory || got.DefaultPath != filepath.Clean(repo) {
		t.Fatalf("picker options: %+v", got)
	}
}

// The working-directory field renders beside its folder picker.
func TestTerminalDialogDirectoryField(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en"}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	s.openTerminalDialog(terminalKey(repo), -1)
	tt := ui.NewTester(func(c *ui.Context) {
		s.terminalDialogView(c)
	}, 640, 400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Working directory") {
		t.Fatal("the working-directory field is not shown")
	}
}

// General shortcuts are saved and deleted from the shared list, not a project's.
func TestCommonTerminalPresetSavesAndDeletes(t *testing.T) {
	s := &settings{statePath: filepath.Join(t.TempDir(), "state.yaml"), systemLanguage: "en"}
	s.openCommonTerminalDialog(-1)
	s.terminalDialog.name = "serve"
	s.terminalDialog.command = "npm run serve"
	preset, created := s.submitTerminalDialog()
	if !created || preset == nil || len(s.state.TerminalCommon) != 1 {
		t.Fatalf("common preset not saved: %+v", s.state.TerminalCommon)
	}
	s.deleteCommonTerminalPreset(0)
	if len(s.state.TerminalCommon) != 0 {
		t.Fatalf("common preset not deleted: %+v", s.state.TerminalCommon)
	}
}

// The type chooser leads the form with the real shell names of this machine.
func TestTerminalDialogListsShellTypes(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	s.openTerminalDialog(terminalKey(repo), -1)
	tt := ui.NewTester(func(c *ui.Context) {
		s.terminalDialogView(c)
	}, 720, 520)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Terminal type") {
		t.Fatal("the form has no type chooser")
	}
	if !tt.HasText(s.terminalShellLabel("")) {
		t.Fatalf("the chooser does not show the current type: %v", tt.Texts())
	}
}

// A shortcut keeps the type it was saved with, and loses one that is not
// installed here instead of failing to start.
func TestTerminalPresetKeepsShellType(t *testing.T) {
	previous := terminalShellCatalog
	terminalShellCatalog = func() []terminalShell {
		return []terminalShell{{ID: "powershell", Available: true}, {ID: "pwsh", Available: true}}
	}
	t.Cleanup(func() { terminalShellCatalog = previous })
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	key := terminalKey(repo)
	s.state.TerminalPresets = map[string][]*terminalPreset{key: {
		{Name: "dev", Type: "pwsh", Command: "npm run dev", Dir: repo},
	}}
	s.openTerminalDialog(key, 0)
	if s.terminalDialog.shell != "pwsh" {
		t.Fatalf("the form did not load the saved type: %q", s.terminalDialog.shell)
	}
	if preset, _ := s.submitTerminalDialog(); preset == nil || preset.Type != "pwsh" {
		t.Fatalf("saved type: %+v", preset)
	}
	s.terminalDialog.shell = "no-such-shell"
	if preset, _ := s.submitTerminalDialog(); preset == nil || preset.Type != preferredTerminalShell() {
		t.Fatalf("an unknown type should fall back to the preferred shell: %+v", preset)
	}
}

// Ctrl+W closes the tab it was pressed in, wherever that tab lives.
func TestCloseTerminalByID(t *testing.T) {
	s := &settings{}
	key := "repo"
	first := &terminalTab{id: 1}
	second := &terminalTab{id: 2}
	s.terminalTabs = map[string][]*terminalTab{key: {first, second}}
	s.terminalActive = map[string]int{key: 0}
	if !s.closeTerminalByID(2) {
		t.Fatal("the open tab was not found")
	}
	if got := s.terminalTabs[key]; len(got) != 1 || got[0] != first {
		t.Fatalf("tabs after Ctrl+W: %+v", got)
	}
	if s.closeTerminalByID(99) {
		t.Fatal("a missing tab reported closed")
	}
}

// A repository with no running terminal carries no badge and no list, so saved
// shortcuts never clutter the tree.
func TestSidebarHidesIdleShortcuts(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	node := &projectNode{Path: repo, Repository: true}
	s.selectedProject = node
	s.projectTree = &projectNode{Children: []*projectNode{node}}
	s.state.TerminalPresets = map[string][]*terminalPreset{terminalKey(repo): {
		{Name: "dev server", Type: "gitbash", Command: "npm run dev", Dir: repo},
	}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Width(280).Children(func() { s.projectRow(c, node, 0, nil, "") })
	}, 300, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("dev server") || tt.HasText("Terminal 0") {
		t.Fatalf("an idle shortcut reached the sidebar: %v", tt.Texts())
	}
}

// The status bar lists every open terminal, grouped by project, and opens the
// one chosen on the terminal page.
func TestFooterSwitcherListsTerminals(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	alpha := &terminalTab{id: 1, preset: terminalPreset{Name: "dev", Type: "gitbash", Command: "pnpm dev"}}
	beta := &terminalTab{id: 2, preset: terminalPreset{Name: "serve", Type: "cmd", Command: "npm run serve"}}
	s.terminalTabs = map[string][]*terminalTab{"c:\a": {alpha}, "c:\b": {beta}}
	s.terminalActive = map[string]int{"c:\a": 0, "c:\b": 0}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.bottomBar(c) })
	}, 600, 80)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if s.openTerminalCount() != 2 {
		t.Fatalf("open terminals: %d", s.openTerminalCount())
	}
	if err := tt.Click("Open terminals"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.terminalSwitcherOpen {
		t.Fatal("the terminal list did not open")
	}
	if !tt.HasText("dev") || !tt.HasText("serve") {
		t.Fatalf("the list does not name the open terminals: %v", tt.Texts())
	}
}

// A repository with running terminals shows a badge, and only its open
// terminals are listed under it once expanded.
func TestSidebarListsOnlyOpenTerminals(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	node := &projectNode{Path: repo, Repository: true}
	s.selectedProject = node
	s.projectTree = &projectNode{Children: []*projectNode{node}}
	key := terminalKey(repo)
	// A saved shortcut that is not running stays out of the sidebar.
	s.state.TerminalPresets = map[string][]*terminalPreset{key: {
		{Name: "never started", Command: "echo 1", Dir: repo},
	}}
	s.terminalTabs = map[string][]*terminalTab{key: {
		{id: 1, preset: terminalPreset{Name: "running dev", Type: "gitbash", Command: "pnpm dev"}},
	}}
	s.terminalActive = map[string]int{key: 0}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Width(300).Children(func() { s.projectRow(c, node, 0, nil, "") })
	}, 320, 460)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("running dev") {
		t.Fatal("the list is open before the badge was clicked")
	}
	if !tt.HasText("Terminal 1") {
		t.Fatalf("no badge on the row: %v", tt.Texts())
	}
	rect, ok := tt.Find("Terminal 1")
	if !ok {
		t.Fatal("the badge is not clickable")
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if !tt.HasText("running dev") {
		t.Fatalf("the badge did not list the open terminal: %v", tt.Texts())
	}
	if tt.HasText("never started") {
		t.Fatal("a shortcut that is not running is listed")
	}
	if s.selectedProject != node {
		t.Fatal("the badge switched the project")
	}
}

// The Wails build's terminal shortcuts are imported once: the general ones,
// the project ones, and each shortcut's terminal type.
func TestMigrateWailsTerminals(t *testing.T) {
	legacy := t.TempDir()
	repo := t.TempDir()
	body, err := json.Marshal(wailsTerminalCommands{
		Common: []wailsTerminalEntry{{Label: "cloudflare", Command: "cloudflared access", Profile: "powershell", Path: repo}},
		Projects: map[string][]wailsTerminalEntry{repo: {
			{Label: "dev", Command: "pnpm dev", Profile: "gitbash", Path: repo},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "terminal-commands.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYGIT_WAILS3_DATA_DIR", legacy)
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.migrateWailsTerminals()
	if len(s.state.TerminalCommon) != 1 || s.state.TerminalCommon[0].Type != "powershell" {
		t.Fatalf("general shortcut: %+v", s.state.TerminalCommon)
	}
	list := s.state.TerminalPresets[terminalKey(repo)]
	if len(list) != 1 || list[0].Name != "dev" || list[0].Type != "gitbash" {
		t.Fatalf("project shortcut: %+v", list)
	}
	if !s.state.TerminalImported {
		t.Fatal("the import was not marked done")
	}
	// Deleting the imported shortcut does not bring it back on the next load.
	s.state.TerminalPresets = nil
	s.migrateWailsTerminals()
	if s.state.TerminalPresets != nil {
		t.Fatal("a finished import ran again")
	}
}

// A terminal's close control asks twice: the first click only arms it, and the
// second closes the terminal.
func TestTerminalCloseAsksTwice(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	tab := &terminalTab{id: 7, preset: terminalPreset{Name: "shell", Type: "cmd"}}
	closed := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() { s.terminalCloseButton(c, tab, func() { closed++ }) })
	}, 200, 90)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	rect, ok := tt.Find("Close Terminal")
	if !ok {
		t.Fatalf("no close button: %v", tt.Texts())
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if closed != 0 {
		t.Fatal("the first click closed the terminal")
	}
	confirm, ok := tt.Find("Confirm close")
	if !ok {
		t.Fatalf("the close control did not turn into a confirmation: %v", tt.Texts())
	}
	tt.ClickAt(confirm.X+confirm.W/2, confirm.Y+confirm.H/2)
	tt.Frame()
	if closed != 1 {
		t.Fatalf("the second click did not close: %d", closed)
	}
	// An unanswered question expires instead of leaving the button armed.
	s.terminalCloseAsk, s.terminalCloseAt = 7, time.Now().Add(-2*terminalCloseAskTimeout)
	tt.Frame()
	if s.terminalCloseAsk != 0 {
		t.Fatal("a stale confirmation stayed armed")
	}
}

// The status bar shows every item at once: the reading, the terminal switch and
// the change count each hold their own slot, so no reading overlaps or shifts
// the others.
func TestFooterShowsEveryItem(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.overview.SelectedPath = filepath.Join(t.TempDir(), "repo")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Justify(ui.End).Children(func() { s.bottomBar(c) })
	}, 900, 120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	idle, ok := tt.Find("Open terminals")
	if !ok {
		t.Fatalf("the terminal switch is missing before any terminal opens: %v", tt.Texts())
	}
	changes, ok := tt.Find("0 changes")
	if !ok {
		t.Fatalf("the change count is missing with no changes: %v", tt.Texts())
	}
	if changes.X <= idle.X {
		t.Fatalf("the change count is not right of the terminal switch: %+v %+v", idle, changes)
	}
	s.overview.Loading = true
	tt.Frame()
	reading, ok := tt.Find("Loading…")
	if !ok {
		t.Fatalf("the reading is not shown: %v", tt.Texts())
	}
	moved, _ := tt.Find("Open terminals")
	if moved.X != idle.X || moved.W != idle.W {
		t.Fatalf("the terminal switch moved as a reading appeared: %+v -> %+v", idle, moved)
	}
	// The reading sits left of both right-hand items, clear of them.
	if reading.X+reading.W > idle.X {
		t.Fatalf("the reading overlaps the terminal switch: reading ends %v, switch starts %v",
			reading.X+reading.W, idle.X)
	}
	// The last item keeps a clear gap from the window's right edge.
	if gap := float32(900) - (changes.X + changes.W); gap < 12 {
		t.Fatalf("the change count hugs the window edge: gap %v", gap)
	}
}

// A longer count does not resize its slot or move the items before it, which is
// what keeps the status bar still while the work changes.
func TestFooterCountKeepsItsSlot(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.overview.SelectedPath = filepath.Join(t.TempDir(), "repo")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Justify(ui.End).Children(func() { s.bottomBar(c) })
	}, 900, 120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	before, ok := tt.Find("Open terminals")
	if !ok {
		t.Fatalf("no terminal switch: %v", tt.Texts())
	}
	// A four-digit count: wider than the one-digit text the slot started with.
	withCount := &settings{systemLanguage: "en"}
	withCount.overview.SelectedPath = s.overview.SelectedPath
	withCount.changeCountFn = func() int { return 1234 }
	tt2 := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Justify(ui.End).Children(func() { withCount.bottomBar(c) })
	}, 900, 120)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt2.Frame()
	if !tt2.HasText("1234 changes") {
		t.Fatalf("the count is not shown: %v", tt2.Texts())
	}
	after, _ := tt2.Find("Open terminals")
	if before.X != after.X {
		t.Fatalf("a longer count moved the terminal switch: %v -> %v", before.X, after.X)
	}
}

// Picking another repository keeps the page the user was working on: the
// terminal page stays, showing that repository's own terminals.
func TestPageSurvivesProjectSwitch(t *testing.T) {
	dir := t.TempDir()
	repoA, repoB := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(dir, "state.yaml")}
	nodeA := &projectNode{Path: repoA, Repository: true}
	nodeB := &projectNode{Path: repoB, Repository: true}
	s.selectedProject = nodeA
	s.content = contentTerminal
	dispatch := func(fn func()) { fn() }
	s.selectProject(nodeB, dispatch)
	if s.content != contentTerminal {
		t.Fatalf("the terminal page was reset by a project switch: %v", s.content)
	}
	// Browsing the sidebar starts no shell by itself.
	if len(s.terminalTabsOf(terminalKey(repoB))) != 0 {
		t.Fatal("a project switch started a terminal")
	}
	// The Git page survives the same way.
	s.content = contentGit
	s.selectProject(nodeA, dispatch)
	if s.content != contentGit {
		t.Fatalf("the Git page was changed by a project switch: %v", s.content)
	}
}

// A terminal's close control keeps its full square in the sidebar's narrow
// rows instead of being squeezed at the row's edge.
func TestSidebarCloseButtonIsNotClipped(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	node := &projectNode{Path: repo, Repository: true}
	s.selectedProject = node
	s.projectTree = &projectNode{Children: []*projectNode{node}}
	key := terminalKey(repo)
	s.terminalTabs = map[string][]*terminalTab{key: {
		{id: 1, preset: terminalPreset{Name: "running dev", Type: "gitbash", Command: "pnpm dev"}},
	}}
	s.terminalActive = map[string]int{key: 0}
	s.state.TerminalRowsOpen = map[string]bool{key: true}
	const width = 244
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Width(width).Children(func() { s.projectRow(c, node, 0, nil, "") })
	}, width, 460)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	close, ok := tt.Find("Close Terminal")
	if !ok {
		t.Fatalf("no close button: %v", tt.Texts())
	}
	// A full 20-DIP square, wholly inside the sidebar.
	if close.W < 20 || close.H < 20 {
		t.Fatalf("the close button was squeezed: %+v", close)
	}
	if close.X+close.W > width {
		t.Fatalf("the close button overflows the sidebar: %+v", close)
	}
}

// The terminals open at close are recorded, and the next launch offers them in
// the same order with the shown one remembered.
func TestTerminalSessionsRecordAndRestore(t *testing.T) {
	dir := t.TempDir()
	repoA, repoB := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, repo := range []string{repoA, repoB} {
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := &settings{systemLanguage: "en", statePath: filepath.Join(dir, "state.yaml")}
	s.selectedProject = &projectNode{Path: repoA, Repository: true}
	keyA, keyB := terminalKey(repoA), terminalKey(repoB)
	s.terminalTabs = map[string][]*terminalTab{
		keyA: {
			{id: 1, preset: terminalPreset{Name: "dev", Type: "gitbash", Command: "pnpm dev", Dir: repoA}},
			{id: 2, preset: terminalPreset{Name: "serve", Type: "cmd", Command: "npm run serve", Dir: repoA}},
		},
		keyB: {{id: 3, preset: terminalPreset{Name: "api", Dir: repoB}}},
	}
	s.terminalActive = map[string]int{keyA: 1, keyB: 0}
	s.content = contentTerminal
	s.rememberTerminalSessions()
	if len(s.state.TerminalSessions) != 3 || !s.state.TerminalPage {
		t.Fatalf("recorded sessions: %+v page %v", s.state.TerminalSessions, s.state.TerminalPage)
	}
	// Closing writes the state the sessions were recorded into.
	if err := s.saveSidebarState(); err != nil {
		t.Fatal(err)
	}
	state, err := loadSidebarState(s.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.TerminalSessions) != 3 {
		t.Fatalf("the sessions were not saved: %+v", state.TerminalSessions)
	}
	// A fresh launch offers them, and accepting starts them in the same order.
	next := &settings{systemLanguage: "en", statePath: s.statePath, state: state}
	next.pendingTerminals, next.pendingTerminalPage = state.TerminalSessions, state.TerminalPage
	next.selectedProject = &projectNode{Path: repoA, Repository: true}
	next.ensureTerminalMaps()
	next.offerTerminalRestore()
	if !next.terminalRestore.open || len(next.terminalRestore.sessions) != 3 {
		t.Fatalf("no offer was made: %+v", next.terminalRestore)
	}
	next.finishTerminalRestore(true)
	tabs := next.terminalTabsOf(keyA)
	if len(tabs) != 2 || tabs[0].preset.Name != "dev" || tabs[1].preset.Name != "serve" {
		t.Fatalf("restored tabs: %+v", tabs)
	}
	if next.terminalActive[keyA] != 1 {
		t.Fatalf("the shown terminal was not restored: %d", next.terminalActive[keyA])
	}
	if len(next.terminalTabsOf(keyB)) != 1 {
		t.Fatalf("the other repository's terminal was not restored: %+v", next.terminalTabs)
	}
	if next.content != contentTerminal {
		t.Fatalf("the terminal page was not restored: %v", next.content)
	}
	if len(next.state.TerminalSessions) != 0 || next.state.TerminalPage {
		t.Fatal("the offer was not cleared after it was answered")
	}
}

// Declining the offer starts nothing, and a session whose folder is gone is not
// even offered.
func TestTerminalRestoreRespectsDeclineAndMissingFolders(t *testing.T) {
	dir := t.TempDir()
	repo, gone := filepath.Join(dir, "repo"), filepath.Join(dir, "gone")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	s := &settings{systemLanguage: "en", statePath: filepath.Join(dir, "state.yaml")}
	s.pendingTerminals = []*terminalSession{
		{Key: terminalKey(repo), Preset: terminalPreset{Name: "dev", Dir: repo}},
		{Key: terminalKey(gone), Preset: terminalPreset{Name: "gone", Dir: gone}},
	}
	s.ensureTerminalMaps()
	s.offerTerminalRestore()
	if got := len(s.terminalRestore.sessions); got != 1 {
		t.Fatalf("a missing folder was offered: %d", got)
	}
	s.finishTerminalRestore(false)
	if len(s.terminalTabsOf(terminalKey(repo))) != 0 {
		t.Fatal("declining still started a terminal")
	}
	// A second answer cannot start what the first one declined.
	s.finishTerminalRestore(true)
	if len(s.terminalTabsOf(terminalKey(repo))) != 0 {
		t.Fatal("a repeated answer started a terminal")
	}
}

// The restore sheet names what will start, and its buttons answer the offer.
func TestTerminalRestoreDialogView(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	key := terminalKey(repo)
	s := &settings{systemLanguage: "en", statePath: filepath.Join(dir, "state.yaml")}
	s.selectedProject = &projectNode{Path: repo, Repository: true}
	s.pendingTerminals = []*terminalSession{
		{Key: key, Preset: terminalPreset{Name: "dev", Type: "gitbash", Command: "pnpm dev", Dir: repo}, Active: true},
		{Key: key, Preset: terminalPreset{Name: "serve", Type: "cmd", Command: "npm run serve", Dir: repo}},
	}
	s.ensureTerminalMaps()
	s.offerTerminalRestore()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.terminalRestoreView(c) })
	}, 720, 480)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Restore terminals") || !tt.HasText("dev") || !tt.HasText("pnpm dev") {
		t.Fatalf("the offer does not describe the terminals: %v", tt.Texts())
	}
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.terminalRestore.open {
		t.Fatal("the offer stayed open after Restore")
	}
	if len(s.terminalTabsOf(key)) != 2 {
		t.Fatalf("the terminals were not started: %+v", s.terminalTabs)
	}
}

// Dragging a tab past the last one's center moves it there, through a real
// pointer drag rather than the reorder helper alone.
func TestTerminalTabStripDragsToTheEnd(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	key := "repo"
	tabs := []*terminalTab{
		{id: 1, preset: terminalPreset{Name: "Alpha"}},
		{id: 2, preset: terminalPreset{Name: "Beta"}},
		{id: 3, preset: terminalPreset{Name: "Gamma"}},
	}
	s.terminalTabs = map[string][]*terminalTab{key: tabs}
	s.terminalActive = map[string]int{key: 0}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.terminalTabStrip(c, key) })
	}, 520, 90)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	first, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("the first tab is not shown: %v", tt.Texts())
	}
	last, _ := tt.Find("Gamma")
	x, y := first.X+first.W/2, first.Y+first.H/2
	tt.Press(x, y)
	tt.Frame()
	tt.Move(x+first.W, y)
	tt.Frame()
	tt.Move(last.X+last.W*0.8, y)
	tt.Frame()
	tt.Release(last.X+last.W*0.8, y)
	tt.Frame()
	names := []string{}
	for _, tab := range s.terminalTabs[key] {
		names = append(names, tab.preset.Name)
	}
	if got := strings.Join(names, ","); got != "Beta,Gamma,Alpha" {
		t.Fatalf("tabs after dragging: %s", got)
	}
}
