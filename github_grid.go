package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/kit/sidebar"
)

type githubGridRepo struct {
	repo           github.Repo
	local          *projectNode
	owned, starred bool
}

func (s *settings) showingGitHub() bool { return s.gh.gridOpen || s.gh.browse != nil }

func (s *settings) openGitHubGrid() {
	s.gh.gridOpen, s.gh.browse = true, nil
	if !s.gh.loaded && !s.gh.loading && s.gh.err == "" {
		s.restoreGitHubCache()
		if !s.gh.loaded {
			s.loadGitHub(false)
		}
	}
	s.scanLocalRepos()
	if s.gh.loaded && !s.gh.lists.loaded && s.gh.lists.err == "" {
		s.loadGitHubLists(false)
	}
	s.invalidate()
}

func (s *settings) githubGridRepos() []githubGridRepo {
	local := map[string]*projectNode{}
	walkProjects(s.projectTree, func(node *projectNode) {
		if node.Repository && !node.Missing && !node.Removed {
			local[node.Path] = node
		}
	})
	repos := make([]githubGridRepo, 0, len(s.gh.owned)+len(s.gh.starred))
	seen := map[string]int{}
	add := func(repo github.Repo, owned bool) {
		key := strings.ToLower(repo.FullName)
		if index, ok := seen[key]; ok {
			repos[index].owned = repos[index].owned || owned
			repos[index].starred = repos[index].starred || !owned
			return
		}
		seen[key] = len(repos)
		repos = append(repos, githubGridRepo{repo: repo, local: local[s.gh.local[key]], owned: owned, starred: !owned})
	}
	for _, repo := range s.gh.owned {
		add(repo, true)
	}
	for _, repo := range s.gh.starred {
		add(repo, false)
	}
	if _, _, address, _ := github.ParseRepositoryAddress(s.gh.gridQuery); address {
		if s.gh.lookup.repo == nil || s.gh.lookup.query != strings.TrimSpace(s.gh.gridQuery) {
			return nil
		}
		repo := *s.gh.lookup.repo
		return []githubGridRepo{{repo: repo, local: local[s.gh.local[strings.ToLower(repo.FullName)]], starred: s.githubRepoStarred(repo)}}
	}
	if s.gh.gridFilter == 2 && s.gh.lists.selected != "" {
		for _, list := range s.gh.lists.values {
			if list.ID == s.gh.lists.selected {
				repos = nil
				for _, repo := range list.Repos {
					repos = append(repos, githubGridRepo{repo: repo, local: local[s.gh.local[strings.ToLower(repo.FullName)]], starred: true})
				}
				break
			}
		}
	}
	query := strings.ToLower(strings.TrimSpace(s.gh.gridQuery))
	filtered := repos[:0]
	for _, item := range repos {
		if s.gh.gridFilter == 1 && !item.owned || s.gh.gridFilter == 2 && !item.starred {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.repo.FullName+"\n"+item.repo.Description+"\n"+item.repo.Language), query) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func (s *settings) openGitHubGridRepo(item githubGridRepo) {
	if item.local != nil {
		s.selectProject(item.local, s.repositoryDispatch())
		s.invalidate()
		return
	}
	s.openGitHubRepo(item.repo)
}

func (s *settings) githubGridTitle(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		components.Icon(c, sourceIcon("github")).Size(18, 18).Shrink(0)
		components.Text(c, "GitHub").Bold().SingleLine()
		if s.gh.account.Login != "" {
			components.Text(c, "@"+s.gh.account.Login).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…").MinWidth(0)
		}
	})
}

