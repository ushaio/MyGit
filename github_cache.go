package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"mygit/github"
)

// githubCacheFile is the GitHub tab's on-disk snapshot: the account the lists
// belong to, when they were last read, and the pages they are made of. Keeping
// the pages rather than only the repositories is what makes a refresh
// incremental: each page carries the validator GitHub issued for it, so a page
// that still matches answers 304 and is reused instead of downloaded again.
type githubCacheFile struct {
	Account     github.Account    `json:"account"`
	SavedAt     time.Time         `json:"savedAt"`
	Starred     []github.RepoPage `json:"starred"`
	Owned       []github.RepoPage `json:"owned"`
	Lists       []github.UserList `json:"lists"`
	ListsLoaded bool              `json:"listsLoaded"`
}

// githubCachePath puts the cache beside config.yaml, so MYGIT_DATA_DIR moves it
// too.
func (s *settings) githubCachePath() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), "github-cache.json")
}

// restoreGitHubCache fills the tab from the last snapshot without touching the
// network. It runs at most once per session; a cache that is missing, unreadable
// or empty leaves the caller to read GitHub instead.
func (s *settings) restoreGitHubCache() {
	p := &s.gh
	if p.cacheRead {
		return
	}
	p.cacheRead = true
	cache, ok := s.readGitHubCache()
	if !ok || (cache.Account.Login == "" && len(cache.Starred) == 0 && len(cache.Owned) == 0) {
		return
	}
	p.account = cache.Account
	p.source = githubSourceCache
	p.starredPages, p.ownedPages = cache.Starred, cache.Owned
	p.starred, p.owned = github.FlattenPages(cache.Starred), github.FlattenPages(cache.Owned)
	p.syncedAt = cache.SavedAt
	p.loaded = true
	p.lists.values, p.lists.loaded = cache.Lists, cache.ListsLoaded
}

// readGitHubCache reads the snapshot. A cache never needs reporting: a corrupt
// or missing file only means the next read fetches everything.
func (s *settings) readGitHubCache() (githubCacheFile, bool) {
	path := s.githubCachePath()
	if path == "" {
		return githubCacheFile{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return githubCacheFile{}, false
	}
	var cache githubCacheFile
	if err := json.Unmarshal(data, &cache); err != nil {
		return githubCacheFile{}, false
	}
	return cache, true
}

// githubCacheSnapshot is what a save would write: the account, when the lists
// were read, and their pages with their validators.
func (s *settings) githubCacheSnapshot() githubCacheFile {
	return githubCacheFile{
		Account:     s.gh.account,
		SavedAt:     s.gh.syncedAt,
		Starred:     s.gh.starredPages,
		Owned:       s.gh.ownedPages,
		Lists:       s.gh.lists.values,
		ListsLoaded: s.gh.lists.loaded,
	}
}

// saveGitHubCache writes what the tab currently shows, off the UI thread: the
// lists can hold thousands of repositories and the window must not wait for a
// file write. The slices are replaced rather than edited, so the goroutine reads
// a stable snapshot.
func (s *settings) saveGitHubCache() {
	path := s.githubCachePath()
	if path == "" {
		return
	}
	snapshot := s.githubCacheSnapshot()
	go func() {
		// A cache that cannot be written costs one full read next time, which is
		// not worth interrupting the user over.
		_ = saveJSON(path, snapshot)
	}()
}

// clearGitHubCache forgets the snapshot and the lists it filled, for when the
// user removes the token or connects a different account.
func (s *settings) clearGitHubCache() {
	s.invalidateGitHubRequests()
	p := &s.gh
	p.starredPages, p.ownedPages = nil, nil
	p.starred, p.owned = nil, nil
	p.syncedAt = time.Time{}
	p.cacheRead, p.loaded = true, false
	p.err = ""
	if path := s.githubCachePath(); path != "" {
		_ = os.Remove(path)
	}
}

// githubCacheExists reports whether a snapshot is on disk, so the sidebar can
// offer the tab before anything has been read from GitHub.
func (s *settings) githubCacheExists() bool {
	path := s.githubCachePath()
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// githubSinceText says how long ago the lists were read, in the coarse wording a
// status line needs.
func (s *settings) githubSinceText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	switch age := time.Since(t); {
	case age < time.Minute:
		return s.text("刚刚")
	case age < time.Hour:
		return fmt.Sprintf(s.text("%d 分钟前"), int(age.Minutes()))
	case age < 24*time.Hour:
		return fmt.Sprintf(s.text("%d 小时前"), int(age.Hours()))
	default:
		return fmt.Sprintf(s.text("%d 天前"), int(age.Hours()/24))
	}
}
