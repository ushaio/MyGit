package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestFolderScanRequiresImportConfirmation(t *testing.T) {
	parent := t.TempDir()
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "group", "beta")
	testGit(t, "init", alpha)
	testGit(t, "init", beta)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), systemLanguage: "zh-CN"}
	callbacks := make(chan func(), 64)
	s.startDirectorySelection(func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{parent}, nil
	}, func(fn func()) { callbacks <- fn })
	select {
	case fn := <-callbacks:
		fn()
	case <-time.After(10 * time.Second):
		t.Fatal("picker did not finish")
	}
	defer s.closeProjectImport()
	if len(s.roots()) != 0 {
		t.Fatalf("scan imported repositories without confirmation: %v", s.roots())
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Fatalf("scan wrote preferences: %v", err)
	}
	view := ui.NewTester(s.rootContent, 1000, 720)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if !view.HasText("选择要导入的 Git 项目") {
		t.Fatalf("import selection dialog not shown: %v", view.Texts())
	}
	awaitProjectImport(t, s, callbacks)
	view.Frame()
	if len(s.roots()) != 0 || s.projectImport.selectedCount() != 2 || !view.HasText("alpha") || !view.HasText("beta") || !view.HasText("group") {
		t.Fatalf("scan did not offer both repositories: %v", view.Texts())
	}
	if err := view.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if s.projectImport.selectedCount() != 0 {
		t.Fatal("deselect all left selected repositories")
	}
	view.Click("导入所选（0）")
	if len(s.roots()) != 0 || s.projectImport == nil {
		t.Fatal("zero selection was accepted")
	}
	if err := view.Click("全选"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if s.projectImport.selectedCount() != 2 {
		t.Fatal("select all did not select both repositories")
	}
	if err := view.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(beta); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if s.projectImport.selectedCount() != 1 {
		t.Fatal("individual checkbox did not select its repository")
	}
	if err := view.Click("导入所选（1）"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if s.projectImport != nil || !equalPaths(s.roots(), []string{beta}) {
		t.Fatalf("selected import: %v", s.roots())
	}
	saved, err := loadPreferences(s.path)
	if err != nil || !equalPaths(saved.Roots, []string{beta}) {
		t.Fatalf("saved selected paths: %+v, %v", saved, err)
	}
}

func TestProjectImportTreeCollapsePreservesSelection(t *testing.T) {
	parent := t.TempDir()
	group := filepath.Join(parent, "team")
	first := filepath.Join(group, "repo")
	nested := filepath.Join(group, "nested")
	second := filepath.Join(nested, "repo")
	for _, path := range []string{first, second} {
		testGit(t, "init", path)
	}
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), systemLanguage: "zh-CN"}
	scanFolderForImport(t, s, parent)
	defer s.closeProjectImport()
	view := ui.NewTester(s.projectImportDialogView, 760, 640)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if !view.HasText("team") || !view.HasText("nested") || !view.HasText("repo") {
		t.Fatalf("directory hierarchy missing: %v", view.Texts())
	}
	if err := view.Click(first); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(group); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("nested") || view.HasText("repo") || s.projectImport.selectedCount() != 1 {
		t.Fatal("collapsing a folder failed or changed repository selection")
	}
	view.Key(0, ui.KeyRight)
	view.Frame()
	if !view.HasText("nested") {
		t.Fatal("keyboard expansion failed")
	}
	view.Key(0, ui.KeyLeft)
	view.Frame()
	if view.HasText("nested") || s.projectImport.selectedCount() != 1 {
		t.Fatal("keyboard collapse failed or changed selection")
	}
	if err := view.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	if s.projectImport.selectedCount() != 0 {
		t.Fatal("deselect all ignored collapsed descendants")
	}
	if err := view.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if s.projectImport.selectedCount() != 2 {
		t.Fatal("select all ignored collapsed descendants")
	}
	if err := view.Click(group); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click(second); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("导入所选（1）"); err != nil {
		t.Fatal(err)
	}
	if !equalPaths(s.roots(), []string{first}) {
		t.Fatalf("tree imported folder nodes or wrong same-named repository: %v", s.roots())
	}
}

func TestProjectImportPreservesLinkedRepositoryPath(t *testing.T) {
	root := t.TempDir()
	repo, alias := filepath.Join(root, "repo"), filepath.Join(root, "alias")
	testGit(t, "init", repo)
	if err := os.Symlink(repo, alias); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}
	_, choices, err := scanProjectImport(context.Background(), alias)
	if err != nil || len(choices) != 1 {
		t.Fatalf("scan alias: %+v, %v", choices, err)
	}
	if choices[0].node.Path != alias || !choices[0].node.Repository {
		t.Fatalf("alias repository: %+v", choices[0].node)
	}
}

