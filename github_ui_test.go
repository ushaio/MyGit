package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/github"
)

// TestGitHubSectionRenders drives the GitHub platform tab through a headless
// frame with a connected account, one fetched repository in each list and the
// failure state, so a layout or state bug fails here instead of in the window.
func TestGitHubSectionRenders(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.gh = githubPanel{
		source:    "keyring",
		account:   github.Account{Login: "ushaio"},
		loaded:    true,
		localDone: true,
		local:     map[string]string{"ushaio/mygit": `D:\Projects\mygit`},
		owned: []github.Repo{{
			FullName: "ushaio/mygit", Owner: "ushaio", Name: "mygit", Private: true, Stars: 3,
			HTMLURL: "https://github.com/ushaio/mygit", CloneURL: "https://github.com/ushaio/mygit.git",
		}},
		starred: []github.Repo{{
			FullName: "yairm210/Unciv", Owner: "yairm210", Name: "Unciv",
			Description: "Open-source remake", Language: "Kotlin", Stars: 11600,
			HTMLURL: "https://github.com/yairm210/Unciv", CloneURL: "https://github.com/yairm210/Unciv.git",
		}},
	}
	if page := ui.NewTester(s.githubSection, 260, 700); page == nil {
		t.Fatal("no page")
	}

	// The filter narrows the lists, and the failure state keeps rendering.
	s.sidebarQuery = "unciv"
	if page := ui.NewTester(s.githubSection, 260, 700); page == nil {
		t.Fatal("no page for a filtered list")
	}
	s.sidebarQuery, s.gh.err = "", "GitHub token expired"
	if page := ui.NewTester(s.githubSection, 260, 700); page == nil {
		t.Fatal("no page for the error state")
	}
}

// TestGitHubTabShownWithoutProjects checks the GitHub tab appears even when no
// local project points at github.com, so the account can be browsed.
func TestGitHubTabShownWithoutProjects(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.gh.availableKnown, s.gh.available = true, true
	found := false
	for _, platform := range s.usedPlatforms() {
		found = found || platform == "github"
	}
	if !found {
		t.Fatalf("usedPlatforms() = %v, want github", s.usedPlatforms())
	}
}
