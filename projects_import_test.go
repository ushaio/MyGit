package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func importFolder(t *testing.T, s *settings, path string) {
	t.Helper()
	scanFolderForImport(t, s, path)
	if s.projectImport.err != "" {
		t.Fatal(s.projectImport.err)
	}
	s.confirmProjectImport()
	if s.projectImport != nil {
		s.closeProjectImport()
	}
}

func scanFolderForImport(t *testing.T, s *settings, path string) {
	t.Helper()
	callbacks := make(chan func(), 64)
	s.startDirectorySelection(func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{path}, nil
	}, func(fn func()) { callbacks <- fn })
	select {
	case fn := <-callbacks:
		fn()
	case <-time.After(10 * time.Second):
		t.Fatal("project import timed out")
	}
	awaitProjectImport(t, s, callbacks)
}

func awaitProjectImport(t *testing.T, s *settings, callbacks <-chan func()) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for s.projectImport != nil && s.projectImport.scanning {
		select {
		case fn := <-callbacks:
			fn()
		case <-deadline:
			t.Fatal("project scan timed out")
		}
	}
}

func TestImportFolderStoresRepositoryPaths(t *testing.T) {
	parent := t.TempDir()
	alpha := filepath.Join(parent, "alpha")
	beta := filepath.Join(parent, "group", "beta")
	testGit(t, "init", alpha)
	testGit(t, "init", "--bare", beta)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), statePath: filepath.Join(t.TempDir(), "state.yaml")}
	importFolder(t, s, parent)
	if !equalPaths(s.roots(), []string{alpha, beta}) {
		t.Fatalf("imported paths = %v, want repository paths", s.roots())
	}
	finishScan(t, s)
	for _, node := range s.projectTree.Children {
		if !node.Repository || len(node.Children) != 0 {
			t.Fatalf("import kept a containing folder: %+v", node)
		}
	}
	values, err := loadPreferences(s.path)
	if err != nil || !equalPaths(values.Roots, []string{alpha, beta}) {
		t.Fatalf("saved repository paths: %+v, %v", values, err)
	}
	state, err := loadSidebarState(s.statePath)
	if err != nil || state.Roots[parent] != nil || state.Roots[alpha] == nil || state.Roots[beta] == nil {
		t.Fatalf("saved repository state: %+v, %v", state.Roots, err)
	}
	restarted := &settings{values: values, state: state}
	finishScan(t, restarted)
	if got := pathsOf(restarted.allProjects(restarted.projectTree)); !equalPaths(got, []string{alpha, beta}) {
		t.Fatalf("restarted projects = %v", got)
	}

	later := filepath.Join(parent, "later")
	testGit(t, "init", later)
	finishScan(t, s)
	if findProject(s.projectTree, later) != nil {
		t.Fatal("refresh imported a repository from the discarded scan folder")
	}
}

func TestImportOverlappingFoldersDeduplicatesRepositories(t *testing.T) {
	parent := t.TempDir()
	alpha := filepath.Join(parent, "alpha")
	beta := filepath.Join(parent, "beta")
	testGit(t, "init", alpha)
	testGit(t, "init", beta)
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), statePath: filepath.Join(t.TempDir(), "state.yaml")}
	importFolder(t, s, alpha)
	finishScan(t, s)
	existing := s.state.Roots[alpha]
	existing.Pinned, existing.Group, existing.Icon = true, "work", "icon.png"
	importFolder(t, s, parent)
	if !equalPaths(s.roots(), []string{alpha, beta}) {
		t.Fatalf("overlapping import = %v", s.roots())
	}
	importFolder(t, s, parent)
	if !equalPaths(s.roots(), []string{alpha, beta}) {
		t.Fatalf("repeated import = %v", s.roots())
	}
	if s.state.Roots[alpha] != existing || !existing.Pinned || existing.Group != "work" || existing.Icon != "icon.png" {
		t.Fatal("duplicate import replaced project state")
	}

	nested := filepath.Join(alpha, "nested")
	testGit(t, "init", nested)
	importFolder(t, s, nested)
	if !equalPaths(s.roots(), []string{alpha, beta, nested}) {
		t.Fatalf("explicit nested repository import = %v", s.roots())
	}
}

func TestImportEmptyFolderDoesNotSaveIt(t *testing.T) {
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml")}
	scanFolderForImport(t, s, t.TempDir())
	defer s.closeProjectImport()
	if len(s.roots()) != 0 {
		t.Fatalf("empty folder was added: %v", s.roots())
	}
	if s.projectImport == nil || len(s.projectImport.choices) != 0 || s.projectImport.err != "" {
		t.Fatalf("empty scan result: %+v", s.projectImport)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Fatalf("empty scan wrote preferences: %v", err)
	}
}

func TestImportReadsRepositorySourceAfterConfirmation(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	testGit(t, "init", repo)
	testGit(t, "-C", repo, "remote", "add", "origin", "https://github.com/example/repo.git")
	s := &settings{path: filepath.Join(t.TempDir(), "config.yaml"), statePath: filepath.Join(t.TempDir(), "state.yaml")}
	scanFolderForImport(t, s, repo)
	defer s.closeProjectImport()
	if len(s.projectImport.choices) != 1 || s.projectImport.choices[0].node.Source != "" {
		t.Fatal("import discovery loaded repository metadata before confirmation")
	}
	s.confirmProjectImport()
	finishScan(t, s)
	node := findProject(s.projectTree, repo)
	if node == nil || !node.Repository || node.Source != "github" || !equalPaths(s.roots(), []string{repo}) {
		t.Fatalf("imported repository did not load its source: %+v", node)
	}
}
