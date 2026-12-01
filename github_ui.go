package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
	"mygit/kit/lucide"
)

const (
	// githubSourceCache marks lists restored from disk instead of read with a
	// token, so the status line does not claim a connection it has not made.
	githubSourceCache = "cache"

	// githubRowChunk is how many fetched repositories a group lists before the
	// "show all" row; the account can have hundreds.
	githubRowChunk = 80
)

// githubPanel is the GitHub platform tab's state: the account it reads with, the
// two fetched lists, and the filter and disclosure state of this view.
type githubPanel struct {
	generation  uint64
	readRequest uint64
	lists       githubListsState
	lookup      githubLookupState
	listDialog  *githubListDialog
	starBusy    map[string]bool
	token       string
	source      string // "keyring" or "cache", once there is something to show
	account     github.Account
	starred     []github.Repo
	owned       []github.Repo
	// starredPages and ownedPages are the lists page by page, with the validators
	// GitHub issued: the refresh sends them back so unchanged pages cost a 304
	// instead of a download, and the cache stores them for the next session.
	starredPages []github.RepoPage
	ownedPages   []github.RepoPage
	// syncedAt is when the lists were last read from GitHub, not when the cache
	// was restored.
	syncedAt time.Time
	// cacheRead records that the snapshot was looked at, so an empty cache does
	// not make every frame retry it.
	cacheRead bool
	loaded    bool
	loading   bool
	err       string
	// local maps a lower-case "owner/name" to the folder of the project already
	// on disk, found once per session by reading the projects' remotes.
	local       map[string]string
	localBusy   bool
	localDone   bool
	localOpen   *bool
	ownedOpen   *bool
	starOpen    *bool
	moreOwned   bool
	moreStarred bool
	// browse is the repository shown in the content area, or nil.
	browse     *githubBrowse
	gridOpen   bool
	gridQuery  string
	gridFilter int
	grid       components.GridState
	// draft and tokenErr drive the Settings token field, and saving tells it
	// the token is being checked.
	draft    string
	tokenErr string
	saving   bool
	// available caches whether the tab is worth showing before the first read.
	available      bool
	availableKnown bool
}

// githubSection is the body of the GitHub platform tab: the account and its
// repositories, above the projects already cloned to disk.
func (s *settings) githubSection(c *ui.Context) {
	p := &s.gh
	t := c.Theme()
	if !p.loaded && !p.loading && p.err == "" {
		// The tab opens on the last snapshot, so entering it never waits for
		// GitHub. Only a first run, with nothing cached, reads the account here.
		s.restoreGitHubCache()
		if !p.loaded {
			s.loadGitHub(false)
		}
	}
	s.scanLocalRepos()
	s.githubAccountRow(c)
	if p.err != "" {
		components.Text(c, p.err).FontSize(11).Wrap().FillWidth().
			Padding(t.Space(1), t.Space(2)).TextColor(t.Danger)
	}
	locals, owned, starred := s.githubGroups()
	s.githubGroup(c, s.text("本地仓库"), &p.localOpen, len(locals), func() {
		for _, node := range locals {
			s.projectRow(c, node, 0, nil, platformOrderKey("github"))
		}
	})
	s.githubGroup(c, s.text("我的仓库"), &p.ownedOpen, len(owned), func() {
		s.githubRepoRows(c, owned, &p.moreOwned)
	})
	s.githubGroup(c, s.text("星标仓库"), &p.starOpen, len(starred), func() {
		s.githubRepoRows(c, starred, &p.moreStarred)
	})
}

