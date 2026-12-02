package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/kit/sidebar"
	"mygit/launchers"
	"mygit/workflows"
)

type preferences struct {
	// Roots are repository directories, in the order they were imported.
	Roots []string `json:"roots,omitempty" yaml:"roots,omitempty"`
	// ProjectParentDir is the single folder of earlier versions; loading
	// turns it into Roots and drops it.
	ProjectParentDir string           `json:"projectParentDir,omitempty" yaml:"projectParentDir,omitempty"`
	Theme            mygo.ThemeSource `json:"theme,omitempty" yaml:"theme,omitempty"`
	Language         string           `json:"language,omitempty" yaml:"language,omitempty"`
	// Terminal and Editor choose the title bar's launchers by ID, empty for
	// the first installed one or launchers.None to hide the button.
	Terminal string `json:"terminal,omitempty" yaml:"terminal,omitempty"`
	Editor   string `json:"editor,omitempty" yaml:"editor,omitempty"`
	// AI writes commit messages through an OpenAI-compatible endpoint.
	AIURL          string `json:"aiURL,omitempty" yaml:"aiURL,omitempty"`
	AIKey          string `json:"aiKey,omitempty" yaml:"aiKey,omitempty"`
	AIModel        string `json:"aiModel,omitempty" yaml:"aiModel,omitempty"`
	AICommitPrompt string `json:"aiCommitPrompt,omitempty" yaml:"aiCommitPrompt,omitempty"`
	// QuitConfirm is whether closing the window asks before the app exits. It
	// starts on; the confirm sheet's "don't ask again" turns it off, and the
	// general settings turn it back on.
	QuitConfirm *bool `json:"quitConfirm,omitempty" yaml:"quitConfirm,omitempty"`
}

func loadPreferences(path string) (preferences, error) {
	var p preferences
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = yaml.Unmarshal(data, &p)
	if err != nil {
		return preferences{}, err
	}
	if len(p.Roots) == 0 && p.ProjectParentDir != "" {
		p.Roots = []string{p.ProjectParentDir}
	}
	p.ProjectParentDir = ""
	if p.Theme != "" && p.Theme != mygo.ThemeSystem && p.Theme != mygo.ThemeLight && p.Theme != mygo.ThemeDark {
		return preferences{}, fmt.Errorf("unknown theme %q", p.Theme)
	}
	if p.Language != "" && p.Language != "en" && p.Language != "zh-Hans" {
		return preferences{}, fmt.Errorf("unknown language %q", p.Language)
	}
	p.Terminal, p.Editor = launchers.Normalize(p.Terminal, launchers.Terminal), launchers.Normalize(p.Editor, launchers.Editor)
	return p, nil
}

func savePreferences(path string, p preferences) error {
	return saveYAML(path, p)
}

