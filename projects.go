package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// projectNode retains only repositories and the folders leading to them.
// Paths, rather than display names, identify nodes.
type projectNode struct {
	Path       string `yaml:"path"`
	Repository bool   `yaml:"repository,omitempty"`
	Bare       bool   `yaml:"bare,omitempty"`
	Open       bool   `yaml:"open"`
	Missing    bool   `yaml:"missing,omitempty"`
	Pinned     bool   `yaml:"pinned,omitempty"`
	Removed    bool   `yaml:"removed,omitempty"`
	Group      string `yaml:"group,omitempty"`
	// Root marks a folder the sidebar lists, which stays a folder row even
	// while its scan has found no project yet.
	Root bool `yaml:"-"`
	// Icon is the path of the image the user chose for a repository.
	Icon string `yaml:"icon,omitempty"`
	// Source names the code host a repository's remote points at, so a
	// project without a chosen icon leads with that host's mark.
	Source string `yaml:"source,omitempty"`
	// Sources lists every code host the repository's remotes point at, so the
	// sidebar lists it under each platform's tab.
	Sources   []string `yaml:"sources,omitempty"`
	savedOpen bool
	Children  []*projectNode `yaml:"children,omitempty"`
}

// skippedFolders are directory names a scan never descends into. They hold
// generated or vendored files, never a project of their own, and walking them
// makes a rescan of a working folder cost seconds instead of milliseconds.
var skippedFolders = map[string]bool{
	"node_modules":  true,
	"vendor":        true,
	"dist":          true,
	"build":         true,
	"target":        true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	".next":         true,
	".nuxt":         true,
	".cache":        true,
	".idea":         true,
	".vscode":       true,
	".gradle":       true,
	".cargo":        true,
	"Pods":          true,
	".terraform":    true,
	".tox":          true,
	".mypy_cache":   true,
	".pytest_cache": true,
}

// sameDirectory reports whether two paths name the same directory, even when
// one is a symlink, a junction or an 8.3 short name of the other.
func sameDirectory(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(first, second)
}

// scanGitEnv is the environment every discovery probe runs with. A launcher or
// development shell may set Git overrides; discovery must describe each
// visited directory, not the launcher's repository.
func scanGitEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}

// probeRepository reports whether path is the top of a Git repository, and
// whether it is bare, reading only that one directory. It is what lets a path
// be added as a project on its own, without scanning a folder around it.
func probeRepository(ctx context.Context, path string) (repository, bare bool, ok bool) {
	git, err := exec.LookPath("git")
	if err != nil {
		return false, false, false
	}
	env := scanGitEnv()
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, git, "-C", path, "rev-parse", "--absolute-git-dir")
	hideConsole(cmd)
	cmd.Env = env
	if _, err := cmd.Output(); err != nil {
		return false, false, false
	}
	// A .git directory means an ordinary checkout; a bare repository has no
	// worktree of its own, so its top is the repository directory itself.
	marker := false
	if entries, err := os.ReadDir(path); err == nil {
		for _, entry := range entries {
			if entry.Name() == ".git" {
				marker = true
				break
			}
		}
	}
	arg := "--show-toplevel"
	if !marker {
		arg = "--absolute-git-dir"
	}
	cmd = exec.CommandContext(probeCtx, git, "-C", path, "rev-parse", arg)
	hideConsole(cmd)
	cmd.Env = env
	output, err := cmd.Output()
	if err != nil {
		return false, false, false
	}
	// Git may name the same directory differently, so compare the directories
	// rather than their spellings.
	if !sameDirectory(strings.TrimSuffix(string(output), "\n"), path) {
		return false, false, false
	}
	return true, !marker, true
}

func scanProjects(ctx context.Context, root string) (*projectNode, error) {
	tree, err := scanProjectDirectories(ctx, root)
	env := scanGitEnv()
	walkProjects(tree, func(node *projectNode) {
		if node.Repository {
			node.Sources, node.Source = readRepositorySources(ctx, "git", node.Path, env)
		}
	})
	return tree, err
}

func scanProjectDirectories(ctx context.Context, root string) (*projectNode, error) {
	// Keep the spelling the user chose: resolving symlinks here rewrites Windows
	// paths to 8.3 short names, which no longer match the folder list, the
	// cached tree or the paths Git reports.
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: not a directory", root)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	env := scanGitEnv()
	var firstError error
	record := func(err error) {
		if firstError == nil {
			firstError = err
		}
	}
	var visit func(string) *projectNode
	visit = func(path string) *projectNode {
		if ctx.Err() != nil {
			record(ctx.Err())
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			record(fmt.Errorf("%s: %w", path, err))
			return nil
		}
		marker, head, objects := false, false, false
		for _, entry := range entries {
			switch entry.Name() {
			case ".git":
				marker = true
			case "HEAD":
				head = true
			case "objects":
				objects = entry.IsDir()
			}
		}
		node := &projectNode{Path: path}
		if marker || (head && objects) {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			arg := "--show-toplevel"
			if !marker {
				arg = "--absolute-git-dir"
			}
			cmd := exec.CommandContext(probeCtx, git, "-C", path, "rev-parse", arg)
			hideConsole(cmd)
			cmd.Env = env
			output, err := cmd.Output()
			if err == nil {
				node.Repository = sameDirectory(strings.TrimSuffix(string(output), "\n"), path)
				node.Bare = node.Repository && !marker
			}
			if probeCtx.Err() != nil {
				record(fmt.Errorf("%s: %w", path, probeCtx.Err()))
			}
			cancel()
		}
		// A verified repository is a leaf; do not scan its working tree.
		if !node.Repository {
			for _, entry := range entries {
				if entry.Name() == ".git" || !entry.IsDir() {
					continue
				}
				// Generated trees hold no project of their own, and walking
				// them dominates the cost of rescanning a working folder.
				if skippedFolders[entry.Name()] {
					continue
				}
				if child := visit(filepath.Join(path, entry.Name())); child != nil {
					node.Children = append(node.Children, child)
				}
			}
		}
		if !node.Repository && len(node.Children) == 0 {
			return nil
		}
		return node
	}
	tree := visit(root)
	return tree, firstError
}
