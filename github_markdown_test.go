package main

import (
	"encoding/base64"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark/ast"
	"mygit/github"
	appTheme "mygit/kit/theme"
)

func readmeFixture() *settings {
	s := &settings{systemLanguage: "zh-CN"}
	s.gh.browse = &githubBrowse{
		repo: github.Repo{Owner: "ushaio", Name: "mygit", FullName: "ushaio/mygit", Description: "以 worktree 为核心的原生 Git 客户端。浏览代码、阅读文档、管理分支与工作流。", Stars: 128, Language: "Go", DefaultBranch: "main"},
		ref:  "main", branches: []string{"main", "release/desktop"}, open: map[string]bool{"docs": true},
		tree:     buildRepoTree([]github.TreeEntry{{Path: ".github/workflows/ci.yml", Type: "blob"}, {Path: "docs/guide.md", Type: "blob"}, {Path: "README.md", Type: "blob"}, {Path: "main.go", Type: "blob"}, {Path: "go.mod", Type: "blob"}}),
		readDone: true, readmePath: "README.md",
		readme: "# MyGit\n\n[![build](assets/build.svg)](https://example.com/build) ![license](assets/license.svg)\n\n一个 **worktree 优先** 的桌面 Git 客户端。通过 [使用指南](docs/guide.md) 了解操作，或跳转到 [安装](#安装)。支持 `git worktree`、*原生 UI* 和 ~~旧的 WebView~~。\n\n## 安装\n\n" + "```sh\ngit clone https://github.com/ushaio/mygit.git\ncd mygit\ngo tool mygo dev\n```\n\n" + "> 修改前先查看当前工作树。\n>\n> 切换工作树只改变读取位置。\n\n## 支持的平台\n\n| 平台 | 架构 | 状态 |\n| :--- | :---: | ---: |\n| Windows | x64 / arm64 | 可用 |\n| macOS | Apple Silicon | 可用 |\n\n## 功能\n\n- 分支与历史\n  - [x] 提交图\n  - [ ] 标签筛选\n- [x] 工作流\n  - 运行记录\n  - 步骤日志\n\n<p align=\"center\"><a href=\"https://example.com\"><img src=\"assets/build.svg\" alt=\"build\"></a> <strong>Native Git client</strong></p>\n",
	}
	s.assets = readmeAssets{sources: map[string]ui.ImageSource{}, loading: map[string]bool{}, failed: map[string]bool{}}
	for _, name := range []string{"build", "license"} {
		s.assets.sources[s.readmeImageURL("assets/"+name+".svg")] = ui.MustParseSVG([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"108\" height=\"22\"><rect width=\"108\" height=\"22\" rx=\"3\" fill=\"#4b45c6\"/><path d=\"M12 11l4 4 7-8\" fill=\"none\" stroke=\"white\" stroke-width=\"2\"/></svg>"))
	}
	return s
}

func TestMarkdownCodePreservesLinesAndCopies(t *testing.T) {
	s := readmeFixture()
	code := "printf 'hello'\n\nprintf 'world'\n"
	s.gh.browse.readme = "```sh\n" + code + "```\n"
	page := ui.NewTester(s.githubRepoPage, 960, 760)
	node := s.gh.browse.document.root.FirstChild()
	if got := mdCodeText(node, s.gh.browse.document.src); got != code {
		t.Fatalf("code changed: %q", got)
	}
	if err := page.Click("复制代码"); err != nil {
		t.Fatal(err)
	}
	if page.Clipboard() != code {
		t.Fatalf("clipboard: %q", page.Clipboard())
	}
	for _, dark := range []bool{false, true} {
		lines := highlightCode(code, "sh", dark)
		if len(lines) != 3 {
			t.Fatalf("extra code rows: %d", len(lines))
		}
	}
}

func TestMarkdownLinksAndChineseAnchors(t *testing.T) {
	s := readmeFixture()
	s.gh.browse.readmePath = "docs/README.md"
	s.gh.browse.ref = "release/desktop"
	for dest, want := range map[string]string{
		"../guide.md#usage":        "https://github.com/ushaio/mygit/blob/release%2Fdesktop/guide.md#usage",
		"/LICENSE":                 "https://github.com/ushaio/mygit/blob/release%2Fdesktop/LICENSE",
		"https://example.com?q=ok": "https://example.com?q=ok",
		"#安装":                      "#安装", "javascript:alert(1)": "", "../../outside.md": "",
	} {
		if got := s.readmeLinkURL(dest); got != want {
			t.Errorf("%s => %s, want %s", dest, got, want)
		}
	}
	s.gh.browse.readme = "[外部文档](https://example.com/docs) [跳到安装](#安装)\n\n" + strings.Repeat("正文内容\n\n", 40) + "## 安装\n\n完成。\n"
	page := ui.NewTester(s.githubRepoPage, 960, 560)
	if err := page.Click("外部文档"); err != nil {
		t.Fatal(err)
	}
	if got := page.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/docs" {
		t.Fatalf("link did not open: %v", got)
	}
	if err := page.Click("跳到安装"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	if s.gh.browse.readmeScroll.Y == 0 || s.gh.browse.anchor != "" {
		t.Fatalf("anchor not reached: %q, scroll=%f", s.gh.browse.anchor, s.gh.browse.readmeScroll.Y)
	}
}

