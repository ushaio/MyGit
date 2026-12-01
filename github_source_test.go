package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"mygit/github"
	appTheme "mygit/kit/theme"
)

func TestGitHubSourceRecognizesFileFormats(t *testing.T) {
	for _, tc := range []struct{ file, text, language string }{
		{"main.go", "package main\nfunc main() {}\n", "Go"},
		{"wxt.config.ts", "export default { enabled: true }\n", "TypeScript"},
		{"app.tsx", "export const App = () => <div>Hello</div>\n", "TypeScript"},
		{"app.js", "const count = 42;\n", "JavaScript"},
		{"package.json", "{\"name\":\"mygit\",\"private\":true}\n", "JSON"},
		{"workflow.yaml", "name: Build\njobs:\n  test: true\n", "YAML"},
		{"pyproject.toml", "[project]\nname = \"mygit\"\n", "TOML"},
		{"main.py", "def main():\n    print('hello')\n", "Python"},
		{"main.rs", "fn main() { println!(\"hi\"); }\n", "Rust"},
		{"index.html", "<div class=\"app\">Hello</div>\n", "HTML"},
		{"style.css", ".app { color: red; }\n", "CSS"},
		{"icon.svg", "<svg width=\"10\"></svg>\n", "XML"},
		{"query.sql", "SELECT name FROM repos;\n", "SQL"},
		{"Dockerfile", "FROM golang:alpine\nRUN go build\n", "Dockerfile"},
		{"Makefile", "build:\n\tgo build\n", "Makefile"},
		{"README.md", "# Heading\n**bold**\n", "Markdown"},
		{"docs/guide.mdown", "# Heading\n", "Markdown"},
		{"scripts/run", "#!/usr/bin/env python3\nprint('hi')\n", "Python"},
		{"notes.txt", "plain text\n", ""},
	} {
		t.Run(tc.file, func(t *testing.T) {
			source := newGitHubSource(githubViewedFile{path: tc.file, content: []byte(tc.text)})
			language := source.state.Buffer.Language()
			if tc.language == "" {
				if language != nil {
					t.Fatalf("plain text classified as %s", language.Name)
				}
				return
			}
			if language == nil || language.Name != tc.language {
				t.Fatalf("language: %+v, want %s", language, tc.language)
			}
			state := uint64(0)
			highlighted := false
			for _, line := range strings.Split(tc.text, "\n") {
				tokens, next := language.Tokenizer.Tokenize(line, state, nil)
				state = next
				for _, token := range tokens {
					highlighted = highlighted || token.Kind != editor.TokenText
				}
			}
			if !highlighted {
				t.Fatal("recognized language returned no syntax tokens")
			}
		})
	}
}

func TestGitHubSourceRendersSyntaxInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			s := readmeFixture()
			s.gh.browse.filePath = "sample.ts"
			s.gh.browse.file = &github.File{Content: []byte("export const greeting: string = \"Hello\";\n// A comment\n")}
			theme := appTheme.Palette(dark)
			page := ui.NewTester(func(c *ui.Context) { c.SetTheme(theme); s.githubPreview(c) }, 760, 400)
			bounds, ok := page.Find(s.text("文件源代码"))
			if !ok {
				t.Fatal("missing code view")
			}
			keyword := editor.DefaultTheme(theme).Tokens[editor.TokenKeyword].Color
			pixels := 0
			shot := page.Image()
			for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
				for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
					pixel := shot.RGBAAt(x, y)
					if absInt(int(pixel.R)-int(keyword.R)) < 12 && absInt(int(pixel.G)-int(keyword.G)) < 12 && absInt(int(pixel.B)-int(keyword.B)) < 12 {
						pixels++
					}
				}
			}
			if pixels < 8 {
				t.Fatalf("no visible keyword coloring in dark=%v: %d pixels", dark, pixels)
			}
			if !page.HasText("TypeScript") || !s.gh.browse.sourceView.state.ReadOnly {
				t.Fatal("missing language or readonly mode")
			}
		})
	}
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func TestGitHubSourceSelectionFindAndWrap(t *testing.T) {
	s := readmeFixture()
	b := s.gh.browse
	content := "const first = '中文';\r\nconst second = 2;\r\n"
	b.filePath = "index.ts"
	b.file = &github.File{Content: []byte(content)}
	page := ui.NewTester(s.githubPreview, 640, 420)
	view := b.sourceView
	if err := page.Click("文件源代码"); err != nil {
		t.Fatal(err)
	}
	view.state.Select(0, len("const first = '中文';\nconst"))
	page.Frame()
	page.Command("copy")
	if got := strings.ReplaceAll(page.Clipboard(), "\r\n", "\n"); got != "const first = '中文';\nconst" {
		t.Fatalf("cross-line copy: %q", page.Clipboard())
	}
	page.Type("overwrite")
	page.Key(0, ui.KeyBackspace)
	var saved bytes.Buffer
	view.state.Buffer.WriteTo(&saved)
	if saved.String() != content {
		t.Fatalf("read-only buffer changed: %q", saved.String())
	}
	if err := page.Click("自动换行"); err != nil {
		t.Fatal(err)
	}
	if !view.state.SoftWrap {
		t.Fatal("wrap did not toggle")
	}
	if err := page.Click("查找代码"); err != nil {
		t.Fatal(err)
	}
	view.state.Find("const")
	page.Frame()
	if matches, _ := view.state.FindMatches(); matches != 2 {
		t.Fatalf("find matches: %d", matches)
	}
	page.Frame()
	if b.sourceView != view {
		t.Fatal("code buffer recreated every frame")
	}
	if err := page.Click("复制文件内容"); err != nil {
		t.Fatal(err)
	}
	if page.Clipboard() != content {
		t.Fatal("toolbar copy lost original line endings")
	}
}

