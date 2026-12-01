package main

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zalando/go-keyring"
	"mygit/github"
	"mygit/githubauth"
	appTheme "mygit/kit/theme"
)

func githubGridFixture() *settings {
	s := &settings{systemLanguage: "zh-CN"}
	s.gh = githubPanel{account: github.Account{Login: "ushaio"}, loaded: true, localDone: true, gridOpen: true, source: "keyring", syncedAt: time.Now()}
	s.gh.lists.loaded = true
	s.gh.owned = []github.Repo{
		{FullName: "ushaio/mygit", Owner: "ushaio", Name: "mygit", Description: "以 worktree 为核心的原生 Git 客户端，管理分支、更改和工作流。", Language: "Go", Stars: 12, Private: true},
		{FullName: "ushaio/emulsion", Owner: "ushaio", Name: "emulsion", Description: "整理图片、视频与创作资源，让跨设备的素材保持有序。", Language: "TypeScript", Stars: 38},
		{FullName: "ushaio/very-long-repository-name-for-desktop-tools", Owner: "ushaio", Name: "very-long-repository-name-for-desktop-tools", Description: "A long description that checks the layout when repository names and metadata need more room. It should stay within the card without moving the next row.", Language: "Rust", Stars: 1440, Archived: true},
	}
	s.gh.starred = []github.Repo{s.gh.owned[0],
		{FullName: "egoist/mygo", Owner: "egoist", Name: "mygo", Description: "Native desktop applications in Go.", Language: "Go", Stars: 2870},
		{FullName: "yuin/goldmark", Owner: "yuin", Name: "goldmark", Description: "A Markdown parser written in Go.", Language: "Go", Stars: 4200},
		{FullName: "yairm210/Unciv", Owner: "yairm210", Name: "Unciv", Description: "Open-source strategy game.", Language: "Kotlin", Stars: 11600},
	}
	node := &projectNode{Path: "/projects/mygit", Repository: true, Source: "github"}
	s.projectTree = &projectNode{Children: []*projectNode{node}}
	s.gh.local = map[string]string{"ushaio/mygit": node.Path}
	return s
}

func TestGitHubGridIncludesLocalAndDeduplicatesMembership(t *testing.T) {
	s := githubGridFixture()
	s.sidebarQuery = "unrelated sidebar search"
	repos := s.githubGridRepos()
	if len(repos) != 6 || repos[0].local == nil || !repos[0].owned || !repos[0].starred {
		t.Fatalf("repositories: %+v", repos)
	}
	s.gh.gridFilter = 1
	if len(s.githubGridRepos()) != 3 {
		t.Fatal("owned filter lost repositories")
	}
	s.gh.gridFilter = 2
	if len(s.githubGridRepos()) != 4 {
		t.Fatal("starred filter lost the repository that is also owned")
	}
	s.gh.gridQuery = "KOTLIN"
	if got := s.githubGridRepos(); len(got) != 1 || got[0].repo.Name != "Unciv" {
		t.Fatalf("language search: %+v", got)
	}
	s.gh.gridFilter, s.gh.gridQuery = 0, "跨设备"
	if got := s.githubGridRepos(); len(got) != 1 || got[0].repo.Name != "emulsion" {
		t.Fatalf("description search: %+v", got)
	}
}

func TestGitHubAccountOpensGridAndRemoteBackPreservesFilter(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	s := githubGridFixture()
	s.gh.gridOpen = false
	local := &projectNode{Path: "/previous-project"}
	s.selectedProject = local
	s.state.SelectedProjects = map[string]string{globalRoot: local.Path}
	inbox := make(chan func(), 8)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	page := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(244).FillHeight().Children(func() { s.githubAccountRow(c) })
			ui.Box(c).Grow(1).FillHeight().Children(func() { s.rootContent(c) })
		})
	}, 1240, 820)
	if err := page.Click("@ushaio"); err != nil {
		t.Fatal(err)
	}
	if !s.gh.gridOpen || !page.HasText("关联仓库") {
		t.Fatal("account click did not replace the content with the grid")
	}
	if s.selectedProject != local || s.state.SelectedProjects[globalRoot] != local.Path {
		t.Fatal("grid navigation changed the local selection")
	}
	if err := page.Click("星标仓库"); err != nil {
		t.Fatal(err)
	}
	if s.gh.gridFilter != 2 {
		t.Fatal("filter did not change")
	}
	if err := page.Click("egoist/mygo"); err != nil {
		t.Fatal(err)
	}
	if s.gh.browse == nil || s.gh.browse.repo.FullName != "egoist/mygo" {
		t.Fatal("card did not open the remote repository")
	}
	if err := page.Click("返回仓库宫格"); err != nil {
		t.Fatal(err)
	}
	if s.gh.browse != nil || !s.gh.gridOpen || s.gh.gridFilter != 2 {
		t.Fatal("return did not preserve grid filter")
	}
	select {
	case callback := <-inbox:
		callback()
	case <-time.After(5 * time.Second):
		t.Fatal("credential callback did not finish")
	}
	if s.gh.browse != nil {
		t.Fatal("late credential result reopened a repository")
	}
}