func TestMarkdownInlineFormattingAndNestedTasks(t *testing.T) {
	s := readmeFixture()
	s.gh.browse.readme = "A &amp; B \\*literal\\* ~~removed~~ `command` :smile:\n\n- Parent\n  - [x] Child task\n- [ ] Parent task\n  - Nested note\n"
	ui.NewTester(s.githubRepoPage, 960, 760)
	doc := s.gh.browse.document
	paragraph := doc.root.FirstChild()
	ui.NewTester(func(c *ui.Context) {
		spans := s.mdSpans(c, paragraph, doc.src, mdStyle{size: 14})
		var text strings.Builder
		strike, code := false, false
		for _, span := range spans {
			text.WriteString(span.Text)
			strike = strike || span.Strikethrough
			code = code || span.Background.A > 0
		}
		if !strings.Contains(text.String(), "A & B *literal*") || !strike || !code {
			t.Fatalf("formatting: %+v", spans)
		}
		if strings.Contains(text.String(), ":smile:") || !strings.Contains(text.String(), "😄") {
			t.Fatalf("emoji: %s", text.String())
		}
	}, 400, 100)
	list := paragraph.NextSibling()
	if findTaskCheckBox(list.FirstChild()) != nil {
		t.Fatal("nested task turned the parent into a checkbox")
	}
	if findTaskCheckBox(list.FirstChild().NextSibling()) == nil {
		t.Fatal("parent task checkbox missing")
	}
	page := ui.NewTester(s.githubRepoPage, 960, 760)
	if !page.HasText("Nested note") || !page.HasText("Child task") {
		t.Fatalf("nested content lost: %v", page.Texts())
	}
}

func TestMarkdownHTMLAndImageFailure(t *testing.T) {
	s := readmeFixture()
	s.gh.browse.readme = "<p align=\"center\"><a href=\"https://example.com\">Homepage</a><br><strong>Native client</strong><img src=\"assets/build.svg\" alt=\"build badge\"></p>\n"
	page := ui.NewTester(s.githubRepoPage, 960, 760)
	if !page.HasText("Native client") || page.HasText("<p align=") {
		t.Fatalf("raw HTML leaked: %v", page.Texts())
	}
	if err := page.Click("Homepage"); err != nil {
		t.Fatal(err)
	}
	if len(page.OpenedURLs()) != 1 {
		t.Fatal("HTML link is not active")
	}
	s.gh.browse.readme = "![missing](assets/missing.png)"
	s.assets.failed[s.readmeImageURL("assets/missing.png")] = true
	page.Frame()
	if !page.HasText("图片加载失败：missing") || !page.HasText("重试") {
		t.Fatalf("missing image error: %v", page.Texts())
	}
}

func TestReadmePaneToggleAndParsingCache(t *testing.T) {
	s := readmeFixture()
	page := ui.NewTester(s.githubRepoPage, 640, 760)
	doc := s.gh.browse.document
	page.Frame()
	if doc != s.gh.browse.document {
		t.Fatal("unchanged README was reparsed")
	}
	if err := page.Click("显示或隐藏文件栏"); err != nil {
		t.Fatal(err)
	}
	if !s.gh.browse.treeHidden {
		t.Fatal("file pane did not hide")
	}
	if _, found := page.Find("调整文件栏宽度"); found {
		t.Fatal("hidden pane retained divider")
	}
	if err := page.Click("显示或隐藏文件栏"); err != nil {
		t.Fatal(err)
	}
	if _, found := page.Find("调整文件栏宽度"); !found {
		t.Fatal("file pane did not return")
	}
	var headings []string
	_ = ast.Walk(doc.root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := node.(*ast.Heading); ok && entering {
			value, _ := h.AttributeString("id")
			headings = append(headings, string(value.([]byte)))
		}
		return ast.WalkContinue, nil
	})
	if !strings.Contains(strings.Join(headings, ","), "安装") {
		t.Fatalf("Chinese heading ID lost: %v", headings)
	}
}

