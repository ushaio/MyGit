package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloneDestinationAndName(t *testing.T) {
	cases := []struct {
		url  string
		name string
	}{
		{"https://github.com/owner/repo.git", "repo"},
		{"git@github.com:owner/my-repo.git", "my-repo"},
		{"https://example.com/a/b/", "b"},
		{"", "repository"},
	}
	for _, tc := range cases {
		if got := repositoryName(tc.url); got != tc.name {
			t.Errorf("repositoryName(%q) = %q, want %q", tc.url, got, tc.name)
		}
	}
	if got := parseClonePercent("Receiving objects:  42% (4/9)"); got != 42 {
		t.Errorf("parseClonePercent = %d", got)
	}
	if got := parseClonePercent("no progress"); got != -1 {
		t.Errorf("parseClonePercent(no progress) = %d", got)
	}
}

func TestCloneRepositoryLocal(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = source
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")

	target := filepath.Join(root, "clone")
	var lines []string
	done := false
	destination, err := cloneRepository(context.Background(), target, source, func(line string, percent int) {
		if line != "" {
			lines = append(lines, line)
		}
		if percent == 100 {
			done = true
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if destination != target {
		t.Fatalf("destination = %q, want %q", destination, target)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err != nil {
		t.Fatalf("clone missing .git: %v", err)
	}
	if len(lines) == 0 || !done {
		t.Fatalf("progress not streamed: %v done=%v", lines, done)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Done") {
		t.Fatalf("done line missing: %v", lines)
	}
}