type settings struct {
	updates  appUpdates
	commands commandState
	overview projectOverview
	content  contentPage
	// addProject is the two-option add sheet and its clone flow.
	addProject    addProjectDialog
	projectImport *projectImportDialog
	// pendingSelectPath is selected when the next scan finishes, after a clone.
	pendingSelectPath string
	// platformTab filters the sidebar by code host; empty shows every group.
	platformTab string
	// openMethod is the title bar's chosen "open in" action.
	openMethod string
	// terminalSwitcherOpen and terminalSwitcherQuery drive the status bar's
	// floating list of every open terminal.
	terminalSwitcherOpen  bool
	terminalSwitcherQuery string
	terminalSwitcherFocus bool
	terminalRegion        ui.Handle
	// terminalCloseAsk is the terminal whose close button waits for a second
	// click, and terminalCloseAt when it started asking; 0 asks nothing.
	terminalCloseAsk int
	terminalCloseAt  time.Time
	// changeCountFn stands in for the selected worktree's change count, which
	// tests set to a fixed number.
	changeCountFn func() int
	// appIcons caches the real icons of installed applications by path, and
	// loadIcon reads one; tests replace the reader.
	appIcons map[string]ui.ImageSource
	loadIcon func(path string, size int) ([]byte, error)
	// openMenuOpen is the "open in" control's list of methods, which the user
	// opens with its chevron.
	openMenuOpen   bool
	terminalTabs   map[string][]*terminalTab
	startTerminal  func(terminal.Options) (*terminal.Terminal, error)
	terminalActive map[string]int
	terminalFocus  int
	terminalReveal int
	terminalDialog terminalDialog
	// terminalDrag and terminalTabBounds keep a dragged tab's offset and the
	// tabs' last laid-out rectangles while the pointer reorders them.
	terminalDrag      map[int]*ui.Point
	terminalTabBounds map[int]ui.Rect
	terminalNextTabID int
	// pendingTerminals are the terminals state.yaml remembers from the last
	// close, offered once the project scan has run; pendingTerminalPage is
	// whether the terminal page showed then. terminalRestore is the sheet
	// asking whether to start them.
	pendingTerminals    []*terminalSession
	pendingTerminalPage bool
	terminalRestore     terminalRestoreDialog
	// quitConfirm is the sheet asking whether to exit, and quitConfirmed is a
	// yes, which lets the next close through without asking again.
	// sessionEnding is set when the OS ends the session (logout, restart,
	// shutdown), where asking would only hold up the shutdown.
	quitConfirm   quitConfirmDialog
	quitConfirmed bool
	sessionEnding bool
	// quitFunc stands in for closing the window on quit, which tests replace
	// since a test has no window to close.
	quitFunc        func()
	repo            repositoryState
	state           sidebarState
	statePath       string
	stateProblem    string
	projectTree     *projectNode
	selectedProject *projectNode
	scanning        bool
	scanProblem     string
	scanVersion     uint64
	scanCancel      context.CancelFunc
	// lastFocusScan is when regaining focus last started a scan, so a user
	// moving between windows does not scan on every switch.
	lastFocusScan     time.Time
	open              bool
	choosingDirectory bool
	view              components.SettingsState
	values            preferences
	path              string
	problem           string
	openPath          func(string) error
	openDialog        func(mygo.OpenDialogOptions) ([]string, error)
	githubSaveDialog  func(mygo.SaveDialogOptions) (string, error)
	choosingIcon      bool
	projectIcons      map[string]ui.ImageSource
	toast             *ui.Toast
	groupDialog       groupDialog
	window            *mygo.Window
	shell             *sidebar.Shell
	systemLanguage    string
	// installed lists this computer's launchers once found, and runLauncher,
	// when set, starts their commands instead of launchers.Run.
	installed   []launchers.Installed
	runLauncher func(*exec.Cmd) error
	// aiModels is the model catalogue last fetched from the endpoint, and
	// aiModelErr/aiModelBusy track that fetch for the Settings dialog.
	aiModels    []string
	aiModelErr  string
	aiModelBusy bool
	// flows is the Workflows page's state for the selected repository, and
	// flowSvc the GitHub Actions client it shares.
	flows   workflowsPanel
	flowSvc *workflows.WorkflowService
	// gh is the GitHub platform tab's state: the account it reads with and the
	// repositories it fetched.
	gh githubPanel
	// sidebarQuery filters the sidebar's list under whichever tab is shown.
	sidebarQuery string
	// assets caches the images READMEs refer to.
	assets readmeAssets
}

func newSettings(dir string) *settings {
	s := &settings{
		systemLanguage:    mygo.App.Locale(),
		terminalTabs:      make(map[string][]*terminalTab),
		terminalActive:    make(map[string]int),
		terminalDrag:      make(map[int]*ui.Point),
		terminalTabBounds: make(map[int]ui.Rect),
	}
	var err error
	if dir != "" {
		s.path = filepath.Join(dir, "config.yaml")
		s.statePath = filepath.Join(dir, "state.yaml")
		legacyDir, legacyErr := os.UserConfigDir()
		if legacyErr == nil {
			s.values, err = loadOrMigratePreferences(s.path, filepath.Join(legacyDir, "MyGit", "settings.json"))
		} else {
			s.values, err = loadPreferences(s.path)
		}
		var stateErr error
		s.state, stateErr = loadSidebarState(s.statePath)
		if stateErr != nil {
			s.stateProblem = s.text("读取状态失败：") + stateErr.Error()
		}
		s.adoptLegacyRoot()
		// The earlier Wails build's terminal shortcuts, once.
		s.migrateWailsTerminals()
		// The terminals of the last session, offered once the scan has run.
		s.pendingTerminals = s.state.TerminalSessions
		s.pendingTerminalPage = s.state.TerminalPage
	}
	if err != nil {
		s.problem = s.text("读取设置失败：") + err.Error()
	}
	mygo.Theme.SetSource(s.theme())
	return s
}

func (s *settings) show() {
	s.commands.open = false
	s.open = true
	if s.window != nil {
		s.window.Show()
		s.window.Focus()
		s.window.Invalidate()
	}
}

