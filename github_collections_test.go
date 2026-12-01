package main

import (
	"encoding/json"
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
)

type collectionRequest struct {
	query     string
	variables map[string]any
	reply     chan string
}

func collectionsTest(t *testing.T) (*settings, func() collectionRequest, func(func() bool)) {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if err := githubauth.SaveToken("github", "github.com", "test-token"); err != nil {
		t.Fatal(err)
	}
	requests := make(chan collectionRequest, 16)
	inbox := make(chan func(), 16)
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return nil, err
		}
		request := collectionRequest{query: payload.Query, variables: payload.Variables, reply: make(chan string, 1)}
		requests <- request
		select {
		case body := <-request.reply:
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	s := githubGridFixture()
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	next := func() collectionRequest {
		t.Helper()
		select {
		case r := <-requests:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("GitHub request did not start")
			return collectionRequest{}
		}
	}
	pump := func(done func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !done() {
			select {
			case fn := <-inbox:
				fn()
			case <-deadline:
				t.Fatal("GitHub state did not settle")
			}
		}
	}
	return s, next, pump
}

func TestGitHubAddressSearchIgnoresFiltersAndRejectsOldResults(t *testing.T) {
	s, next, pump := collectionsTest(t)
	s.gh.gridFilter = 1
	s.gh.gridQuery = "https://github.com/old/repo"
	s.lookupGitHubRepository()
	old := next()
	s.gh.gridQuery = "https://github.com/new/repo"
	s.lookupGitHubRepository()
	latest := next()
	latest.reply <- `{"data":{"repository":{"id":"new","name":"repo","nameWithOwner":"new/repo","owner":{"login":"new"},"url":"https://github.com/new/repo"}}}`
	old.reply <- `{"data":{"repository":{"id":"old","nameWithOwner":"old/repo"}}}`
	pump(func() bool { return !s.gh.lookup.loading && s.gh.lookup.repo != nil })
	if repos := s.githubGridRepos(); len(repos) != 1 || repos[0].repo.FullName != "new/repo" {
		t.Fatalf("address query filtered or overwritten: %+v", repos)
	}
	s.gh.gridQuery = "Go"
	s.githubQueryChanged()
	if s.gh.lookup.repo != nil || s.gh.lookup.loading {
		t.Fatal("text search retained URL request")
	}
}

func TestGitHubStarButtonDoesNotOpenCardAndUpdatesCache(t *testing.T) {
	s, next, pump := collectionsTest(t)
	repo := github.Repo{NodeID: "R", FullName: "outside/tool", Owner: "outside", Name: "tool", Stars: 9}
	page := ui.NewTester(func(c *ui.Context) { s.githubGridCard(c, githubGridRepo{repo: repo}) }, 320, 210)
	if err := page.Click("加星标"); err != nil {
		t.Fatal(err)
	}
	request := next()
	if !strings.HasPrefix(request.query, "mutation AddStar") {
		t.Fatalf("wrong action: %s", request.query)
	}
	if s.gh.browse != nil {
		t.Fatal("star click also opened the card")
	}
	s.starGitHubRepo(repo)
	request.reply <- `{"data":{"addStar":{"starrable":{"id":"R","viewerHasStarred":true,"stargazerCount":10}}}}`
	pump(func() bool { return !s.gh.starBusy["outside/tool"] })
	if s.gh.starred[0].FullName != "outside/tool" || s.gh.starred[0].Stars != 10 {
		t.Fatalf("star not reflected: %+v", s.gh.starred)
	}
	if got := github.FlattenPages(s.githubCacheSnapshot().Starred); len(got) != len(s.gh.starred) || got[0].FullName != "outside/tool" {
		t.Fatal("cache did not include new star")
	}
	page.Frame()
	if !page.HasText("已星标") {
		t.Fatal("star button did not update")
	}
}

func TestGitHubListDialogFiltersAndCreatesList(t *testing.T) {
	s, next, pump := collectionsTest(t)
	repo := s.gh.owned[0]
	s.gh.lists.values = []github.UserList{{ID: "L1", Name: "Existing", Repos: []github.Repo{repo}}, {ID: "L2", Name: "Tools"}}
	s.gh.gridFilter = 2
	s.gh.lists.selected = "L1"
	if got := s.githubGridRepos(); len(got) != 1 || got[0].repo.FullName != repo.FullName {
		t.Fatalf("List filter: %+v", got)
	}
	s.gh.listDialog = &githubListDialog{open: true, repo: repo, selected: map[string]bool{}}
	page := ui.NewTester(s.githubListDialogView, 720, 720)
	if err := page.Click("Tools"); err != nil {
		t.Fatal(err)
	}
	if !s.gh.listDialog.selected["L2"] {
		t.Fatal("List checkbox did not select")
	}
	if err := page.Click("新建 List"); err != nil {
		t.Fatal(err)
	}
	if err := page.Click("List 名称"); err != nil {
		t.Fatal(err)
	}
	page.Type("Reading")
	if err := page.Click("创建 List"); err != nil {
		t.Fatal(err)
	}
	request := next()
	if request.variables["name"] != "Reading" {
		t.Fatalf("creation fields: %v", request.variables)
	}
	request.reply <- `{"data":{"createUserList":{"list":{"id":"L3","name":"Reading"}}}}`
	pump(func() bool { return !s.gh.listDialog.busy })
	page.Frame()
	if !s.gh.listDialog.selected["L3"] || !page.HasText("Reading") || !s.gh.listDialog.open {
		t.Fatal("created List not selected for adding")
	}
}