func (s *settings) githubGridPage(c *ui.Context) {
	t, p := c.Theme(), &s.gh
	ui.Column(c).Key("github-repositories-page").Fill().Padding(sidebar.HeaderHeight(c), 0, 0, 0).Children(func() {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		ui.Column(c).Fill().Padding(t.Space(3)).Gap(t.Space(2)).Children(func() {
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				if components.IconButton(c, lucide.ArrowLeft(), s.text("返回项目"), components.IconButtonCompact).Clicked() {
					p.gridOpen = false
					s.restoreProjectSelection(s.repositoryDispatch())
					s.invalidate()
				}
				components.Text(c, s.text("关联仓库")).FontSize(16).Bold().Grow(1).MinWidth(0)
				if p.loading {
					components.Spinner(c, components.SpinnerRing).Size(16, 16)
				}
				if components.IconButton(c, lucide.RefreshCw(), s.text("刷新"), components.IconButtonCompact).Disabled(p.loading).Clicked() {
					s.loadGitHub(true)
					s.loadGitHubLists(true)
				}
			})
			ui.Row(c).FillWidth().Shrink(0).Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
				if components.Tabs(c, &p.gridFilter, components.TabsUnderline, s.text("全部"), s.text("我的仓库"), s.text("星标仓库")).List.Changed() {
					p.grid.ScrollTo(0, ui.Start)
					if p.gridFilter == 2 && !p.lists.loaded && p.lists.err == "" {
						s.loadGitHubLists(false)
					}
				}
				search := components.TextBox(c, &p.gridQuery, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Label(s.text("搜索关联仓库")).Placeholder(s.text("搜索名称或粘贴 GitHub 地址…")).Grow(1).MinWidth(t.Space(44)).MaxWidth(t.Space(80))
				if search.Changed() {
					s.githubQueryChanged()
				}
				search.OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter {
						return false
					}
					p.gridQuery = k.Text()
					s.lookupGitHubRepository()
					return true
				})
				if _, _, address, _ := github.ParseRepositoryAddress(p.gridQuery); address {
					if components.Button(c, s.text("查找仓库"), components.ButtonSecondary).Disabled(p.lookup.loading).Clicked() {
						s.lookupGitHubRepository()
					}
				}
			})
			if p.gridFilter == 2 && !isGitHubAddressQuery(p.gridQuery) {
				s.githubListFilter(c)
			}
			repos := s.githubGridRepos()
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				if isGitHubAddressQuery(p.gridQuery) {
					components.Text(c, s.text("地址查询结果")).FontSize(11).TextColor(t.TextMuted)
				}
				components.Text(c, fmt.Sprintf(s.text("共 %d 个仓库"), len(repos))).FontSize(11).TextColor(t.TextMuted)
				if since := s.githubSinceText(p.syncedAt); since != "" && !isGitHubAddressQuery(p.gridQuery) {
					components.Text(c, s.text("上次同步")+" "+since).FontSize(11).TextColor(t.TextMuted)
				}
			})
			if p.err != "" {
				ui.Row(c).FillWidth().Shrink(0).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Text(c, p.err).FontSize(12).Wrap().Grow(1).MinWidth(0).TextColor(t.Danger)
					if components.Button(c, s.text("GitHub 设置"), components.ButtonSecondary).Clicked() {
						s.openSettingsCategory("github")
					}
				})
			}
			if len(repos) == 0 {
				ui.Column(c).FillWidth().Grow(1).Center().Gap(t.Space(3)).Children(func() {
					switch {
					case p.lookup.loading:
						components.Spinner(c, components.SpinnerRing)
						components.Text(c, s.text("正在查找仓库…")).FontSize(12).TextColor(t.TextMuted)
					case p.lookup.err != "":
						components.Text(c, p.lookup.err).FontSize(12).Wrap().FillWidth().TextColor(t.Danger)
						if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
							s.lookupGitHubRepository()
						}
					case isGitHubAddressQuery(p.gridQuery):
						components.Text(c, s.text("按回车或点击「查找仓库」读取该地址。")).FontSize(12).Wrap().TextColor(t.TextMuted)
					case p.loading || p.gridFilter == 2 && p.lists.loading:
						components.Spinner(c, components.SpinnerRing)
						components.Text(c, s.text("正在读取 GitHub…")).FontSize(12).TextColor(t.TextMuted)
					case p.err != "":
						components.Icon(c, lucide.CircleAlert()).Size(28, 28).TextColor(t.TextMuted)
						components.Text(c, s.text("无法读取 GitHub")).FontSize(13)
						if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
							s.loadGitHub(true)
						}
					case strings.TrimSpace(p.gridQuery) != "":
						components.Icon(c, lucide.Search()).Size(28, 28).TextColor(t.TextMuted)
						components.Text(c, s.text("没有匹配的仓库")).FontSize(13)
						if components.Button(c, s.text("清除搜索"), components.ButtonSecondary).Clicked() {
							p.gridQuery = ""
							s.githubQueryChanged()
						}
					default:
						components.Icon(c, lucide.FolderGit2()).Size(28, 28).TextColor(t.TextMuted)
						components.Text(c, s.text("这里还没有仓库")).FontSize(13)
					}
				})
				return
			}
			p.grid.Key = func(i int) any { return strings.ToLower(repos[i].repo.FullName) }
			components.GridView(c, &p.grid, len(repos), t.Space(60), t.Space(36), func(i int) {
				s.githubGridCard(c, repos[i])
			}).FillWidth().Grow(1).MinHeight(0)
		})
	})
}