func (s *settings) toolbar(c *ui.Context) {
	if sidebar.IconButton(c, lucide.Plus(), s.text("添加项目")).Label(s.text("添加项目")).Clicked() {
		s.openAddProjectDialog()
	}
	// Rescanning is the only way a repository that appeared outside the app,
	// such as one cloned in a terminal, reaches the sidebar without a restart.
	if button := sidebar.IconButton(c, lucide.RefreshCw(), s.text("重新扫描")).Label(s.text("重新扫描")); button.Clicked() {
		s.rescan()
	} else if s.scanning {
		button.Disabled(true)
	}
	if sidebar.IconButton(c, lucide.Settings(), s.text("设置")+" (⌘,)").Label(s.text("设置")).Clicked() {
		s.show()
	}
	ui.Spacer(c)
	s.themeButton(c)
}

// themeButton is the toolbar's theme menu, shared by every view.
func (s *settings) themeButton(c *ui.Context) {
	icon := lucide.Monitor()
	switch s.theme() {
	case mygo.ThemeLight:
		icon = lucide.Sun()
	case mygo.ThemeDark:
		icon = lucide.Moon()
	}
	sidebar.IconButton(c, icon, s.text("主题")).Menu(func(m *ui.Menu) {
		for _, choice := range []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark} {
			if m.Item(s.themeLabel(choice)).Checked(s.theme() == choice).Chosen() {
				s.setTheme(choice)
			}
		}
	})
}

// addFolder scans a chosen folder for the import selection dialog.
func (s *settings) addFolder() {
	s.startDirectorySelection(mygo.Dialog.Open, mygo.RunOnMain)
}

func (s *settings) startDirectorySelection(open func(mygo.OpenDialogOptions) ([]string, error), onMain func(func())) {
	if s.choosingDirectory || s.projectImport != nil {
		return
	}
	s.choosingDirectory = true
	opts := mygo.OpenDialogOptions{
		Parent: s.window, Title: s.text("导入本地项目"), Message: s.text("选择文件夹，扫描并导入其中的 Git 仓库。"),
		ButtonLabel: s.text("选择"), Directory: true,
	}
	if roots := s.roots(); len(roots) > 0 {
		opts.DefaultPath = filepath.Dir(roots[len(roots)-1])
	}
	// Dialog.Open waits for dismissal. Never wait inside a UI frame: native
	// events must be able to finish that frame while the sheet is open.
	go func() {
		paths, err := open(opts)
		onMain(func() {
			s.choosingDirectory = false
			if err != nil {
				s.problem = s.text("导入项目失败：") + err.Error()
				s.toast = &ui.Toast{ID: "import-error", Title: s.text("导入项目失败"), Description: err.Error(), Type: components.ToastError}
			} else if len(paths) > 0 {
				s.startProjectImport(paths[0], onMain)
			}
			if s.window != nil {
				s.window.Invalidate()
			}
		})
	}()
}

// roots lists the imported repositories in sidebar order.
func (s *settings) roots() []string {
	return s.values.Roots
}

func (s *settings) addRoot(path string) bool {
	return s.addProjects(&projectNode{Path: folderPath(path), Repository: true})
}

func (s *settings) addProjects(tree *projectNode) bool {
	var projects []*projectNode
	walkProjects(tree, func(node *projectNode) {
		if node.Repository {
			projects = append(projects, node)
		}
	})
	if len(projects) == 0 {
		s.toast = &ui.Toast{ID: "import-empty", Title: s.text("未找到 Git 项目。"), Type: components.ToastInfo}
		s.invalidate()
		return false
	}
	next := s.values
	next.Roots = append([]string{}, s.roots()...)
	var added []*projectNode
	for _, node := range projects {
		duplicate := false
		for _, root := range next.Roots {
			if samePath(root, node.Path) || sameDirectory(root, node.Path) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			next.Roots = append(next.Roots, node.Path)
			added = append(added, node)
		}
	}
	if len(added) == 0 {
		s.toast = &ui.Toast{ID: "projects-listed", Title: s.text("发现的 Git 项目均已导入"), Type: components.ToastInfo}
		s.invalidate()
		return false
	}
	if !s.save(next) {
		s.toast = &ui.Toast{ID: "import-error", Title: s.text("导入项目失败"), Description: s.problem, Type: components.ToastError}
		s.invalidate()
		return false
	}
	if s.state.Roots == nil {
		s.state.Roots = make(map[string]*projectNode)
	}
	for _, node := range added {
		s.state.Roots[node.Path] = mergeProjects(s.state.Roots[node.Path], node, nil)
	}
	s.rebuildTree()
	s.saveSidebarState()
	s.toast = &ui.Toast{
		ID: "projects-imported", Title: fmt.Sprintf(s.text("已导入 %d 个 Git 项目"), len(added)),
		Type: components.ToastInfo,
	}
	if s.window != nil {
		s.scanProjects()
	}
	s.invalidate()
	return true
}

