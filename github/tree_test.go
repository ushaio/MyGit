package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTreeListsRecursively(t *testing.T) {
	client := contentServer(t, map[string]string{
		"/repos/o/r/git/trees/main": `{"sha":"abc","truncated":true,"tree":[
			{"path":"src","type":"tree","mode":"040000"},
			{"path":"src/main.go","type":"blob","size":120},
			{"path":"README.md","type":"blob","size":40}
		]}`,
	})
	entries, truncated, err := client.Tree(context.Background(), "o", "r", "main")
	if err != nil {
		t.Fatal(err)
	}
	if !truncated {
		t.Error("truncated = false, want true")
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want 3", entries)
	}
	if entries[1].Path != "src/main.go" || entries[1].Type != "blob" || entries[1].Size != 120 {
		t.Errorf("second entry = %+v", entries[1])
	}
}

func TestTreeDistinguishesEmptyRepositoryFromOtherFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		message string
		empty   bool
	}{
		{"empty", 409, "Git Repository is empty.", true},
		{"unavailable", 409, "Git Repository is unavailable.", false},
		{"permission", 403, "Resource not accessible by personal access token", false},
		{"not-found", 404, "Not Found", false},
		{"wrong-status", 403, "Git Repository is empty.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"message":%q}`, tc.message)
			}))
			defer server.Close()
			_, _, err := newTestClient(t, server).Tree(context.Background(), "o", "r", "")
			if err == nil {
				t.Fatal("missing API error")
			}
			if got := IsEmptyRepository(fmt.Errorf("tree: %w", err)); got != tc.empty {
				t.Fatalf("empty=%v, want %v: %v", got, tc.empty, err)
			}
		})
	}
	if IsEmptyRepository(nil) {
		t.Fatal("nil error reported empty repository")
	}
}

func TestBranchesListed(t *testing.T) {
	client := contentServer(t, map[string]string{
		"/repos/o/r/branches": `[{"name":"main"},{"name":"feat/x"}]`,
	})
	branches, err := client.Branches(context.Background(), "o", "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 2 || branches[0] != "main" || branches[1] != "feat/x" {
		t.Errorf("branches = %v", branches)
	}
}
