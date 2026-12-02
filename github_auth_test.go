package main

import (
	"errors"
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
	"mygit/workflows"
)

func githubAccountTest(t *testing.T, token string, transport workflowTestTransport) (*settings, func() func()) {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if token != "" {
		if err := githubauth.SaveToken("github", "github.com", token); err != nil {
			t.Fatal(err)
		}
	}
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: transport}
	t.Cleanup(func() { http.DefaultClient = previous })
	inbox := make(chan func(), 4)
	s := &settings{systemLanguage: "zh-CN"}
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	s.openSettingsCategory("github")
	return s, func() func() {
		t.Helper()
		select {
		case apply := <-inbox:
			return apply
		case <-time.After(5 * time.Second):
			t.Fatal("no GitHub result")
			return nil
		}
	}
}

func githubTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestGitHubSettingsRestoresSavedAccount(t *testing.T) {
	for _, tc := range []struct {
		name, token, want string
		status            int
		cached            bool
	}{
		{"saved token without repository cache", "stored-token", "已连接 @current", 200, false},
		{"expired token with cached account", "stored-token", "令牌无效或已过期", 401, true},
		{"removed token with cached account", "", "未连接", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s, next := githubAccountTest(t, tc.token, func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer stored-token" {
					return nil, errors.New("unexpected GitHub request")
				}
				return githubTestResponse(tc.status, `{"login":"current"}`), nil
			})
			if tc.cached {
				s.gh.account = github.Account{Login: "previous"}
				s.gh.loaded = true
			}
			page := ui.NewTester(s.render, 1100, 760)
			if !page.HasText("正在连接…") {
				t.Fatalf("first frame did not check stored credentials: %v", page.Texts())
			}
			next()()
			page.Frame()
			page.Frame()
			if !page.HasText(tc.want) || page.HasText("@previous") || page.HasText("stored-token") {
				t.Fatalf("incorrect account status: %v", page.Texts())
			}
			field, ok := page.AccessByRole(ui.RoleTextField, "个人令牌")
			if !ok || field.Value != "" || !field.Password || (field.Placeholder == "已保存令牌，输入新令牌可替换") != (tc.token != "") {
				t.Fatalf("incorrect saved credential hint: %q", field.Placeholder)
			}
			save, ok := page.AccessByRole(ui.RoleButton, "保存令牌")
			if !ok || !save.Disabled {
				t.Fatal("empty token can be submitted")
			}
			var wantCalls int32
			if tc.token != "" {
				wantCalls = 1
			}
			if got := calls.Load(); got != wantCalls {
				t.Fatalf("sent %d requests, want %d", got, wantCalls)
			}
		})
	}
}

func TestGitHubSettingsRemovalDuringAccountCheck(t *testing.T) {
	var calls atomic.Int32
	s, next := githubAccountTest(t, "stored-token", func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return githubTestResponse(200, `{"login":"removed"}`), nil
	})
	page := ui.NewTester(s.render, 1100, 760)
	s.loadGitHub(false)
	delayedResult := next()
	if err := page.Click("移除令牌"); err != nil {
		t.Fatal(err)
	}
	delayedResult()
	page.Frame()
	if !page.HasText("未连接") || page.HasText("@removed") || s.gh.token != "" || s.githubTabAvailable() || s.gh.loading {
		t.Fatalf("old check restored removed account: %v", page.Texts())
	}
	if calls.Load() != 1 {
		t.Fatal("removing the token resumed the previous repository load")
	}
}

func TestGitHubSettingsRetryResumesSidebar(t *testing.T) {
	var checks atomic.Int32
	s, next := githubAccountTest(t, "stored-token", func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/user":
			if checks.Add(1) == 1 {
				return nil, errors.New("network offline")
			}
			return githubTestResponse(200, `{"login":"current"}`), nil
		case "/user/starred":
			return githubTestResponse(200, `[]`), nil
		case "/user/repos":
			return githubTestResponse(200, `[{"name":"app","full_name":"current/app","owner":{"login":"current"}}]`), nil
		}
		return nil, errors.New("unexpected GitHub route")
	})
	s.platformTab = "github"
	page := ui.NewTester(s.render, 1100, 760)
	ui.NewTester(s.githubSection, 280, 700)
	next()()
	page.Frame()
	if !page.HasText("network offline") || s.gh.loading {
		t.Fatalf("offline status: %v", page.Texts())
	}
	if err := page.Click("重试"); err != nil {
		t.Fatal(err)
	}
	next()()
	page.Frame()
	if !page.HasText("已连接 @current") || !s.gh.loading {
		t.Fatalf("account retry did not resume the visible sidebar: %v", page.Texts())
	}
	next()()
	if !s.gh.loaded || len(s.gh.owned) != 1 || s.gh.owned[0].FullName != "current/app" || checks.Load() != 2 {
		t.Fatalf("retried sidebar: owned=%v, account checks=%d", s.gh.owned, checks.Load())
	}
}

func TestGitHubAndWorkflowsRequireStoredToken(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	t.Setenv("GH_TOKEN", "environment-token")
	t.Setenv("GITHUB_TOKEN", "another-environment-token")
	if _, err := resolveGitHubToken("github.com"); !errors.Is(err, errGitHubNoToken) {
		t.Fatalf("missing personal token: %v", err)
	}
	if err := githubauth.SaveToken("github", "github.com", "personal-token"); err != nil {
		t.Fatal(err)
	}
	if token, err := resolveGitHubToken("github.com"); err != nil || token != "personal-token" {
		t.Fatalf("resolved token: %q, %v", token, err)
	}
	s := &settings{}
	target := workflows.WorkflowTarget{Platform: "github", Host: "github.com"}
	account, err := s.flowService().Account(target)
	if err != nil || !account.Configured {
		t.Fatalf("workflow account: %+v, %v", account, err)
	}
	if err := githubauth.DeleteToken("github", "github.com"); err != nil {
		t.Fatal(err)
	}
	account, err = s.flowService().Account(target)
	if !errors.Is(err, errGitHubNoToken) || account.Configured {
		t.Fatalf("workflow retained another credential: %+v, %v", account, err)
	}
}
