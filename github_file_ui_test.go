package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/zalando/go-keyring"
	"mygit/github"
	"mygit/githubauth"
)

func TestGitHubMarkdownToolbarCopiesAndSwitchesViews(t *testing.T) {
	for _, readme := range []bool{true, false} {
		t.Run(map[bool]string{true: "readme", false: "markdown-file"}[readme], func(t *testing.T) {
			s := readmeFixture()
			b := s.gh.browse
			content := "# Guide\r\n\r\n**Bold** and `code`.\r\n"
			filePath := "docs/a b#c.md"
			b.ref = "feature/docs"
			if readme {
				b.readme, b.readmePath = content, filePath
			} else {
				b.filePath = filePath
				b.file = &github.File{Path: filePath, Content: []byte(content)}
			}
			page := ui.NewTester(s.githubPreview, 640, 600)
			if !page.HasText("Guide") || !page.HasText("预览") || !page.HasText("源代码") {
				t.Fatalf("Markdown preview missing: %v", page.Texts())
			}
			if err := page.Click("复制文件内容"); err != nil {
				t.Fatal(err)
			}
			if page.Clipboard() != content {
				t.Fatalf("copy changed bytes: %q", page.Clipboard())
			}
			if err := page.Click("复制文件链接"); err != nil {
				t.Fatal(err)
			}
			if page.Clipboard() != "https://github.com/ushaio/mygit/blob/feature%2Fdocs/docs/a%20b%23c.md" {
				t.Fatalf("link: %s", page.Clipboard())
			}
			if err := page.Click("源代码"); err != nil {
				t.Fatal(err)
			}
			if b.fileMode != 1 || !page.HasText("文件源代码") {
				t.Fatal("source tab did not open")
			}
			if err := page.Click("文件源代码"); err != nil {
				t.Fatal(err)
			}
			page.Type("must not edit")
			if err := page.Click("复制文件内容"); err != nil {
				t.Fatal(err)
			}
			if page.Clipboard() != content {
				t.Fatal("source view was editable")
			}
			if err := page.Click("预览"); err != nil {
				t.Fatal(err)
			}
			if !page.HasText("Guide") || b.fileMode != 0 {
				t.Fatal("preview did not return")
			}
			if got := s.readmeLinkURL("image.png"); got != "https://github.com/ushaio/mygit/blob/feature%2Fdocs/docs/image.png" {
				t.Fatalf("wrong Markdown base: %s", got)
			}
		})
	}
}

func TestGitHubFileToolbarStatesAndNarrowLayout(t *testing.T) {
	s := readmeFixture()
	b := s.gh.browse
	b.filePath = "long/path/to/example.txt"
	b.file = &github.File{Path: b.filePath, Content: []byte("plain text")}
	page := ui.NewTester(s.githubPreview, 290, 560)
	if page.HasText("预览") || !page.HasText("文件源代码") {
		t.Fatal("ordinary file should only show source")
	}
	for _, label := range []string{"复制文件内容", "复制文件链接", "下载文件", "关闭文件"} {
		bounds, found := page.Find(label)
		if !found || bounds.X < 0 || bounds.X+bounds.W > 291 {
			t.Fatalf("toolbar action clipped: %s %+v", label, bounds)
		}
	}
	b.fileMode = 1
	b.filePath = "new.md"
	b.file = &github.File{Path: "new.md", Content: []byte("# New file\n")}
	page.Frame()
	if b.fileMode != 0 || !page.HasText("New file") {
		t.Fatal("changing file did not reset preview")
	}
	b.file.Content = []byte{0, 1, 2}
	page.Frame()
	page.SetClipboard("keep")
	if err := page.Click("复制文件内容"); err != nil {
		t.Fatal(err)
	}
	if page.Clipboard() != "keep" || !page.HasText("这是二进制文件，无法预览。") {
		t.Fatal("binary file allowed text copy")
	}
	b.fileBusy = true
	page.Frame()
	if err := page.Click("复制文件链接"); err != nil {
		t.Fatal(err)
	}
	if page.Clipboard() != "keep" {
		t.Fatal("loading file exposed stale link")
	}
}