// githubAccountRow names the account the tab reads with, with a refresh button.
func (s *settings) githubAccountRow(c *ui.Context) {
	t := c.Theme()
	p := &s.gh
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(1.5)).
		Padding(t.Space(0.5), t.Space(2)).Children(func() {
		label := s.text("未连接")
		if p.account.Login != "" {
			label = "@" + p.account.Login
		} else if p.loading {
			label = s.text("正在连接…")
		}
		account := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).
			Label(label).Cursor(ui.CursorPointer)
		if p.gridOpen && p.browse == nil {
			account.Background(t.Accent.Alpha(.12))
		} else if account.Hovered() {
			account.Background(t.SurfaceHover)
		}
		account.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
				components.Icon(c, sourceIcon("github")).Size(t.Space(3.5), t.Space(3.5)).Shrink(0).TextColor(t.TextMuted)
				ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(.5)).Children(func() {
					components.Text(c, label).FontSize(12).Bold().SingleLine().Ellipsis("…")
					if since := s.githubSinceText(p.syncedAt); since != "" && p.account.Login != "" {
						components.Text(c, since).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					}
				})
				components.Icon(c, lucide.Grid2x2()).Size(t.Space(3.5), t.Space(3.5)).Shrink(0).TextColor(t.TextMuted)
			})
		})
		components.Tooltip(c, account, s.text("查看关联仓库"))
		if account.Clicked() {
			s.openGitHubGrid()
		}
		if p.loading {
			components.Spinner(c, components.SpinnerRing).Size(t.Space(3.5), t.Space(3.5)).Label(s.text("刷新"))
			return
		}
		if components.IconButton(c, lucide.RefreshCw(), s.text("刷新"), components.IconButtonCompact).Clicked() {
			s.loadGitHub(true)
		}
	})
}

// sidebarSearchBar pins the sidebar's search box at its bottom, so it stays put
// under every tab while the list above scrolls.
func (s *settings) sidebarSearchBar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		ui.Box(c).FillWidth().Shrink(0).Padding(t.Space(1), t.Space(2), t.Space(1.5), t.Space(2)).Children(func() {
			search := components.TextBox(c, &s.sidebarQuery, components.TextBoxOptions{}).FillWidth().
				Label(s.text("搜索")).Placeholder(s.text("搜索项目或仓库…"))
			search.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || !isGitHubAddressQuery(k.Text()) {
					return false
				}
				s.sidebarQuery = ""
				s.openGitHubGrid()
				s.gh.gridQuery = k.Text()
				s.lookupGitHubRepository()
				return true
			})
		})
	})
}

// githubRepoRows lists fetched repositories, stopping at a chunk with a row that
// opens the rest: the sidebar builds every child each frame.
func (s *settings) githubRepoRows(c *ui.Context, repos []github.Repo, more *bool) {
	shown := repos
	if !*more && len(shown) > githubRowChunk {
		shown = shown[:githubRowChunk]
	}
	for _, repo := range shown {
		s.githubRepoRow(c, repo)
	}
	if !*more && len(repos) > githubRowChunk {
		if components.Button(c, fmt.Sprintf(s.text("显示全部 %d 个"), len(repos)), components.ButtonSecondary).
			FillWidth().Shrink(0).Clicked() {
			*more = true
			c.Invalidate()
		}
	}
}

// githubRepoRow is a repository fetched from GitHub that is not on disk. A click
// opens it in the repository view; the clone action sits in its context menu.
func (s *settings) githubRepoRow(c *ui.Context, repo github.Repo) {
	t := c.Theme()
	row := ui.ButtonBase(c).Key("repo:"+repo.FullName).Column().Label(repo.FullName).
		FillWidth().Shrink(0).Padding(t.Space(0.75), t.Space(2)).Radius(t.Radius).
		Gap(t.Space(0.25)).Cursor(ui.CursorPointer)
	switch {
	case s.gh.browse != nil && strings.EqualFold(s.gh.browse.repo.FullName, repo.FullName):
		row.Background(t.Accent.Alpha(.12))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
			components.Text(c, repo.Name).FontSize(12).Grow(1).SingleLine().Ellipsis("…")
			if repo.Private {
				components.Icon(c, lucide.Lock()).Size(t.Space(3), t.Space(3)).Shrink(0).TextColor(t.TextMuted)
			}
			if repo.Stars > 0 {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.5)).Children(func() {
					components.Icon(c, lucide.Star()).Size(t.Space(2.75), t.Space(2.75)).Shrink(0).TextColor(t.TextMuted)
					components.Text(c, formatCount(repo.Stars)).FontSize(10).TextColor(t.TextMuted)
				})
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Text(c, repo.Owner).FontSize(10).Grow(1).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
			components.Text(c, s.text("未克隆")).FontSize(10).Shrink(0).TextColor(t.TextMuted)
		})
	})
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(s.text("打开")).Chosen() {
			s.openGitHubRepo(repo)
		}
		if m.Item(s.text("加星标")).Disabled(s.githubRepoStarred(repo) || s.gh.starBusy[strings.ToLower(repo.FullName)]).Chosen() {
			s.starGitHubRepo(repo)
		}
		if m.Item(s.text("添加到 List")).Chosen() {
			s.openGitHubListDialog(repo)
		}
		if m.Item(s.text("克隆")).Chosen() {
			s.cloneGitHubRepo(repo)
		}
		if m.Item(s.text("打开网页")).Chosen() {
			c.OpenURL(repo.HTMLURL)
		}
		if m.Item(s.text("复制仓库地址")).Chosen() {
			c.WriteClipboard(repo.CloneURL)
		}
	})
	if row.Clicked() {
		s.openGitHubRepo(repo)
	}
}

