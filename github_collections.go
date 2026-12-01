package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
)

type githubListsState struct {
	values          []github.UserList
	loaded, loading bool
	err, selected   string
	request         uint64
}

type githubLookupState struct {
	query   string
	repo    *github.Repo
	loading bool
	err     string
	request uint64
	cancel  context.CancelFunc
}

type githubListDialog struct {
	open, busy, creating   bool
	repo                   github.Repo
	selected               map[string]bool
	err, name, description string
	private                bool
}

func (s *settings) invalidateGitHubRequests() {
	p := &s.gh
	p.generation++
	p.readRequest++
	p.loading = false
	p.lists = githubListsState{}
	if p.lookup.cancel != nil {
		p.lookup.cancel()
	}
	p.lookup = githubLookupState{request: p.lookup.request + 1}
	p.listDialog = nil
	p.starBusy = nil
}

func (s *settings) loadGitHubLists(force bool) {
	p := &s.gh
	if p.lists.loading || p.lists.loaded && !force || p.listDialog != nil && p.listDialog.busy {
		return
	}
	p.lists.request++
	request, generation := p.lists.request, p.generation
	p.lists.loading, p.lists.err = true, ""
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var lists []github.UserList
		if err == nil {
			lists, err = github.NewClient(token).UserLists(ctx)
		}
		onMain(func() {
			if generation != p.generation || request != p.lists.request {
				return
			}
			p.lists.loading = false
			if err != nil {
				p.lists.err = s.githubProblem(err)
			} else {
				p.lists.values, p.lists.loaded = lists, true
				if p.lists.selected != "" && !slices.ContainsFunc(lists, func(l github.UserList) bool { return l.ID == p.lists.selected }) {
					p.lists.selected = ""
				}
				s.saveGitHubCache()
			}
			s.invalidate()
		})
	}()
}

func (s *settings) githubQueryChanged() {
	p := &s.gh
	if p.lookup.cancel != nil {
		p.lookup.cancel()
	}
	p.lookup = githubLookupState{request: p.lookup.request + 1}
	p.grid.ScrollTo(0, ui.Start)
}

func (s *settings) lookupGitHubRepository() {
	p := &s.gh
	owner, name, address, err := github.ParseRepositoryAddress(p.gridQuery)
	if !address {
		return
	}
	s.githubQueryChanged()
	p.lookup.query = strings.TrimSpace(p.gridQuery)
	if err != nil {
		p.lookup.err = err.Error()
		s.invalidate()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	p.lookup.cancel = cancel
	p.lookup.loading = true
	request, generation := p.lookup.request, p.generation
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var repo github.Repo
		if err == nil {
			repo, err = github.NewClient(token).Repository(ctx, owner, name)
		}
		onMain(func() {
			if generation != p.generation || request != p.lookup.request {
				return
			}
			p.lookup.loading = false
			p.lookup.cancel = nil
			if err != nil {
				p.lookup.err = s.githubProblem(err)
			} else {
				p.lookup.repo = &repo
			}
			s.invalidate()
		})
	}()
}

func (s *settings) githubRepoStarred(repo github.Repo) bool {
	return repo.ViewerHasStarred || slices.ContainsFunc(s.gh.starred, func(r github.Repo) bool { return strings.EqualFold(r.FullName, repo.FullName) })
}

func (s *settings) starGitHubRepo(repo github.Repo) {
	p := &s.gh
	key := strings.ToLower(repo.FullName)
	if p.starBusy[key] || s.githubRepoStarred(repo) || p.listDialog != nil && p.listDialog.busy {
		return
	}
	if p.starBusy == nil {
		p.starBusy = map[string]bool{}
	}
	p.starBusy[key] = true
	generation := p.generation
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var updated github.Repo
		if err == nil {
			updated, err = github.NewClient(token).AddStar(ctx, repo)
		}
		onMain(func() {
			if generation != p.generation {
				return
			}
			delete(p.starBusy, key)
			if err != nil {
				s.toast = &ui.Toast{Title: s.text("加星标失败"), Description: s.githubProblem(err), Type: components.ToastError}
			} else {
				s.applyGitHubStar(updated)
				s.toast = &ui.Toast{Title: s.text("已加星标"), Description: updated.FullName}
			}
			s.invalidate()
		})
	}()
}

