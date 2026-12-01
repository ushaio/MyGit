package main

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"mygit/github"
	"mygit/githubauth"
	"mygit/kit"
)

// errGitHubNoToken is reported when no personal token is stored.
var errGitHubNoToken = errors.New("no GitHub token")

// loadGitHub reads the account and both repository lists off the UI thread.
// The pages already on screen are revalidated rather than downloaded again: a
// page GitHub has not changed answers 304, which carries no body and does not
// count against the rate limit, so a refresh costs round trips only. A failed
// read keeps the lists the cache restored, because stale repositories with a
// warning beat an empty sidebar.
func (s *settings) loadGitHub(force bool) {
	p := &s.gh
	if p.loading {
		return
	}
	if p.loaded && !force {
		return
	}
	p.loading, p.err = true, ""
	p.readRequest++
	request, generation := p.readRequest, p.generation
	// Snapshot before leaving the UI thread: the goroutine must not read state
	// the window can change underneath it.
	cached := githubCacheFile{Account: p.account, Starred: p.starredPages, Owned: p.ownedPages}
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		token, err := resolveGitHubToken("github.com")
		var (
			account        github.Account
			starred, owned []github.RepoPage
		)
		if err == nil {
			client := github.NewClient(token)
			if account, err = client.Account(ctx); err == nil {
				// A cache written for another account describes someone else's
				// lists: those pages cannot be revalidated, only replaced.
				cachedStarred, cachedOwned := cached.Starred, cached.Owned
				if !strings.EqualFold(account.Login, cached.Account.Login) {
					cachedStarred, cachedOwned = nil, nil
				}
				if starred, err = client.StarredPages(ctx, cachedStarred); err == nil {
					owned, err = client.OwnedPages(ctx, cachedOwned)
				}
			}
		}
		onMain(func() {
			if generation != p.generation || request != p.readRequest {
				return
			}
			p.loading = false
			if account.Login != "" && !strings.EqualFold(account.Login, p.account.Login) {
				// Nothing belonging to the previous account may stay on screen.
				p.starred, p.owned = nil, nil
				p.starredPages, p.ownedPages = nil, nil
				p.lists = githubListsState{}
			}
			// The token and the account are known as soon as they resolve, even
			// when a list read fails afterwards: the status line should not keep
			// naming the account the cache was written for.
			if token != "" {
				p.token, p.source = token, "keyring"
			}
			if account.Login != "" {
				p.account = account
			}
			if err != nil {
				p.err = s.githubProblem(err)
				s.invalidate()
				return
			}
			p.starredPages, p.ownedPages = starred, owned
			p.starred, p.owned = github.FlattenPages(starred), github.FlattenPages(owned)
			p.syncedAt, p.loaded, p.err = time.Now(), true, ""
			s.saveGitHubCache()
			if p.gridOpen {
				s.loadGitHubLists(force)
			}
			s.invalidate()
		})
	}()
}

func resolveGitHubToken(host string) (string, error) {
	token, err := githubauth.StoredToken("github", host)
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", errGitHubNoToken
	}
	return token, nil
}

// githubProblem turns a token or API failure into a sentence the user can act
// on.
func (s *settings) githubProblem(err error) string {
	switch {
	case errors.Is(err, errGitHubNoToken):
		return s.text("尚未配置 GitHub 令牌，请在设置里填写个人令牌。")
	case github.IsUnauthorized(err):
		return s.text("GitHub 令牌无效或已过期，请重新配置。")
	case github.IsRateLimited(err):
		return s.text("GitHub 接口调用次数已用完，请稍后再试。")
	}
	return err.Error()
}

// scanLocalRepos marks which repositories are already on disk, so the grid can
// say so instead of offering to clone them twice. It reads each project's
// origin once per session and compares only what points at github.com.
func (s *settings) scanLocalRepos() {
	if s.gh.localBusy || s.gh.localDone {
		return
	}
	var paths []string
	walkProjects(s.projectTree, func(node *projectNode) {
		if node != nil && node.Repository && !node.Missing {
			paths = append(paths, node.Path)
		}
	})
	if len(paths) == 0 {
		s.gh.localDone = true
		return
	}
	s.gh.localBusy = true
	onMain := s.repositoryDispatch()
	go func() {
		found := make(map[string]string, len(paths))
		var mu sync.Mutex
		// A handful at a time: every one is a git process, and the answer only
		// decorates cards, so it may arrive after the grid shows.
		slots := make(chan struct{}, 8)
		var wg sync.WaitGroup
		for _, path := range paths {
			path := path
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				if key := githubRepoKey(gitRemoteURL(path)); key != "" {
					mu.Lock()
					found[key] = path
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		onMain(func() {
			s.gh.local, s.gh.localBusy, s.gh.localDone = found, false, true
			s.invalidate()
		})
	}()
}

// gitRemoteURL reads a project's origin URL, or "" when it has none.
func gitRemoteURL(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", path, "remote", "get-url", "origin")
	cmd.Env = append(gitEnv(), "GIT_TERMINAL_PROMPT=0")
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// githubRepoKey reduces a remote URL to the lower-case "owner/name" GitHub uses,
// so a local project matches its repository whatever remote form it was cloned
// with. Other hosts have no key.
func githubRepoKey(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}
	if index := strings.Index(remote, "://"); index >= 0 {
		remote = remote[index+3:]
	}
	if at := strings.LastIndex(remote, "@"); at >= 0 {
		remote = remote[at+1:]
	}
	// The scp-like form separates the host with a colon: git@host:owner/repo.
	remote = strings.Replace(remote, ":", "/", 1)
	remote = strings.TrimSuffix(strings.TrimRight(remote, "/"), ".git")
	parts := strings.Split(remote, "/")
	if len(parts) < 3 {
		return ""
	}
	switch strings.ToLower(parts[0]) {
	case "github.com", "www.github.com":
	default:
		return ""
	}
	owner, name := parts[len(parts)-2], parts[len(parts)-1]
	if owner == "" || name == "" {
		return ""
	}
	return strings.ToLower(owner) + "/" + strings.ToLower(name)
}

// cloneGitHubRepo opens the existing clone flow with the repository's address
// filled in, cloning into the first listed folder unless the user picks another.
func (s *settings) cloneGitHubRepo(repo github.Repo) {
	d := addProjectDialog{open: true, stage: addProjectClone, phase: cloneURL, percent: -1, url: repo.CloneURL}
	if roots := s.roots(); len(roots) > 0 {
		d.target = roots[0]
	} else {
		d.phase = clonePick
	}
	s.addProject = d
	s.invalidate()
}

// openSettingsCategory opens the Settings dialog at a category.
func (s *settings) openSettingsCategory(id string) {
	s.view = components.SettingsState{Category: id}
	s.show()
}

// formatCount shortens a star count the way the repository lists do.
func formatCount(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1000000:
		return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1000, 'f', 1, 64), ".0") + "k"
	default:
		return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1000000, 'f', 1, 64), ".0") + "m"
	}
}

// storedGitHubToken reports whether a token is saved in the system keychain.
func storedGitHubToken() bool {
	token, err := githubauth.StoredToken("github", "github.com")
	return err == nil && strings.TrimSpace(token) != ""
}