func TestReadmeImageURLPreservesQueryAndBranch(t *testing.T) {
	s := readmeFixture()
	s.gh.browse.readmePath = "docs/README.md"
	s.gh.browse.ref = "feature/readme"
	for dest, want := range map[string]string{
		"../assets/logo.svg?raw=1": "https://raw.githubusercontent.com/ushaio/mygit/feature%2Freadme/assets/logo.svg?raw=1",
		"//example.com/badge.svg":  "https://example.com/badge.svg",
		"file:///etc/passwd":       "", "javascript:alert(1)": "",
	} {
		if got := s.readmeImageURL(dest); got != want {
			t.Errorf("%s => %s, want %s", dest, got, want)
		}
	}
}

func TestMarkdownWideContentScrollsInsideItsPane(t *testing.T) {
	for _, tc := range []struct{ name, source, label, target string }{
		{"code", "```text\n" + strings.Repeat("long-command ", 30) + "\n```", "代码内容", strings.Repeat("long-command ", 30)},
		{"table", "| Alpha column | Beta column | Gamma column | Delta column | Epsilon column |\n| --- | --- | --- | --- | --- |\n| one | two | three | four | five |", "表格内容", "Alpha column"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := readmeFixture()
			s.gh.browse.treeHidden = true
			s.gh.browse.readme = tc.source
			page := ui.NewTester(s.githubRepoPage, 480, 700)
			bounds, found := page.Find(tc.label)
			if !found || bounds.X < 0 || bounds.X+bounds.W > 481 {
				t.Fatalf("content container overflow: %+v", bounds)
			}
			before, found := page.Find(tc.target)
			if !found {
				t.Fatalf("missing target %q", tc.target)
			}
			page.Scroll(bounds.X+bounds.W/2, bounds.Y+bounds.H/2, 200, 0)
			after, found := page.Find(tc.target)
			if !found || after.X >= before.X {
				t.Fatalf("horizontal scrolling did not move content: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestMarkdownFootnoteIsNumberedAndLinked(t *testing.T) {
	s := readmeFixture()
	s.gh.browse.readme = "正文[^note]\n\n" + strings.Repeat("段落\n\n", 30) + "[^note]: Footnote explanation\n"
	page := ui.NewTester(s.githubRepoPage, 960, 500)
	if err := page.Click("[1]"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	if s.gh.browse.readmeScroll.Y == 0 || s.gh.browse.anchor != "" {
		t.Fatal("footnote link did not scroll to its numbered note")
	}
	if !page.HasText("1.") || !page.HasText("Footnote explanation") {
		t.Fatalf("footnote content missing: %v", page.Texts())
	}
}

func TestReadmeRetryClearsErrorAndReloadsContent(t *testing.T) {
	s := readmeFixture()
	s.gh.token = "test-token"
	s.gh.browse.readErr = "temporary error"
	inbox := make(chan func(), 1)
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"name":"README.md","path":"docs/README.md","type":"file","size":10,"encoding":"base64","content":"` + base64.StdEncoding.EncodeToString([]byte("# Retried\n")) + `"}`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	s.loadGitHubReadme()
	if s.gh.browse.readErr != "" || s.gh.browse.readDone {
		t.Fatal("retry did not enter loading state")
	}
	select {
	case callback := <-inbox:
		callback()
	case <-time.After(5 * time.Second):
		t.Fatal("README response did not arrive")
	}
	page := ui.NewTester(s.githubRepoPage, 960, 760)
	if !page.HasText("Retried") || s.gh.browse.readmePath != "docs/README.md" || s.gh.browse.readErr != "" {
		t.Fatalf("retry did not render returned README: text=%v path=%q error=%q", page.Texts(), s.gh.browse.readmePath, s.gh.browse.readErr)
	}
}

func TestReadmeRenderFixtures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
		dark  bool
	}{{"light-1040", 1040, false}, {"dark-1040", 1040, true}, {"light-640", 640, false}} {
		t.Run(tc.name, func(t *testing.T) {
			s := readmeFixture()
			page := ui.NewTester(func(c *ui.Context) { c.SetTheme(appTheme.Palette(tc.dark)); s.githubRepoPage(c) }, tc.width, 900)
			page.Frame()
			if out := os.Getenv("MYGIT_README_REVIEW_OUT"); out != "" {
				if err := os.MkdirAll(out, 0755); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(out, tc.name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, page.Image())
				closeErr := file.Close()
				if err != nil {
					t.Fatal(err)
				}
				if closeErr != nil {
					t.Fatal(closeErr)
				}
			}
		})
	}
}