func (s *settings) applyGitHubStar(repo github.Repo) {
	p := &s.gh
	p.readRequest++
	p.loading = false
	update := func(repos []github.Repo) []github.Repo {
		result := slices.Clone(repos)
		for i := range result {
			if strings.EqualFold(result[i].FullName, repo.FullName) {
				result[i] = repo
			}
		}
		return result
	}
	starred := update(p.starred)
	if !slices.ContainsFunc(starred, func(r github.Repo) bool { return strings.EqualFold(r.FullName, repo.FullName) }) {
		starred = append([]github.Repo{repo}, starred...)
	}
	p.starred, p.owned = starred, update(p.owned)
	p.starredPages = []github.RepoPage{{Repos: slices.Clone(p.starred)}}
	p.ownedPages = []github.RepoPage{{Repos: slices.Clone(p.owned)}}
	if p.lookup.repo != nil && strings.EqualFold(p.lookup.repo.FullName, repo.FullName) {
		p.lookup.repo = &repo
	}
	if p.browse != nil && strings.EqualFold(p.browse.repo.FullName, repo.FullName) {
		p.browse.repo = repo
	}
	if p.listDialog != nil && strings.EqualFold(p.listDialog.repo.FullName, repo.FullName) {
		p.listDialog.repo = repo
	}
	lists := slices.Clone(p.lists.values)
	for i := range lists {
		lists[i].Repos = update(lists[i].Repos)
	}
	p.lists.values = lists
	s.saveGitHubCache()
}

func (s *settings) openGitHubListDialog(repo github.Repo) {
	s.gh.listDialog = &githubListDialog{open: true, repo: repo, selected: map[string]bool{}}
	s.loadGitHubLists(true)
	s.invalidate()
}

func (s *settings) addGitHubRepoToLists() {
	p := &s.gh
	d := p.listDialog
	if d == nil || d.busy || p.lists.loading || p.lists.err != "" {
		return
	}
	ids := []string{}
	for _, list := range p.lists.values {
		if d.selected[list.ID] {
			ids = append(ids, list.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	d.busy, d.err = true, ""
	repo, generation := d.repo, p.generation
	needsStar := !s.githubRepoStarred(repo)
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var lists []github.UserList
		var starred *github.Repo
		if err == nil {
			client := github.NewClient(token)
			if needsStar {
				repo, err = client.AddStar(ctx, repo)
				if err == nil {
					starred = &repo
				}
			}
			if err == nil {
				lists, err = client.AddToLists(ctx, repo, ids)
			}
		}
		onMain(func() {
			if generation != p.generation || p.listDialog != d {
				return
			}
			d.busy = false
			if starred != nil {
				s.applyGitHubStar(*starred)
			}
			if err != nil {
				d.err = s.githubProblem(err)
				if starred != nil {
					d.err = s.text("已加星标，但添加到 List 失败：") + d.err
				}
			} else {
				p.lists.request++
				p.lists.loading = false
				p.lists.values = lists
				p.lists.loaded = true
				p.lists.err = ""
				d.open = false
				s.saveGitHubCache()
				s.toast = &ui.Toast{Title: s.text("已添加到 List"), Description: repo.FullName}
			}
			s.invalidate()
		})
	}()
}

func (s *settings) createGitHubList() {
	p := &s.gh
	d := p.listDialog
	if d == nil || d.busy || p.lists.loading || strings.TrimSpace(d.name) == "" {
		return
	}
	d.busy, d.err = true, ""
	name, description, private, generation := d.name, d.description, d.private, p.generation
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var list github.UserList
		if err == nil {
			list, err = github.NewClient(token).CreateList(ctx, name, description, private)
		}
		onMain(func() {
			if generation != p.generation || p.listDialog != d {
				return
			}
			d.busy = false
			if err != nil {
				d.err = s.githubProblem(err)
			} else {
				p.lists.values = append(slices.Clone(p.lists.values), list)
				d.selected[list.ID] = true
				d.creating = false
				d.name = ""
				d.description = ""
				s.saveGitHubCache()
			}
			s.invalidate()
		})
	}()
}