func TestGitHubListFailureKeepsSuccessfulStar(t *testing.T) {
	s, next, pump := collectionsTest(t)
	repo := github.Repo{NodeID: "R", FullName: "new/repo", Owner: "new", Name: "repo"}
	s.gh.lists.values = []github.UserList{{ID: "L", Name: "Tools"}}
	s.gh.listDialog = &githubListDialog{open: true, repo: repo, selected: map[string]bool{"L": true}}
	s.addGitHubRepoToLists()
	next().reply <- `{"data":{"addStar":{"starrable":{"id":"R","viewerHasStarred":true,"stargazerCount":1}}}}`
	next().reply <- `{"errors":[{"message":"Lists permission denied"}]}`
	pump(func() bool { return !s.gh.listDialog.busy })
	if !s.githubRepoStarred(repo) || !s.gh.listDialog.open || !strings.Contains(s.gh.listDialog.err, "已加星标") {
		t.Fatalf("partial success lost: %+v", s.gh.listDialog)
	}
	if !s.gh.listDialog.selected["L"] {
		t.Fatal("failed assignment lost selections")
	}
}

func TestGitHubTokenChangeIgnoresPendingLists(t *testing.T) {
	s, next, pump := collectionsTest(t)
	finished := false
	onMain := s.repo.dispatch
	s.repo.dispatch = func(fn func()) { onMain(func() { fn(); finished = true }) }
	s.loadGitHubLists(true)
	request := next()
	s.invalidateGitHubRequests()
	request.reply <- `{"data":{"viewer":{"lists":{"nodes":[],"pageInfo":{}}}}}`
	pump(func() bool { return finished })
	if s.gh.lists.loaded || s.gh.lists.loading {
		t.Fatal("old token's Lists applied to the new session")
	}
}

func TestGitHubListsPersistWithAccountCache(t *testing.T) {
	s := githubGridFixture()
	s.path = filepath.Join(t.TempDir(), "config.yaml")
	s.gh.lists.values = []github.UserList{{ID: "L", Name: "Tools", IsPrivate: true, Repos: []github.Repo{s.gh.owned[0]}}}
	if err := saveJSON(s.githubCachePath(), s.githubCacheSnapshot()); err != nil {
		t.Fatal(err)
	}
	restored := &settings{path: s.path}
	restored.restoreGitHubCache()
	if !restored.gh.lists.loaded || len(restored.gh.lists.values) != 1 || len(restored.gh.lists.values[0].Repos) != 1 {
		t.Fatalf("Lists cache: %+v", restored.gh.lists)
	}
}

func TestGitHubSearchAndAddToListThroughUI(t *testing.T) {
	s, next, pump := collectionsTest(t)
	s.gh.gridFilter = 1
	page := ui.NewTester(s.rootContent, 960, 800)
	if err := page.Click("搜索关联仓库"); err != nil {
		t.Fatal(err)
	}
	page.Type("https://github.com/external/tool")
	page.Key(0, ui.KeyEnter)
	request := next()
	if request.variables["owner"] != "external" || request.variables["name"] != "tool" {
		t.Fatalf("search target: %+v", request.variables)
	}
	request.reply <- `{"data":{"repository":{"id":"R","name":"tool","nameWithOwner":"external/tool","owner":{"login":"external"},"url":"https://github.com/external/tool"}}}`
	pump(func() bool { return !s.gh.lookup.loading })
	page.Frame()
	if !page.HasText("external/tool") || !page.HasText("地址查询结果") {
		t.Fatalf("search result missing: %v", page.Texts())
	}
	if err := page.Click("添加到 List"); err != nil {
		t.Fatal(err)
	}
	const listResponse = `{"data":{"viewer":{"lists":{"nodes":[{"id":"old","name":"Existing"},{"id":"new","name":"Tools"}],"pageInfo":{}}}}}`
	respondItems := func() {
		t.Helper()
		for i := 0; i < 2; i++ {
			r := next()
			switch r.variables["id"] {
			case "old":
				r.reply <- `{"data":{"node":{"id":"old","items":{"nodes":[{"id":"R","nameWithOwner":"external/tool"}],"pageInfo":{}}}}}`
			case "new":
				r.reply <- `{"data":{"node":{"id":"new","items":{"nodes":[],"pageInfo":{}}}}}`
			default:
				t.Fatalf("unexpected list request: %+v", r)
			}
		}
	}
	next().reply <- listResponse
	respondItems()
	pump(func() bool { return !s.gh.lists.loading })
	page.Frame()
	if s.gh.browse != nil {
		t.Fatal("list action unexpectedly opened repository")
	}
	if err := page.Click("Tools"); err != nil {
		t.Fatal(err)
	}
	if err := page.Click("加星标并添加"); err != nil {
		t.Fatal(err)
	}
	next().reply <- `{"data":{"addStar":{"starrable":{"id":"R","viewerHasStarred":true,"stargazerCount":5}}}}`
	next().reply <- listResponse
	respondItems()
	mutation := next()
	ids := mutation.variables["lists"].([]any)
	if len(ids) != 2 || ids[0] != "old" || ids[1] != "new" {
		t.Fatalf("original List was not retained: %v", ids)
	}
	mutation.reply <- `{"data":{"updateUserListsForItem":{"item":{"id":"R"},"lists":[{"id":"old"},{"id":"new"}]}}}`
	pump(func() bool { return !s.gh.listDialog.busy })
	page.Frame()
	if s.gh.listDialog.open || !s.gh.lookup.repo.ViewerHasStarred || len(s.gh.lists.values[1].Repos) != 1 {
		t.Fatal("successful star and List assignment did not update the page")
	}
}
