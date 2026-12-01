package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zalando/go-keyring"
	"mygit/github"
	"mygit/githubauth"
)

func TestGitHubEmptyRepositoryAndRefreshAfterFirstPush(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if err := githubauth.SaveToken("github", "github.com", "test-token"); err != nil {
		t.Fatal(err)
	}
	var populated atomic.Bool
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch {
		case strings.Contains(r.URL.Path, "/git/trees/"):
			if populated.Load() {
				body = `{"tree":[{"path":"README.md","type":"blob"}],"truncated":false}`
			} else {
				status = 409
				body = `{"message":"Git Repository is empty."}`
			}
		case strings.HasSuffix(r.URL.Path, "/branches"):
			if populated.Load() {
				body = `[{"name":"main"}]`
			} else {
				body = `[]`
			}
		case strings.HasSuffix(r.URL.Path, "/readme"):
			if populated.Load() {
				body = `{"name":"README.md","path":"README.md","encoding":"base64","content":"` + base64.StdEncoding.EncodeToString([]byte("# First commit\n")) + `"}`
			} else {
				status = 404
				body = `{"message":"Not Found"}`
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			status = 500
			body = `{}`
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	s := &settings{systemLanguage: "zh-CN"}
	inbox := make(chan func(), 16)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	pump := func(done func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !done() {
			select {
			case fn := <-inbox:
				fn()
			case <-deadline:
				t.Fatal("repository did not finish loading")
			}
		}
	}
	s.openGitHubRepo(github.Repo{Owner: "o", Name: "empty", FullName: "o/empty"})
	pump(func() bool { b := s.gh.browse; return !b.treeBusy && !b.branchBusy && b.readDone })
	page := ui.NewTester(s.githubRepoPage, 760, 640)
	if !page.HasText("这个仓库还没有提交") || s.gh.browse.treeErr != "" {
		t.Fatalf("empty repository treated as error: %v", page.Texts())
	}
	if page.HasText("GitHub 设置") || page.HasText("重试") {
		t.Fatal("empty repository prompted authentication repair")
	}
	if !page.HasText("克隆") || !page.HasText("加星标") || !page.HasText("添加到 List") {
		t.Fatal("empty repository lost its repository actions")
	}
	populated.Store(true)
	if err := page.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { b := s.gh.browse; return !b.treeBusy && !b.branchBusy && b.readDone })
	page.Frame()
	if s.gh.browse.empty || page.HasText("这个仓库还没有提交") || !page.HasText("First commit") {
		t.Fatalf("first push did not replace empty state: %v", page.Texts())
	}
}