// removeFolder drops a folder from the sidebar without touching its files. Its
// cached tree stays, so adding the folder again restores pins and groups.
func (s *settings) removeFolder(path string) {
	path = folderPath(path)
	roots := s.roots()
	kept := make([]string, 0, len(roots))
	for _, root := range roots {
		if !samePath(folderPath(root), path) {
			kept = append(kept, root)
		}
	}
	if len(kept) == len(roots) {
		return
	}
	next := s.values
	next.Roots = kept
	if !s.save(next) {
		return
	}
	if s.window != nil {
		s.scanProjects()
	}
	s.invalidate()
}

// folderPath normalizes a folder the way scanning does: absolute and clean,
// keeping the spelling the user picked.
func folderPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

// samePath compares two folders the way their filesystem does.
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	return runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func (s *settings) save(next preferences) bool {
	if s.path == "" {
		s.problem = s.text("无法确定设置保存位置。")
		return false
	}
	if err := savePreferences(s.path, next); err != nil {
		s.problem = fmt.Sprintf(s.text("保存失败，设置未更改：%v"), err)
		return false
	}
	s.values, s.problem = next, ""
	return true
}

func (s *settings) render(c *ui.Context) {
	if !s.open {
		return
	}
	t := c.Theme()
	w, h := c.Size()
	inset := sidebar.HeaderHeight(c)
	width := min(t.Space(200), w*.88, max(0, w-2*inset))
	components.Dialog(c, &s.open, components.DialogOptions{Label: s.text("设置"), Inset: inset}, func(panel ui.Element) {
		panel.Width(width).Height(min(t.Space(180), h*.85)).Padding(0).Gap(0).Clip().TabStop(false)
		if s.problem != "" {
			ui.Column(c).FillWidth().Shrink(0).Padding(16).Children(func() { components.Text(c, s.problem).Wrap() })
		}
		components.Settings(c, &s.view, s.categories(), components.SettingsOptions{
			Narrow: width < t.Space(170), Title: s.text("设置"), SearchLabel: s.text("搜索设置"), SearchPlaceholder: s.text("搜索设置…"), CategoryLabel: s.text("设置分类"), ResultsTitle: s.text("搜索结果"), EmptyText: s.text("没有匹配的设置"),
			HeaderActions: func(c *ui.Context) {
				if sidebar.IconButton(c, lucide.X(), s.text("关闭设置")).Clicked() {
					s.open = false
				}
			},
		})
	})
}

func (s *settings) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Label: s.text("关于 MyGit"), Click: func(*mygo.MenuItem, *mygo.Window) { s.showAbout() }}, mygo.Separator(),
			{Label: s.text("设置…"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { s.show() }},
			mygo.Separator(),
			{Label: s.text("重新扫描侧栏"), Accelerator: "CmdOrCtrl+R", Click: func(*mygo.MenuItem, *mygo.Window) { s.rescan() }},
			mygo.Separator(), {Role: mygo.RoleServices}, mygo.Separator(),
			{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide}, mygo.Separator(), {Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleFileMenu}, {Role: mygo.RoleEditMenu}, {Role: mygo.RoleViewMenu}, windowMenu(s),
	})
}

// windowMenu is the Window menu without an accelerator on Close: the
// platform's default CmdOrCtrl+W is a system-wide shortcut that would close
// the window before a terminal sees it, where Ctrl+W closes a terminal tab.
func windowMenu(s *settings) *mygo.MenuItem {
	items := []*mygo.MenuItem{{Role: mygo.RoleMinimize}}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleZoom}, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleFront})
	}
	items = append(items, &mygo.MenuItem{
		Label: s.text("关闭窗口"),
		Click: func(*mygo.MenuItem, *mygo.Window) { s.window.Close() },
	})
	return &mygo.MenuItem{Label: s.text("窗口"), Submenu: items}
}

// Import the old preferences only when the new config does not exist.
func loadOrMigratePreferences(path, legacy string) (preferences, error) {
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return loadPreferences(path)
	}
	if _, err := os.Stat(legacy); errors.Is(err, os.ErrNotExist) {
		return preferences{}, nil
	}
	p, err := loadPreferences(legacy)
	if err != nil {
		return p, err
	}
	return p, savePreferences(path, p)
}

// Move the earlier ~/.oneo/onegit directory once, when the data directory does not exist.
func migrateDataDir(dir, legacy string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(legacy); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.Rename(legacy, dir)
}