func TestProjectImportCancelIgnoresQueuedResult(t *testing.T) {
	repo := t.TempDir()
	testGit(t, "init", repo)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), systemLanguage: "zh-CN"}
	callbacks := make(chan func(), 2)
	s.startProjectImport(repo, func(fn func()) { callbacks <- fn })
	defer s.closeProjectImport()
	var complete func()
	select {
	case complete = <-callbacks:
	case <-time.After(10 * time.Second):
		t.Fatal("scan did not finish")
	}
	view := ui.NewTester(s.projectImportDialogView, 900, 720)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if err := view.Click("取消"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	s.startProjectImport(repo, func(fn func()) { callbacks <- fn })
	current := s.projectImport
	complete()
	if s.projectImport != current || !current.scanning || len(current.choices) != 0 || len(s.roots()) != 0 {
		t.Fatal("cancelled scan changed a later import")
	}
	awaitProjectImport(t, s, callbacks)
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if s.projectImport != nil || len(s.roots()) != 0 {
		t.Fatal("Escape did not cancel the import")
	}
}

func TestProjectImportMarksExistingRepositories(t *testing.T) {
	parent := t.TempDir()
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	testGit(t, "init", alpha)
	testGit(t, "init", beta)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), values: preferences{Roots: []string{alpha}}, systemLanguage: "zh-CN"}
	scanFolderForImport(t, s, parent)
	defer s.closeProjectImport()
	if len(s.projectImport.choices) != 2 || s.projectImport.selectedCount() != 1 || !s.projectImport.choices[0].imported {
		t.Fatalf("existing repository not marked: %+v", s.projectImport)
	}
	s.projectImport.selectAll(false)
	s.projectImport.selectAll(true)
	if s.projectImport.selectedCount() != 1 || s.projectImport.choices[0].selected {
		t.Fatal("select all selected an existing repository")
	}
	view := ui.NewTester(s.projectImportDialogView, 900, 720)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if !view.HasText("已导入") {
		t.Fatal("existing repository is not marked in the dialog")
	}
	if info, ok := view.AccessByRole(ui.RoleCheckBox, alpha); !ok || !info.Checked || !info.Disabled {
		t.Fatalf("imported repository should be checked and disabled: %+v", info)
	}
	view.Click(alpha)
	if s.projectImport.choices[0].selected {
		t.Fatal("existing repository checkbox is enabled")
	}
}

func TestProjectImportSaveFailureKeepsChoices(t *testing.T) {
	repo := t.TempDir()
	testGit(t, "init", repo)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &settings{path: filepath.Join(blocked, "config.yaml")}
	scanFolderForImport(t, s, repo)
	defer s.closeProjectImport()
	s.confirmProjectImport()
	if s.projectImport == nil || s.projectImport.selectedCount() != 1 || len(s.roots()) != 0 || s.toast == nil {
		t.Fatal("failed save lost the selection or changed projects")
	}
}

func TestProjectImportTreeShowsSelectedRepositoryRoot(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "direct-repository")
	testGit(t, "init", repo)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml")}
	scanFolderForImport(t, s, repo)
	defer s.closeProjectImport()
	view := ui.NewTester(s.projectImportDialogView, 760, 640)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if _, ok := view.Find(repo); !ok || !view.HasText("direct-repository") {
		t.Fatal("selected repository root is missing from tree")
	}
	if err := view.Click("direct-repository"); err != nil {
		t.Fatal(err)
	}
	if s.projectImport.selectedCount() != 0 {
		t.Fatal("selected root repository cannot be unchecked")
	}
}

func TestProjectImportRefreshReloadsCurrentFolder(t *testing.T) {
	parent := t.TempDir()
	first := filepath.Join(parent, "first")
	testGit(t, "init", first)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), systemLanguage: "zh-CN"}
	scanFolderForImport(t, s, parent)
	defer s.closeProjectImport()
	callbacks := make(chan func(), 2)
	s.repo.dispatch = func(fn func()) { callbacks <- fn }
	second := filepath.Join(parent, "second")
	testGit(t, "init", second)
	view := ui.NewTester(s.projectImportDialogView, 760, 640)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	if err := view.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	current := s.projectImport
	if current == nil || !current.scanning || current.root != parent {
		t.Fatal("refresh did not rescan the current folder")
	}
	view.Frame()
	view.Click("刷新")
	if s.projectImport != current {
		t.Fatal("refresh started another scan while loading")
	}
	awaitProjectImport(t, s, callbacks)
	if current.err != "" || len(current.choices) != 2 || current.choices[1].node.Path != second {
		t.Fatalf("refresh did not update repositories: %+v", current)
	}
	if len(s.roots()) != 0 {
		t.Fatal("refresh imported projects without confirmation")
	}
}

