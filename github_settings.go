package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/githubauth"
	"mygit/kit"
	"mygit/kit/lucide"
)

// githubSettingsCategory configures the personal token shared by GitHub views.
func (s *settings) githubSettingsCategory() components.SettingsCategory {
	return components.SettingsCategory{
		ID: "github", Title: s.text("GitHub"), Section: s.text("应用"), Icon: lucide.GitFork(),
		Groups: []components.SettingsGroup{{ID: "github", Items: []components.SettingsItem{
			{ID: "github_token", Title: s.text("个人令牌"), Description: s.text("classic 令牌需 repo 权限；细粒度令牌只会返回被授权的仓库。与工作流共用同一份令牌。"), Keywords: []string{"github", "token", "pat", "personal"}, Stacked: true, Build: func(c *ui.Context) {
				components.TextBox(c, &s.gh.draft, components.TextBoxOptions{}).FillWidth().Password().
					Label(s.text("个人令牌")).Placeholder("ghp_…")
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(c.Theme().Space(2)).Children(func() {
					if components.Button(c, s.text("保存令牌"), components.ButtonPrimary).Disabled(s.gh.saving).Clicked() {
						s.saveGitHubToken(s.gh.draft)
					}
					if components.Button(c, s.text("移除令牌"), components.ButtonSecondary).Disabled(s.gh.saving).Clicked() {
						s.deleteGitHubToken()
					}
					if s.gh.saving {
						components.Text(c, s.text("正在验证…")).FontSize(12).TextColor(c.Theme().TextMuted)
					}
				})
				s.githubStatusLine(c)
			}},
		}}},
	}
}

// githubStatusLine shows the token's account or connection error.
func (s *settings) githubStatusLine(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		switch {
		case s.gh.loading:
			components.Text(c, s.text("正在连接…")).FontSize(12).TextColor(t.TextMuted)
		case s.gh.tokenErr != "":
			components.Text(c, s.gh.tokenErr).FontSize(12).Wrap().TextColor(t.Danger)
		case s.gh.account.Login != "":
			components.Text(c, s.text("已连接 @")+s.gh.account.Login+" · "+s.githubSourceLabel()).FontSize(12).TextColor(t.TextMuted)
		case s.gh.err != "":
			components.Text(c, s.gh.err).FontSize(12).Wrap().TextColor(t.Danger)
		default:
			components.Text(c, s.text("未连接")).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// saveGitHubToken checks a pasted token against GET /user, then stores it in the
// keychain the workflows panel reads too.
func (s *settings) saveGitHubToken(draft string) {
	token := strings.TrimSpace(draft)
	if token == "" {
		s.gh.tokenErr = s.text("请输入 GitHub 令牌")
		s.invalidate()
		return
	}
	if s.gh.saving {
		return
	}
	s.gh.saving, s.gh.tokenErr = true, ""
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		account, err := github.NewClient(token).Account(ctx)
		if err == nil {
			err = githubauth.SaveToken("github", "github.com", token)
		}
		onMain(func() {
			s.gh.saving = false
			if err != nil {
				s.gh.tokenErr = s.githubProblem(err)
				s.invalidate()
				return
			}
			// A different account cannot revalidate this cache, and a failed read
			// must not leave the previous account's lists on screen.
			s.invalidateGitHubRequests()
			if s.gh.account.Login != "" && !strings.EqualFold(account.Login, s.gh.account.Login) {
				s.clearGitHubCache()
			}
			s.gh.account = account
			s.gh.draft = ""
			s.gh.loaded = false
			s.gh.availableKnown = false
			if s.flows.target.Platform == "github" {
				s.reloadWorkflows()
			}
			s.loadGitHub(true)
		})
	}()
}

// deleteGitHubToken forgets the saved token and reads again without it.
func (s *settings) deleteGitHubToken() {
	if err := githubauth.DeleteToken("github", "github.com"); err != nil {
		s.gh.tokenErr = err.Error()
		s.invalidate()
		return
	}
	s.gh.token, s.gh.source, s.gh.account = "", "", github.Account{}
	// Removing the token means disconnecting: the cached private repositories go
	// with it instead of staying on disk for the next launch.
	s.clearGitHubCache()
	s.gh.loaded = false
	s.gh.availableKnown = false
	if s.flows.repoPath != "" {
		s.reloadWorkflows()
	}
	s.loadGitHub(true)
}