func (s *settings) githubGridCard(c *ui.Context, item githubGridRepo) {
	t, repo := c.Theme(), item.repo
	card := ui.ButtonBase(c).Column().Fill().MinWidth(0).AlignItems(ui.Start).Padding(t.Space(3)).Gap(t.Space(1.25)).
		Label(repo.FullName).Border(1, t.Border).Radius(t.Radius).Background(t.Surface).Cursor(ui.CursorPointer)
	if card.Hovered() {
		card.Background(t.SurfaceHover).Border(1, t.Accent.Alpha(.5))
	}
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			components.Icon(c, lucide.FolderGit2()).Size(16, 16).Shrink(0).TextColor(t.TextMuted)
			name := components.Text(c, repo.Name).FontSize(14).Bold().SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			components.Tooltip(c, name, repo.FullName)
			if repo.Private {
				components.Icon(c, lucide.Lock()).Size(14, 14).Shrink(0).TextColor(t.TextMuted).Label(s.text("私有仓库"))
			}
			s.githubCollectionMenuButton(c, repo)
		})
		components.Text(c, repo.Owner).FillWidth().TextAlign(ui.Start).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		components.Text(c, repo.Description).FontSize(12).TextColor(t.TextMuted).Wrap().MaxLines(2).Ellipsis("…").FillWidth()
		ui.Spacer(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			if repo.Language != "" {
				components.Text(c, repo.Language).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…").MinWidth(0)
			}
			components.Icon(c, lucide.Star()).Size(12, 12).Shrink(0).TextColor(t.TextMuted)
			components.Text(c, formatCount(repo.Stars)).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
			ui.Spacer(c)
			if item.local != nil {
				components.Text(c, s.text("已在本地")).FontSize(11).TextColor(t.Accent).SingleLine().Shrink(0)
			}
			if repo.Archived {
				components.Text(c, s.text("已归档")).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
			}
		})
	})
	card.OnClick(func() { s.openGitHubGridRepo(item) })
	card.ContextMenu(func(m *ui.Menu) {
		if m.Item(s.text("打开")).Chosen() {
			s.openGitHubGridRepo(item)
		}
		if item.local == nil && m.Item(s.text("克隆")).Chosen() {
			s.cloneGitHubRepo(repo)
		}
		if m.Item(s.text("打开网页")).Chosen() {
			c.OpenURL(repo.HTMLURL)
		}
		if m.Item(s.text("复制仓库地址")).Chosen() {
			c.WriteClipboard(repo.CloneURL)
		}
	})
}