func TestGitHubDownloadKeepsClickedFileWhenNavigationChanges(t *testing.T) {
	s := readmeFixture()
	b := s.gh.browse
	b.filePath = "nested/file.bin"
	b.file = &github.File{Path: b.filePath, Content: []byte{0, 1, 2, 255}}
	destination := filepath.Join(t.TempDir(), "saved.bin")
	started := make(chan mygo.SaveDialogOptions, 1)
	release := make(chan struct{})
	inbox := make(chan func(), 1)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	s.githubSaveDialog = func(options mygo.SaveDialogOptions) (string, error) {
		started <- options
		<-release
		return destination, nil
	}
	s.downloadGitHubFile(b.viewedFile())
	select {
	case options := <-started:
		if options.DefaultPath != "file.bin" {
			t.Fatalf("filename: %s", options.DefaultPath)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("save dialog not opened")
	}
	s.gh.browse = &githubBrowse{repo: github.Repo{Owner: "other", Name: "repo"}, downloading: true}
	close(release)
	select {
	case fn := <-inbox:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("download did not finish")
	}
	data, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(data, []byte{0, 1, 2, 255}) {
		t.Fatalf("saved contents: %v %v", data, err)
	}
	if b.downloading || !s.gh.browse.downloading {
		t.Fatal("download completion changed another repository's state")
	}
	if s.toast == nil || s.toast.Title != "文件已保存" {
		t.Fatal("missing download confirmation")
	}
}

func TestGitHubDownloadCancellationAndSaveError(t *testing.T) {
	for _, tc := range []struct {
		name, destination string
		err               error
		failed            bool
	}{{name: "cancel"}, {name: "dialog-error", err: errors.New("dialog failed"), failed: true}, {name: "write-error", destination: filepath.Join(t.TempDir(), "missing", "file"), failed: true}} {
		t.Run(tc.name, func(t *testing.T) {
			s := readmeFixture()
			inbox := make(chan func(), 1)
			s.repo.dispatch = func(fn func()) { inbox <- fn }
			s.githubSaveDialog = func(mygo.SaveDialogOptions) (string, error) { return tc.destination, tc.err }
			s.downloadGitHubFile(s.gh.browse.viewedFile())
			select {
			case fn := <-inbox:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("download did not finish")
			}
			if s.gh.browse.downloading || (s.toast != nil) != tc.failed {
				t.Fatalf("download outcome: %+v", s.toast)
			}
			if tc.failed && s.toast.Title != "下载失败" {
				t.Fatalf("error not reported: %+v", s.toast)
			}
		})
	}
}

func TestGitHubDownloadUsesRawAPIForUnloadedContents(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	if err := githubauth.SaveToken("github", "github.com", "download-token"); err != nil {
		t.Fatal(err)
	}
	data := []byte{0, 3, 5, 255}
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Accept") != "application/vnd.github.raw+json" || r.Header.Get("Authorization") != "Bearer download-token" || r.URL.Query().Get("ref") != "feature/download" {
			t.Errorf("wrong download request: %s %v", r.URL, r.Header)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	s := readmeFixture()
	b := s.gh.browse
	b.ref = "feature/download"
	b.filePath = "large.bin"
	b.file = &github.File{Path: "large.bin", Size: 2 << 20}
	inbox := make(chan func(), 1)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	destination := filepath.Join(t.TempDir(), "large.bin")
	s.githubSaveDialog = func(mygo.SaveDialogOptions) (string, error) { return destination, nil }
	s.downloadGitHubFile(b.viewedFile())
	select {
	case fn := <-inbox:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("raw download did not finish")
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(data, got) {
		t.Fatalf("raw download changed contents: %v %v", got, err)
	}
}