func TestProjectImportFolderCheckboxes(t *testing.T) {
	parent := t.TempDir()
	team := filepath.Join(parent, "team")
	nested := filepath.Join(team, "nested")
	first, second := filepath.Join(team, "first"), filepath.Join(nested, "second")
	imported := filepath.Join(nested, "imported")
	existingFolder := filepath.Join(parent, "existing")
	existingRepo := filepath.Join(existingFolder, "repo")
	outside := filepath.Join(parent, "outside")
	for _, path := range []string{first, second, imported, outside, existingRepo} {
		testGit(t, "init", path)
	}
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), systemLanguage: "zh-CN", values: preferences{Roots: []string{imported, existingRepo}}}
	scanFolderForImport(t, s, parent)
	defer s.closeProjectImport()
	view := ui.NewTester(s.projectImportDialogView, 760, 640)
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	view.Frame()
	check := func(label string, checked, mixed bool) ui.AccessInfo {
		t.Helper()
		view.Frame()
		info, ok := view.AccessByRole(ui.RoleCheckBox, label)
		if !ok || info.Checked != checked || info.Mixed != mixed {
			t.Fatalf("checkbox %s: %+v, want checked=%v mixed=%v", label, info, checked, mixed)
		}
		return info
	}
	teamLabel, nestedLabel := "选择文件夹 "+team, "选择文件夹 "+nested
	teamBox := check(teamLabel, true, false)
	for _, label := range []string{nestedLabel, first, second, outside} {
		info := check(label, true, false)
		if info.Bounds.X != teamBox.Bounds.X {
			t.Fatalf("checkboxes are not left-aligned: %s at %v, folder at %v", label, info.Bounds, teamBox.Bounds)
		}
	}
	if info := check(imported, true, false); !info.Disabled || info.Bounds.X != teamBox.Bounds.X {
		t.Fatal("imported repository checkbox is enabled or misaligned")
	}
	existingLabel := "选择文件夹 " + existingFolder
	if info := check(existingLabel, true, false); !info.Disabled || info.Bounds.X != teamBox.Bounds.X {
		t.Fatal("folder containing only imported repositories is enabled or misaligned")
	}
	view.Click(existingLabel)
	if s.projectImport.selectedCount() != 3 {
		t.Fatal("disabled folder checkbox changed selection")
	}
	if err := view.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	check(imported, true, false)
	check(existingLabel, true, false)
	check(teamLabel, false, true)
	check(nestedLabel, false, true)
	check(first, false, false)
	if s.projectImport.selectedCount() != 0 {
		t.Fatal("already imported repositories counted as new imports")
	}
	if err := view.Click("全选"); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, true, false)
	if err := view.Click(first); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, false, true)
	check(nestedLabel, true, false)
	if err := view.Click(teamLabel); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, true, false)
	if s.projectImport.selectedCount() != 3 || !view.HasText("second") {
		t.Fatal("folder checkbox did not select descendants or collapsed the folder")
	}
	if err := view.Click(teamLabel); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, false, true)
	check(nestedLabel, false, true)
	check(imported, true, false)
	check(outside, true, false)
	if err := view.Click(team); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("second") {
		t.Fatal("folder did not collapse")
	}
	if err := view.Click(teamLabel); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, true, false)
	if view.HasText("second") || s.projectImport.selectedCount() != 3 {
		t.Fatal("collapsed folder checkbox did not select hidden descendants")
	}
	view.Key(0, ui.KeySpace)
	check(teamLabel, false, true)
	if s.projectImport.selectedCount() != 1 {
		t.Fatal("keyboard checkbox toggle did not clear descendants")
	}
	if err := view.Click(team); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(nestedLabel); err != nil {
		t.Fatal(err)
	}
	check(teamLabel, false, true)
	check(nestedLabel, true, false)
	check(first, false, false)
	if err := view.Click("导入所选（2）"); err != nil {
		t.Fatal(err)
	}
	if !equalPaths(s.roots(), []string{imported, existingRepo, outside, second}) {
		t.Fatalf("folder selection imported incorrect paths: %v", s.roots())
	}
}
