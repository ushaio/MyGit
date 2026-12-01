package main

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
	"mygit/githubauth"
	"mygit/workflows"
)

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