func TestGitHubGridResponsiveAndKeyboard(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	for _, width := range []int{480, 960} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			s := githubGridFixture()
			s.repo.dispatch = func(func()) {}
			page := ui.NewTester(func(c *ui.Context) { c.SetTheme(appTheme.LightPalette()); s.githubGridPage(c) }, width, 780)
			page.Frame()
			for _, name := range []string{"ushaio/mygit", "ushaio/emulsion"} {
				r, found := page.Find(name)
				if !found || r.W < 210 || r.X < 0 || r.X+r.W > float32(width)+1 {
					t.Fatalf("card %s outside grid at %d: %+v", name, width, r)
				}
			}
			for i := 0; i < 20 && !page.Focused("ushaio/emulsion"); i++ {
				page.Key(0, ui.KeyTab)
			}
			if !page.Focused("ushaio/emulsion") {
				t.Fatal("keyboard cannot reach repository card")
			}
			page.Key(0, ui.KeyEnter)
			if s.gh.browse == nil || s.gh.browse.repo.Name != "emulsion" {
				t.Fatal("keyboard did not activate the card")
			}
		})
	}
}

func TestGitHubGridEmptyAndErrorStates(t *testing.T) {
	s := githubGridFixture()
	s.gh.gridQuery = "does-not-exist"
	page := ui.NewTester(s.githubGridPage, 680, 700)
	if !page.HasText("没有匹配的仓库") {
		t.Fatal("missing search empty state")
	}
	if err := page.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	if s.gh.gridQuery != "" || !page.HasText("mygit") {
		t.Fatal("clear search did not restore repositories")
	}
	s.gh.owned, s.gh.starred = nil, nil
	s.gh.loading = true
	page.Frame()
	if !page.HasText("正在读取 GitHub…") {
		t.Fatal("missing loading state")
	}
	s.gh.loading, s.gh.err = false, "request failed"
	page.Frame()
	if !page.HasText("无法读取 GitHub") || !page.HasText("重试") {
		t.Fatal("missing error state or retry")
	}
	s.gh.err = ""
	page.Frame()
	if !page.HasText("这里还没有仓库") {
		t.Fatal("missing empty account state")
	}
}

func TestGitHubGridOpensLocalRepository(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testGit(t, "init", "-b", "main", repo)
	testGit(t, "-C", repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
	s := githubGridFixture()
	local := s.projectTree.Children[0]
	local.Path = repo
	s.gh.local["ushaio/mygit"] = repo
	s.statePath = filepath.Join(t.TempDir(), "state.yaml")
	inbox := make(chan func(), 128)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	t.Cleanup(func() {
		if s.repo.view != nil {
			s.repo.view.Close()
		}
	})
	page := ui.NewTester(s.githubGridPage, 960, 760)
	if err := page.Click("ushaio/mygit"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for s.overview.Loading || s.repositoryLoading() {
		select {
		case callback := <-inbox:
			callback()
		case <-deadline:
			t.Fatal("local repository did not load")
		}
	}
	if s.showingGitHub() || s.selectedProject != local || s.overview.SelectedPath != repo {
		t.Fatalf("local card navigation: %+v", s.overview)
	}
}

func TestGitHubCachedRepositoryLoadsStoredTokenBeforeRequests(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if err := githubauth.SaveToken("github", "github.com", "stored-test-token"); err != nil {
		t.Fatal(err)
	}
	requests := make(chan *http.Request, 3)
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		requests <- r
		return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"message":"not found"}`)), Request: r}, nil
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	s := githubGridFixture()
	s.gh.source, s.gh.token = githubSourceCache, ""
	inbox := make(chan func(), 4)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	s.openGitHubRepo(s.gh.owned[0])
	deadline := time.After(5 * time.Second)
	select {
	case callback := <-inbox:
		callback()
	case <-deadline:
		t.Fatal("token was not read")
	}
	for i := 0; i < 3; i++ {
		select {
		case request := <-requests:
			if request.Header.Get("Authorization") != "Bearer stored-test-token" {
				t.Error("repository request did not use stored token")
			}
		case <-deadline:
			t.Fatal("repository requests did not start")
		}
		select {
		case callback := <-inbox:
			callback()
		case <-deadline:
			t.Fatal("repository response was not applied")
		}
	}
	if s.gh.token != "stored-test-token" {
		t.Fatal("cached repository did not load its credential")
	}
}

func TestGitHubGridLeavesForOpenTerminal(t *testing.T) {
	s := githubGridFixture()
	key := terminalKey("/projects/mygit")
	s.terminalTabs = map[string][]*terminalTab{key: {{id: 1}}}
	s.terminalActive = map[string]int{}
	s.showOpenTerminal(key, 1)
	if s.showingGitHub() || s.content != contentTerminal {
		t.Fatal("terminal selection left the repository grid visible")
	}
}