func TestGitHubSourceResetsForFileAndRetainsAcrossMarkdownTabs(t *testing.T) {
	s := readmeFixture()
	page := ui.NewTester(s.githubPreview, 640, 500)
	if err := page.Click("源代码"); err != nil {
		t.Fatal(err)
	}
	first := s.gh.browse.sourceView
	first.state.SoftWrap = true
	if err := page.Click("预览"); err != nil {
		t.Fatal(err)
	}
	if err := page.Click("源代码"); err != nil {
		t.Fatal(err)
	}
	if first != s.gh.browse.sourceView || !first.state.SoftWrap {
		t.Fatal("tab switch lost code state")
	}
	b := s.gh.browse
	b.filePath = "another.json"
	b.file = &github.File{Content: []byte("{\"enabled\": true}")}
	page.Frame()
	if b.sourceView == first || b.sourceView.state.Buffer.Language().Name != "JSON" {
		t.Fatal("file switch retained old syntax")
	}
	second := b.sourceView
	b.file.Content = []byte("{\"updated\": false}")
	page.Frame()
	if second == b.sourceView || !strings.Contains(b.sourceView.state.Buffer.String(), "updated") {
		t.Fatal("new file contents were not reflected")
	}
}

func TestGitHubSourceVisualFixtures(t *testing.T) {
	out := os.Getenv("MYGIT_SOURCE_REVIEW_OUT")
	if out == "" {
		t.Skip("visual review not requested")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, file, code string
		dark             bool
		width            int
	}{
		{"typescript-light", "wxt.config.ts", "import { defineConfig } from 'wxt';\n\n// Build a browser extension\nexport default defineConfig({\n  modules: ['@wxt-dev/module-react'],\n  manifest: {\n    name: 'My Extension',\n    permissions: ['storage'],\n    version: '1.0.0',\n  },\n});\n", false, 960},
		{"json-dark", "package.json", "{\n  \"name\": \"mygit\",\n  \"private\": true,\n  \"version\": \"1.0.0\",\n  \"scripts\": {\n    \"build\": \"go tool mygo build\",\n    \"test\": \"go test ./...\"\n  }\n}\n", true, 640},
		{"yaml-narrow", ".github/workflows/ci.yml", "name: CI\non: [push, pull_request]\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@v4\n      - name: Test\n        run: go test ./...\n", false, 360},
		{"markdown-dark", "README.md", "# MyGit\n\nA **native** Git client with `worktree` support.\n\n- Read commits\n- Browse [GitHub](https://github.com)\n\n```sh\ngo test ./...\n```\n", true, 760},
	} {
		s := readmeFixture()
		b := s.gh.browse
		b.filePath = tc.file
		b.file = &github.File{Content: []byte(tc.code)}
		page := ui.NewTester(func(c *ui.Context) { c.SetTheme(appTheme.Palette(tc.dark)); s.githubPreview(c) }, tc.width, 560)
		page.SetPreferences(ui.Preferences{ReduceMotion: true})
		if markdownFile(tc.file) {
			if err := page.Click("源代码"); err != nil {
				t.Fatal(err)
			}
		}
		page.Frame()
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
}
