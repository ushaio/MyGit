package gitview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type commitGateHost struct {
	countingHost
	started chan struct{}
	release chan struct{}
}

func (h *commitGateHost) Run(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, []byte, error) {
	if len(args) > 0 && args[0] == "commit" {
		close(h.started)
		select {
		case <-h.release:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	return h.countingHost.Run(ctx, dir, env, stdin, args...)
}

func TestCommitPushStaysWithOriginalRepository(t *testing.T) {
	revision := func(path, ref string) string {
		t.Helper()
		value, err := (Git{}).Run(path, "rev-parse", ref)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	repo, other := testRepo(t), testRepo(t)
	remote, otherRemote := t.TempDir(), t.TempDir()
	git(t, remote, "init", "--bare", "-q")
	git(t, otherRemote, "init", "--bare", "-q")
	git(t, repo, "remote", "add", "origin", remote)
	git(t, other, "remote", "add", "origin", otherRemote)
	git(t, repo, "push", "-q", "-u", "origin", "main")
	git(t, other, "push", "-q", "-u", "origin", "main")
	otherBefore := revision(otherRemote, "refs/heads/main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("updated\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "a.txt")
	host := &commitGateHost{started: make(chan struct{}), release: make(chan struct{})}
	released := false
	defer func() {
		if !released {
			close(host.release)
		}
	}()
	wrotePush := false
	v, pump := testView(t, Options{Git: Git{Host: host}, OnWrite: func(op, path string) {
		if op == OpPush {
			wrotePush = true
			if path != repo {
				t.Errorf("pushed wrong repository %s", path)
			}
		}
	}})
	v.SetPath(repo)
	pump(func() bool { return v.CanSync() && v.tracking.Upstream != "" })
	v.messages[repo] = "commit in original repo"
	v.saveDraft()
	v.commit(true)
	select {
	case <-host.started:
	case <-time.After(10 * time.Second):
		t.Fatal("commit never started")
	}
	v.SetPath(other)
	pump(func() bool { return v.CanSync() && v.tracking.Upstream != "" })
	v.messages[other], v.amend = "keep other draft", true
	v.saveDraft()
	close(host.release)
	released = true
	pump(func() bool { return wrotePush && v.syncing[repo] == "" })
	if v.toast != nil {
		t.Fatalf("operation failed: %+v", v.toast)
	}
	if got, want := revision(remote, "refs/heads/main"), revision(repo, "HEAD"); got != want {
		t.Fatalf("original repository was not pushed: %s != %s", got, want)
	}
	if got := revision(otherRemote, "refs/heads/main"); got != otherBefore {
		t.Fatal("other remote changed")
	}
	if v.messages[other] != "keep other draft" || !v.amend {
		t.Fatal("completion changed the other repository's commit form")
	}
	if v.state.Drafts[repo] != "" || v.state.Drafts[other] != "keep other draft" {
		t.Fatalf("persisted drafts: %+v", v.state.Drafts)
	}
}

func TestRepositorySwitchClosesWriteDialogs(t *testing.T) {
	v, _ := testView(t, Options{})
	v.path = "old-repository"
	v.dialog = syncDialog{open: true, generation: 3}
	v.action.open, v.deletion.open, v.discarding.open, v.restoring.open = true, true, true, true
	v.rebase.open, v.reset.open, v.cherryPick.open, v.revert.open = true, true, true, true
	v.pushTag.open, v.stashDialog.open, v.applyStash.open = true, true, true
	v.stashRename.open, v.stashDeletion.open = true, true
	v.SetPath("")
	for name, open := range map[string]bool{
		"sync": v.dialog.open, "ref": v.action.open, "delete": v.deletion.open, "discard": v.discarding.open,
		"restore": v.restoring.open, "rebase": v.rebase.open, "reset": v.reset.open, "cherry-pick": v.cherryPick.open,
		"revert": v.revert.open, "push-tag": v.pushTag.open, "stash": v.stashDialog.open, "apply-stash": v.applyStash.open,
		"rename-stash": v.stashRename.open, "delete-stash": v.stashDeletion.open,
	} {
		if open {
			t.Errorf("%s dialog survived repository switch", name)
		}
	}
	if v.dialog.generation <= 3 {
		t.Fatal("pending dialog request can still return")
	}
}

func TestAIMessagePreservesEditsMadeWhileGenerating(t *testing.T) {
	release := make(chan struct{})
	v, pump := testView(t, Options{AICommit: func(string) (string, error) { <-release; return "generated", nil }})
	v.path = "repository"
	v.messages[v.path] = "original"
	v.generateAI()
	v.messages[v.path] = "user edit"
	close(release)
	pump(func() bool { return !v.aiBusy[v.path] })
	if v.messages[v.path] != "user edit" {
		t.Fatal("AI overwrote a newer draft")
	}
	if v.toast == nil {
		t.Fatal("user was not told why generated text was not applied")
	}
}
