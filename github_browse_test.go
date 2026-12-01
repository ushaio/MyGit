package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
)

// TestGitHubRepoPageRenders drives the read-only repository page through headless
// frames: an expanded tree with the README beside it, then one file open.
func TestGitHubRepoPageRenders(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.gh.token = "token"
	s.gh.browse = &githubBrowse{
		repo:     github.Repo{FullName: "ushaio/mygit", Owner: "ushaio", Name: "mygit", DefaultBranch: "main", Stars: 12, Private: true, Language: "Go"},
		ref:      "main",
		open:     map[string]bool{"src": true},
		branches: []string{"main", "dev"},
		tree: buildRepoTree([]github.TreeEntry{
			{Path: "src", Type: "tree"},
			{Path: "src/main.go", Type: "blob"},
			{Path: "src/app.go", Type: "blob"},
			{Path: "README.md", Type: "blob"},
		}),
		readDone:   true,
		readmePath: "README.md",
		readme:     "# MyGit\n\nA **worktree** client.\n\n- one\n- two\n\n```go\nfmt.Println(\"hi\")\n```\n\nSee [docs](https://example.com).\n",
	}
	if page := ui.NewTester(s.githubRepoPage, 1000, 700); page == nil {
		t.Fatal("no page for the README")
	}

	s.gh.browse.filePath = "src/main.go"
	s.gh.browse.file = &github.File{Name: "main.go", Path: "src/main.go", Size: 12, Content: []byte("package main\n")}
	if page := ui.NewTester(s.githubRepoPage, 1000, 700); page == nil {
		t.Fatal("no page for a file")
	}

	s.gh.browse.fileErr = "boom"
	s.gh.browse.file = nil
	if page := ui.NewTester(s.githubRepoPage, 1000, 700); page == nil {
		t.Fatal("no page for a file error")
	}

	s.gh.browse.treeErr = "token expired"
	if page := ui.NewTester(s.githubRepoPage, 1000, 700); page == nil {
		t.Fatal("no page for a repository error")
	}
}

// TestBuildRepoTree checks the flat listing becomes folders-first hierarchy.
func TestBuildRepoTree(t *testing.T) {
	tree := buildRepoTree([]github.TreeEntry{
		{Path: "b.txt", Type: "blob"},
		{Path: "z-dir", Type: "tree"},
		{Path: "z-dir/inner.go", Type: "blob"},
		{Path: "z-dir/deep", Type: "tree"},
		{Path: "z-dir/deep/x.go", Type: "blob"},
		{Path: "a.txt", Type: "blob"},
	})
	if len(tree) != 3 {
		t.Fatalf("root = %d nodes, want 3", len(tree))
	}
	if !tree[0].dir || tree[0].name != "z-dir" {
		t.Errorf("first node = %+v, want the folder first", tree[0])
	}
	if tree[1].name != "a.txt" || tree[2].name != "b.txt" {
		t.Errorf("files = %q, %q", tree[1].name, tree[2].name)
	}
	if files, dirs := countTree(tree); files != 4 || dirs != 2 {
		t.Errorf("countTree = %d files, %d folders; want 4, 2", files, dirs)
	}
}

// TestGitHubSettingsRenders opens the Settings dialog on the GitHub category, so
// the authentication and token fields build without a real window.
func TestGitHubSettingsRenders(t *testing.T) {
	s := &settings{systemLanguage: "en", open: true}
	s.view = components.SettingsState{Category: "github"}
	if page := ui.NewTester(s.render, 1000, 760); page == nil {
		t.Fatal("no page")
	}
}

// TestGitHubRepoTitleRenders builds the title bar for a browsed repository.
func TestGitHubRepoTitleRenders(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.gh.browse = &githubBrowse{repo: github.Repo{FullName: "ushaio/mygit", Owner: "ushaio", Name: "mygit"}}
	if page := ui.NewTester(s.githubRepoTitle, 600, 48); page == nil {
		t.Fatal("no page")
	}
}
