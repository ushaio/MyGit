package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
	"mygit/kit/lucide"
)

func isGitHubAddressQuery(query string) bool {
	_, _, address, _ := github.ParseRepositoryAddress(query)
	return address
}

func (s *settings) githubListFilter(c *ui.Context) {
	p, t := &s.gh, c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			components.Icon(c, lucide.List()).Size(16, 16).TextColor(t.TextMuted)
			choices := []string{""}
			for _, list := range p.lists.values {
				choices = append(choices, list.ID)
			}
			choice := settingsSelect(c, &p.lists.selected, s.text("List 分类"), choices, func(id string) string {
				if id == "" {
					return s.text("全部 Lists")
				}
				for _, list := range p.lists.values {
					if list.ID == id {
						return fmt.Sprintf("%s (%d)", list.Name, len(list.Repos))
					}
				}
				return ""
			}).Width(t.Space(65)).Disabled(p.lists.loading || !p.lists.loaded)
			if choice.Changed() {
				p.grid.ScrollTo(0, ui.Start)
			}
			if p.lists.loading {
				components.Spinner(c, components.SpinnerRing).Size(14, 14)
			}
			if components.IconButton(c, lucide.RefreshCw(), s.text("刷新 Lists"), components.IconButtonCompact).Disabled(p.lists.loading).Clicked() {
				s.loadGitHubLists(true)
			}
		})
		if p.lists.err != "" {
			components.Text(c, p.lists.err).FontSize(12).Wrap().FillWidth().TextColor(t.Danger)
		}
	})
}

func (s *settings) githubCollectionMenuButton(c *ui.Context, repo github.Repo) {
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(c.Theme().Space(.5)).Children(func() {
		starred := s.githubRepoStarred(repo)
		label := s.text("加星标")
		if starred {
			label = s.text("已星标")
		}
		star := components.IconButton(c, lucide.Star(), label, components.IconButtonCompact).Disabled(starred || s.gh.starBusy[strings.ToLower(repo.FullName)])
		if starred {
			star.TextColor(c.Theme().Accent)
		}
		star.OnClick(func() { s.starGitHubRepo(repo) })
		components.IconButton(c, lucide.ListPlus(), s.text("添加到 List"), components.IconButtonCompact).
			OnClick(func() { s.openGitHubListDialog(repo) })
	})
}

func (s *settings) githubListDialogView(c *ui.Context) {
	d := s.gh.listDialog
	if d == nil || !d.open {
		return
	}
	t := c.Theme()
	components.Dialog(c, &d.open, components.DialogOptions{Label: s.text("添加到 List"), DisableBackdropClose: d.busy, DisableEscapeClose: d.busy}, func(panel ui.Element) {
		panel.Width(t.Space(115)).Padding(t.Space(4)).Gap(t.Space(3)).Children(func() {
			components.Text(c, s.text("添加到 List")).FontSize(16).Bold()
			components.Text(c, d.repo.FullName).FontSize(12).SingleLine().Ellipsis("…").FillWidth().TextColor(t.TextMuted)
			if s.gh.lists.loading {
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Spinner(c, components.SpinnerRing)
					components.Text(c, s.text("正在读取 Lists…")).FontSize(12)
				})
			} else if s.gh.lists.err != "" {
				components.Text(c, s.gh.lists.err).FontSize(12).Wrap().FillWidth().TextColor(t.Danger)
				if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
					s.loadGitHubLists(true)
				}
			} else {
				if len(s.gh.lists.values) == 0 {
					components.Text(c, s.text("还没有 List，可以新建一个分类。")).FontSize(12).TextColor(t.TextMuted)
				}
				components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Height(min(t.Space(55), float32(len(s.gh.lists.values))*t.Space(9))).Children(func() {
					ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(2)).Disabled(d.busy).Children(func() {
						for _, list := range s.gh.lists.values {
							present := slices.ContainsFunc(list.Repos, func(repo github.Repo) bool { return strings.EqualFold(repo.FullName, d.repo.FullName) })
							on := present || d.selected[list.ID]
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								if components.Checkbox(c, &on, list.Name).Grow(1).MinWidth(0).Disabled(present).Changed() {
									d.selected[list.ID] = on
								}
								if list.IsPrivate {
									components.Icon(c, lucide.Lock()).Size(12, 12).TextColor(t.TextMuted)
								}
								if present {
									components.Text(c, s.text("已添加")).FontSize(11).TextColor(t.TextMuted)
								}
							})
						}
					})
				})
			}
			if !d.creating {
				if components.Button(c, s.text("新建 List"), components.ButtonSecondary).Disabled(d.busy || s.gh.lists.loading || s.gh.lists.err != "").Clicked() {
					d.creating = true
				}
			} else {
				ui.Column(c).FillWidth().Gap(t.Space(2)).Disabled(d.busy).Children(func() {
					components.TextBox(c, &d.name, components.TextBoxOptions{}).FillWidth().Label(s.text("List 名称")).Placeholder(s.text("List 名称"))
					components.TextBox(c, &d.description, components.TextBoxOptions{}).FillWidth().Label(s.text("List 描述")).Placeholder(s.text("描述（可选）"))
					components.Checkbox(c, &d.private, s.text("私密 List"))
					if components.Button(c, s.text("创建 List"), components.ButtonSecondary).Disabled(strings.TrimSpace(d.name) == "").Clicked() {
						s.createGitHubList()
					}
				})
			}
			if d.err != "" {
				components.Text(c, d.err).FontSize(12).Wrap().FillWidth().TextColor(t.Danger)
			}
			ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				if d.busy {
					components.Spinner(c, components.SpinnerRing).Size(14, 14)
				}
				if components.Button(c, s.text("取消"), components.ButtonGhost).Disabled(d.busy).Clicked() {
					d.open = false
				}
				selected := false
				for _, value := range d.selected {
					selected = selected || value
				}
				label := s.text("添加")
				if !s.githubRepoStarred(d.repo) {
					label = s.text("加星标并添加")
				}
				if components.Button(c, label, components.ButtonPrimary).Disabled(!selected || d.busy || s.gh.lists.loading || s.gh.lists.err != "").Clicked() {
					s.addGitHubRepoToLists()
				}
			})
		})
	})
}
