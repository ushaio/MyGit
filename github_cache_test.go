package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/github"
)

// cacheFixture is a snapshot as a previous session would have left it: one
// repository in each list, with the page validators a refresh needs.
func cacheFixture(savedAt time.Time) githubCacheFile {
	return githubCacheFile{
		Account: github.Account{Login: "octo", Name: "Octo"},
		SavedAt: savedAt,
		Starred: []github.RepoPage{{
			URL:  "https://api.github.com/user/starred?page=1",
			ETag: `"starred-1"`,
			Next: "https://api.github.com/user/starred?page=2",
			Repos: []github.Repo{{
				FullName: "yairm210/Unciv", Owner: "yairm210", Name: "Unciv",
				HTMLURL: "https://github.com/yairm210/Unciv", CloneURL: "https://github.com/yairm210/Unciv.git",
			}},
		}},
		Owned: []github.RepoPage{{
			URL:  "https://api.github.com/user/repos?page=1",
			ETag: `"owned-1"`,
			Repos: []github.Repo{{
				FullName: "octo/mygit", Owner: "octo", Name: "mygit", Private: true,
				HTMLURL: "https://github.com/octo/mygit", CloneURL: "https://github.com/octo/mygit.git",
			}},
		}},
	}
}

// settingsWithCache returns settings whose data directory already holds cache,
// the way a second launch finds it.
func settingsWithCache(t *testing.T, cache githubCacheFile) *settings {
	t.Helper()
	dir := t.TempDir()
	s := &settings{
		systemLanguage: "en",
		path:           filepath.Join(dir, "config.yaml"),
		statePath:      filepath.Join(dir, "state.yaml"),
	}
	if err := saveJSON(s.githubCachePath(), cache); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	return s
}

// TestGitHubCacheRoundTrip saves a snapshot and restores it into a fresh
// settings value, including the page validators: losing those would turn every
// refresh back into a full download.
func TestGitHubCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := &settings{path: filepath.Join(dir, "config.yaml")}
	cache := cacheFixture(time.Now().UTC().Truncate(time.Second))
	s.gh.account, s.gh.syncedAt = cache.Account, cache.SavedAt
	s.gh.starredPages, s.gh.ownedPages = cache.Starred, cache.Owned
	s.gh.starred, s.gh.owned = github.FlattenPages(cache.Starred), github.FlattenPages(cache.Owned)
	if got := s.githubCacheSnapshot(); !reflect.DeepEqual(got, cache) {
		t.Fatalf("snapshot = %+v, want %+v", got, cache)
	}
	if err := saveJSON(s.githubCachePath(), s.githubCacheSnapshot()); err != nil {
		t.Fatalf("write cache: %v", err)
	}

	restored := &settings{path: filepath.Join(dir, "config.yaml")}
	restored.restoreGitHubCache()
	if !restored.gh.loaded {
		t.Fatal("the cache restored nothing")
	}
	if restored.gh.source != githubSourceCache {
		t.Fatalf("source = %q, want %q", restored.gh.source, githubSourceCache)
	}
	if !reflect.DeepEqual(restored.gh.starredPages, cache.Starred) || !reflect.DeepEqual(restored.gh.ownedPages, cache.Owned) {
		t.Fatalf("pages = %+v / %+v, want the cached ones", restored.gh.starredPages, restored.gh.ownedPages)
	}
	if len(restored.gh.starred) != 1 || restored.gh.starred[0].FullName != "yairm210/Unciv" {
		t.Fatalf("starred = %+v, want the cached repository", restored.gh.starred)
	}
	if len(restored.gh.owned) != 1 || restored.gh.owned[0].FullName != "octo/mygit" {
		t.Fatalf("owned = %+v, want the cached repository", restored.gh.owned)
	}
	if !restored.gh.syncedAt.Equal(cache.SavedAt) {
		t.Fatalf("syncedAt = %v, want %v", restored.gh.syncedAt, cache.SavedAt)
	}
}

// TestGitHubTabOpensFromCacheWithoutRequest renders the tab against an existing
// snapshot: the lists must appear and no read may start, because entering the
// tab is what used to show a spinner every launch.
func TestGitHubTabOpensFromCacheWithoutRequest(t *testing.T) {
	s := settingsWithCache(t, cacheFixture(time.Now().Add(-3*time.Minute)))
	if page := ui.NewTester(s.githubSection, 260, 700); page == nil {
		t.Fatal("no page")
	}
	if s.gh.loading {
		t.Fatal("entering the tab started a read instead of using the cache")
	}
	if !s.gh.loaded {
		t.Fatal("the cached lists were not shown")
	}
	if len(s.gh.owned) != 1 || len(s.gh.starred) != 1 {
		t.Fatalf("owned = %d, starred = %d; want the cached lists", len(s.gh.owned), len(s.gh.starred))
	}

	// A second frame must not look at the file again.
	s.gh.account = github.Account{}
	s.restoreGitHubCache()
	if s.gh.account.Login != "" {
		t.Fatal("the cache was read twice in one session")
	}
}

// TestClearGitHubCacheForgetsEverything covers removing the token: the file, the
// lists and the timestamp all have to go, or private repositories would outlive
// the connection that could see them.
func TestClearGitHubCacheForgetsEverything(t *testing.T) {
	s := settingsWithCache(t, cacheFixture(time.Now()))
	s.restoreGitHubCache()
	s.clearGitHubCache()
	if s.gh.loaded || len(s.gh.starred) != 0 || len(s.gh.owned) != 0 {
		t.Fatalf("lists survived: loaded=%v starred=%d owned=%d", s.gh.loaded, len(s.gh.starred), len(s.gh.owned))
	}
	if !s.gh.syncedAt.IsZero() {
		t.Fatalf("syncedAt = %v, want zero", s.gh.syncedAt)
	}
	if _, err := os.Stat(s.githubCachePath()); !os.IsNotExist(err) {
		t.Fatalf("cache file still on disk: %v", err)
	}
	if s.githubCacheExists() {
		t.Fatal("githubCacheExists still reports a cache")
	}
}

// TestCorruptGitHubCacheIsIgnored keeps a truncated or hand-edited file from
// breaking the tab: it must look like no cache at all.
func TestCorruptGitHubCacheIsIgnored(t *testing.T) {
	dir := t.TempDir()
	s := &settings{path: filepath.Join(dir, "config.yaml")}
	if err := os.WriteFile(s.githubCachePath(), []byte("{not json"), 0600); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	s.restoreGitHubCache()
	if s.gh.loaded || s.gh.account.Login != "" {
		t.Fatalf("restored from a corrupt cache: %+v", s.gh.account)
	}
}

// TestGitHubSinceText pins the wording of the "last synced" hint, which is the
// only thing telling a user the lists may be old.
func TestGitHubSinceText(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN"}
	cases := []struct {
		at   time.Time
		want string
	}{
		{time.Now(), "刚刚"},
		{time.Now().Add(-5 * time.Minute), "5 分钟前"},
		{time.Now().Add(-3 * time.Hour), "3 小时前"},
		{time.Now().Add(-50 * time.Hour), "2 天前"},
	}
	for _, c := range cases {
		if got := s.githubSinceText(c.at); got != c.want {
			t.Fatalf("githubSinceText(%v) = %q, want %q", c.at, got, c.want)
		}
	}
	if got := s.githubSinceText(time.Time{}); got != "" {
		t.Fatalf("githubSinceText(zero) = %q, want empty", got)
	}
}