// githubGroup is a collapsible heading in the tab. Unlike the sidebar's project
// groups it cannot be dragged or merged: its items are not local projects.
func (s *settings) githubGroup(c *ui.Context, label string, expanded **bool, count int, children func()) {
	if *expanded == nil {
		open := label != s.text("星标仓库")
		*expanded = &open
	}
	t := c.Theme()
	var options components.CollapsibleOptions
	options.ArrowPosition = components.ArrowLeft
	options.Sticky = true
	if count > 0 {
		options.Trailing = func() {
			components.Text(c, strconv.Itoa(count)).FontSize(t.Rem(.8)).TextColor(t.TextMuted).
				Padding(t.Space(1), t.Space(2), t.Space(1), 0)
		}
	}
	parts := components.Collapsible(c, label, *expanded, options, func() {
		ui.Column(c).FillWidth().Shrink(0).Gap(1).Children(children)
	})
	parts.Root.FillWidth()
	if count > 0 {
		parts.Trigger.Grow(1)
	} else {
		parts.Trigger.FillWidth()
	}
	parts.Trigger.FontSize(t.Rem(.8)).Bold().TextColor(t.TextMuted).
		Padding(t.Space(1), t.Space(2), t.Space(1), t.Space(2)+t.Space(0.5))
}

// githubGroups splits the tab into the local GitHub projects on disk and the two
// fetched lists. A repository already on disk is left out of the fetched lists,
// so it appears once; the search narrows all three.
func (s *settings) githubGroups() (locals []*projectNode, owned, starred []github.Repo) {
	p := &s.gh
	query := strings.ToLower(strings.TrimSpace(s.sidebarQuery))
	for _, node := range s.platformProjects("github") {
		if query == "" || strings.Contains(strings.ToLower(projectName(node.Path)), query) {
			locals = append(locals, node)
		}
	}
	seen := map[string]bool{}
	for key := range p.local {
		seen[key] = true
	}
	match := func(repo github.Repo) bool {
		key := strings.ToLower(repo.FullName)
		if seen[key] {
			return false
		}
		if query != "" &&
			!strings.Contains(key, query) &&
			!strings.Contains(strings.ToLower(repo.Description), query) &&
			!strings.Contains(strings.ToLower(repo.Language), query) {
			return false
		}
		seen[key] = true
		return true
	}
	for _, repo := range p.owned {
		if match(repo) {
			owned = append(owned, repo)
		}
	}
	for _, repo := range p.starred {
		if match(repo) {
			starred = append(starred, repo)
		}
	}
	return locals, owned, starred
}

// githubTabAvailable reports whether the sidebar should offer the GitHub tab:
// a token or cached repositories are available. It is cached so the tab bar
// does not query the keychain every frame.
func (s *settings) githubTabAvailable() bool {
	p := &s.gh
	if len(p.owned) > 0 || len(p.starred) > 0 || p.loading || p.loaded {
		return true
	}
	if p.availableKnown {
		return p.available
	}
	p.availableKnown = true
	if storedGitHubToken() || s.githubCacheExists() {
		p.available = true
	}
	return p.available
}

// githubSourceLabel says where the token came from, which explains what the
// lists can see.
func (s *settings) githubSourceLabel() string {
	switch s.gh.source {
	case "keyring":
		return s.text("令牌来自设置")
	case githubSourceCache:
		return s.text("本地缓存")
	}
	return s.text("未连接")
}
