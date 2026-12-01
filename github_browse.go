package main

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/kit/sidebar"
)

// repoNode is one entry of the file tree shown in the repository page. The tree
// is built once from the API's recursive listing and expanded in place, the way
// GitHub's file browser works.
type repoNode struct {
	name     string
	path     string
	dir      bool
	children []*repoNode
}

// githubBrowse is the read-only repository page: a file tree on the left and the
// README or a file's text on the right, read from the GitHub REST API.
type githubBrowse struct {
	repo github.Repo
	ref  string // the branch read

	tree      []*repoNode
	open      map[string]bool
	truncated bool
	treeBusy  bool
	treeErr   string
	empty     bool

	branches   []string
	branchBusy bool
	branchErr  string

	file     *github.File
	filePath string
	fileErr  string
	fileBusy bool

	readme            string
	readmePath        string
	readDone          bool
	readErr           string
	readmeSize        int
	readmeUnavailable bool
	fileMode          int
	fileViewKey       string
	sourceView        *githubSourceView
	downloading       bool
	document          *markdownDocument
	readmeWidth       float32
	readmeScroll      ui.ScrollState
	anchor            string
	treeWidth         float32
	treeHidden        bool

	treeSeq uint64
	fileSeq uint64
	readSeq uint64
}

// openGitHubRepo shows a fetched repository in the content area. Nothing is
// cloned: reading it is the point of the view.
func (s *settings) openGitHubRepo(repo github.Repo) {
	s.gh.browse = &githubBrowse{
		repo:     repo,
		ref:      repo.DefaultBranch,
		open:     map[string]bool{},
		treeBusy: true,
	}
	b := s.gh.browse
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		token, err := resolveGitHubToken("github.com")
		onMain(func() {
			if s.gh.browse != b {
				return
			}
			if err != nil {
				b.treeBusy = false
				b.treeErr = s.githubProblem(err)
				s.invalidate()
				return
			}
			s.gh.token = token
			s.loadGitHubTree()
			s.loadGitHubBranches()
			s.loadGitHubReadme()
		})
	}()
}

// closeGitHubRepo returns to the grid or the previous local project.
func (s *settings) closeGitHubRepo() {
	s.gh.browse = nil
	if !s.gh.gridOpen {
		s.restoreProjectSelection(s.repositoryDispatch())
	}
	s.invalidate()
}

// setGitHubRef switches the branch the page reads: the tree, the README and
// any open file are read again from it.
func (s *settings) setGitHubRef(ref string) {
	b := s.gh.browse
	if b == nil || ref == "" || ref == b.ref {
		return
	}
	b.ref = ref
	b.tree, b.truncated, b.treeErr = nil, false, ""
	b.open = map[string]bool{}
	b.file, b.filePath, b.fileErr = nil, "", ""
	b.fileSeq++
	b.fileBusy = false
	b.readme, b.readDone, b.readErr = "", false, ""
	b.readmePath, b.readmeSize, b.readmeUnavailable = "", 0, false
	b.document = nil
	b.readmeScroll = ui.ScrollState{}
	b.anchor = ""
	s.invalidate()
	s.loadGitHubTree()
	s.loadGitHubReadme()
}

// loadGitHubTree reads the whole tree of the current branch in one request.
func (s *settings) loadGitHubTree() {
	b := s.gh.browse
	if b == nil {
		return
	}
	if s.gh.token == "" {
		b.treeErr = s.text("尚未配置 GitHub 令牌，请在设置里填写个人令牌。")
		s.invalidate()
		return
	}
	b.treeSeq++
	seq := b.treeSeq
	b.treeBusy, b.treeErr = true, ""
	repo, ref, token := b.repo, b.ref, s.gh.token
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		entries, truncated, err := github.NewClient(token).Tree(ctx, repo.Owner, repo.Name, ref)
		onMain(func() {
			if s.gh.browse != b || b.treeSeq != seq {
				return
			}
			b.treeBusy = false
			b.empty = github.IsEmptyRepository(err)
			if b.empty {
				b.tree, b.truncated = nil, false
			} else if err != nil {
				b.treeErr = s.githubProblem(err)
			} else {
				b.tree, b.truncated = buildRepoTree(entries), truncated
			}
			s.invalidate()
		})
	}()
}

// loadGitHubBranches fills the branch picker once per page.
func (s *settings) loadGitHubBranches() {
	b := s.gh.browse
	if b == nil || s.gh.token == "" || len(b.branches) > 0 || b.branchBusy {
		return
	}
	b.branchBusy = true
	repo, token := b.repo, s.gh.token
	onMain := s.repositoryDispatch()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		branches, err := github.NewClient(token).Branches(ctx, repo.Owner, repo.Name)
		onMain(func() {
			if s.gh.browse != b {
				return
			}
			b.branchBusy = false
			if err != nil {
				b.branchErr = s.githubProblem(err)
			} else {
				b.branches = branches
			}
			s.invalidate()
		})
	}()
}

// loadGitHubReadme reads the README of the current branch.
func (s *settings) loadGitHubReadme() {
	b := s.gh.browse
	if b == nil || s.gh.token == "" {
		return
	}
	b.readSeq++
	seq := b.readSeq
	b.readDone, b.readErr = false, ""
	s.invalidate()
	repo, ref, token := b.repo, b.ref, s.gh.token
	onMain := s.repositoryDispatch()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		file, err := github.NewClient(token).Readme(ctx, repo.Owner, repo.Name, ref)
		onMain(func() {
			if s.gh.browse != b || b.readSeq != seq {
				return
			}
			b.readDone = true
			if err != nil {
				if !github.IsNotFound(err) {
					b.readErr = s.githubProblem(err)
				} else {
					b.readme, b.readmePath = "", ""
					b.readmeSize, b.readmeUnavailable = 0, false
				}
			} else {
				b.readme = string(file.Content)
				b.readmePath = file.Path
				b.readmeSize, b.readmeUnavailable = file.Size, file.Content == nil
			}
			s.invalidate()
		})
	}()
}

// openGitHubFile reads one file into the right pane.
func (s *settings) openGitHubFile(path string) {
	b := s.gh.browse
	if b == nil || s.gh.token == "" {
		return
	}
	b.fileSeq++
	seq := b.fileSeq
	b.filePath, b.fileBusy, b.fileErr, b.file = path, true, "", nil
	repo, ref, token := b.repo, b.ref, s.gh.token
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		file, err := github.NewClient(token).File(ctx, repo.Owner, repo.Name, path, ref)
		onMain(func() {
			if s.gh.browse != b || b.fileSeq != seq {
				return
			}
			b.fileBusy = false
			if err != nil {
				b.fileErr = s.githubProblem(err)
			} else {
				b.file = &file
			}
			s.invalidate()
		})
	}()
}

// githubRepoTitle names the browsed repository in the title bar.
func (s *settings) githubRepoTitle(c *ui.Context) {
	b := s.gh.browse
	t := c.Theme()
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		components.Text(c, b.repo.Name).Bold().SingleLine().Shrink(1).MinWidth(0)
		components.Text(c, b.repo.Owner).FontSize(12).TextColor(t.TextMuted).SingleLine()
	})
}

// githubRepoPage is the repository view: the header with its actions, the file
// tree on the left and the README or file on the right.
func (s *settings) githubRepoPage(c *ui.Context) {
	b := s.gh.browse
	t := c.Theme()
	ui.Column(c).Fill().Padding(sidebar.HeaderHeight(c), 0, 0, 0).Children(func() {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		s.githubRepoHeader(c)
		if s.gh.browse != b {
			return
		}
		if b.empty {
			s.githubEmptyRepository(c)
			return
		}
		if b.treeErr != "" {
			s.githubRepoError(c)
			return
		}
		if b.treeHidden {
			s.githubPreview(c)
			return
		}
		if b.treeWidth == 0 {
			b.treeWidth = t.Space(60)
		}
		components.Split(c, &b.treeWidth, func() { s.githubTreeColumn(c) }, func() { s.githubPreview(c) },
			components.SplitOptions{FirstMin: t.Space(40), SecondMin: t.Space(70), Default: t.Space(60)}).
			Label(s.text("调整文件栏宽度")).Fill().MinWidth(0).MinHeight(0)
	})
}

func (s *settings) githubEmptyRepository(c *ui.Context) {
	b, t := s.gh.browse, c.Theme()
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Padding(t.Space(6)).Gap(t.Space(3)).Children(func() {
		components.Icon(c, lucide.FolderGit2()).Size(32, 32).TextColor(t.TextMuted)
		components.Text(c, s.text("这个仓库还没有提交")).FontSize(16).Bold()
		components.Text(c, s.text("首次推送提交后，这里会显示文件和 README。")).FontSize(13).TextColor(t.TextMuted).Wrap().TextAlign(ui.Center).FillWidth()
		if components.Button(c, s.text("刷新"), components.ButtonSecondary).Clicked() {
			s.openGitHubRepo(b.repo)
		}
	})
}

// githubRepoHeader is the repository's name, facts and actions.
func (s *settings) githubRepoHeader(c *ui.Context) {
	b := s.gh.browse
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).Padding(t.Space(2), t.Space(3)).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		back := s.text("返回项目")
		if s.gh.gridOpen {
			back = s.text("返回仓库宫格")
		}
		if components.IconButton(c, lucide.ArrowLeft(), back, components.IconButtonCompact).Clicked() {
			s.closeGitHubRepo()
			return
		}
		if components.IconButton(c, lucide.FolderOpen(), s.text("显示或隐藏文件栏"), components.IconButtonCompact).Clicked() {
			b.treeHidden = !b.treeHidden
		}
		components.Text(c, b.repo.FullName).FontSize(15).Bold().SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if b.repo.Private {
			components.Icon(c, lucide.Lock()).Size(t.Space(3), t.Space(3)).Shrink(0).TextColor(t.TextMuted)
		}
		s.githubCollectionMenuButton(c, b.repo)
		if components.Button(c, s.text("在 GitHub 打开"), components.ButtonSecondary).Shrink(0).Clicked() {
			c.OpenURL(b.repo.HTMLURL)
		}
		if components.Button(c, s.text("克隆"), components.ButtonPrimary).Shrink(0).Clicked() {
			s.cloneGitHubRepo(b.repo)
		}
	})
	if b.repo.Description != "" || b.repo.Stars > 0 || b.repo.Language != "" {
		ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(3)).Padding(0, t.Space(3), t.Space(2), t.Space(3)).Children(func() {
			components.Text(c, b.repo.Description).FontSize(12).Wrap().MaxLines(2).Ellipsis("…").Grow(1).MinWidth(0).TextColor(t.TextMuted)
			if b.repo.Language != "" {
				components.Text(c, b.repo.Language).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			}
			if b.repo.Stars > 0 {
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1)).Shrink(0).Children(func() {
					components.Icon(c, lucide.Star()).Size(12, 12).TextColor(t.TextMuted)
					components.Text(c, formatCount(b.repo.Stars)).FontSize(11).TextColor(t.TextMuted)
				})
			}
		})
	}
}

// githubTreeColumn is the left column: the branch picker, the file and folder
// counts, and the expandable tree.
func (s *settings) githubTreeColumn(c *ui.Context) {
	b := s.gh.browse
	t := c.Theme()
	files, dirs := countTree(b.tree)
	ui.Column(c).Fill().MinWidth(0).Background(t.Surface).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(2)).Padding(t.Space(3)).Children(func() {
			s.githubBranchPicker(c)
			components.Text(c, fmt.Sprintf(s.text("%d 个文件 · %d 个文件夹"), files, dirs)).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…").FillWidth()
			readme := ui.ButtonBase(c).FillWidth().Padding(t.Space(2)).Radius(t.Radius).Label(s.text("查看 README"))
			if b.filePath == "" {
				readme.Background(t.Accent.Alpha(.12))
			} else if readme.Hovered() {
				readme.Background(t.SurfaceHover)
			}
			readme.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					components.Icon(c, lucide.BookOpen()).Size(14, 14).TextColor(t.Accent)
					components.Text(c, "README").FontSize(12).TextColor(t.Accent)
				})
			})
			if readme.Clicked() {
				b.filePath = ""
				b.file = nil
				b.fileErr = ""
			}
		})
		if b.truncated {
			components.Text(c, s.text("仓库过大，文件树不完整。")).FontSize(10).TextColor(t.TextMuted).
				Padding(0, t.Space(2), t.Space(1), t.Space(2))
		}
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(1).Padding(t.Space(1), t.Space(1)).Children(func() {
				if b.treeBusy && len(b.tree) == 0 {
					components.Text(c, s.text("正在读取仓库…")).FontSize(11).TextColor(t.TextMuted)
					return
				}
				if len(b.tree) == 0 {
					components.Text(c, s.text("这个分支没有文件")).FontSize(11).TextColor(t.TextMuted)
					return
				}
				s.githubTreeRows(c, b.tree, 0)
			})
		})
	})
}

// githubBranchPicker is the branch drop-down in the tree's header.
func (s *settings) githubBranchPicker(c *ui.Context) {
	b := s.gh.browse
	t := c.Theme()
	ref := b.ref
	sel := components.Select(c, &ref)
	sel.Trigger.FillWidth().MinWidth(0).Shrink(0).Children(func() {
		components.Icon(c, lucide.GitBranch()).Size(t.Space(3), t.Space(3)).Shrink(0).TextColor(t.TextMuted)
		components.Text(c, b.ref).FontSize(11).SingleLine().Ellipsis("…")
	})
	sel.Popup(func(panel ui.Element) {
		if b.branchBusy {
			components.Text(c, s.text("正在读取分支…")).FontSize(11).TextColor(t.TextMuted)
			return
		}
		if b.branchErr != "" {
			components.Text(c, b.branchErr).FontSize(11).Wrap().TextColor(t.Danger)
			return
		}
		for _, name := range b.branches {
			item := sel.Item(name)
			item.Children(func() { components.Text(c, name).FontSize(12).SingleLine().Ellipsis("…") })
		}
	})
	if sel.Trigger.Changed() && ref != b.ref {
		s.setGitHubRef(ref)
	}
}

// githubTreeRows renders one level of the tree and, recursively, whatever the
// user expanded.
func (s *settings) githubTreeRows(c *ui.Context, nodes []*repoNode, depth int) {
	b := s.gh.browse
	t := c.Theme()
	for _, node := range nodes {
		node := node
		row := ui.ButtonBase(c).Key("tree:"+node.path).Row().Label(node.name).
			FillWidth().Shrink(0).Height(t.Space(7)).
			Padding(0, t.Space(1.5), 0, t.Space(1)+t.Space(2.5)*float32(depth)).
			AlignItems(ui.Center).Gap(t.Space(1)).Radius(t.Radius).Cursor(ui.CursorPointer)
		switch {
		case !node.dir && b.filePath == node.path:
			row.Background(t.Accent.Alpha(.12))
		case row.Hovered():
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			if node.dir {
				icon := lucide.ChevronRight()
				if b.open[node.path] {
					icon = lucide.ChevronDown()
				}
				components.Icon(c, icon).Size(t.Space(3), t.Space(3)).Shrink(0).TextColor(t.TextMuted)
				components.Icon(c, lucide.Folder()).Size(t.Space(3.5), t.Space(3.5)).Shrink(0).TextColor(t.TextMuted)
			} else {
				ui.Box(c).Width(t.Space(3)).Shrink(0)
				components.Icon(c, lucide.FileText()).Size(t.Space(3.5), t.Space(3.5)).Shrink(0).TextColor(t.TextMuted)
			}
			components.Text(c, node.name).FontSize(12).Grow(1).SingleLine().Ellipsis("…")
		})
		if row.Clicked() {
			if node.dir {
				b.open[node.path] = !b.open[node.path]
				c.Invalidate()
			} else {
				if node.path == b.readmePath {
					b.filePath = ""
					b.file = nil
					b.fileErr = ""
				} else {
					s.openGitHubFile(node.path)
				}
			}
		}
		if node.dir && b.open[node.path] {
			s.githubTreeRows(c, node.children, depth+1)
		}
	}
}

// githubRepoError explains why the repository could not be read.
func (s *settings) githubRepoError(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).
		Gap(t.Space(2)).Padding(t.Space(4)).Children(func() {
		components.Text(c, s.gh.browse.treeErr).FontSize(12).Wrap().TextColor(t.Danger).TextAlign(ui.Center)
		ui.Row(c).Gap(t.Space(2)).Children(func() {
			if components.Button(c, s.text("重试"), components.ButtonPrimary).Clicked() {
				s.loadGitHubTree()
			}
			if components.Button(c, s.text("GitHub 设置"), components.ButtonSecondary).Clicked() {
				s.openSettingsCategory("github")
			}
		})
	})
}

// githubRepoMessage centers a quiet state.
func (s *settings) githubRepoMessage(c *ui.Context, message string) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		components.Spinner(c, components.SpinnerRing).Label(message).Size(t.Space(6), t.Space(6)).TextColor(t.TextMuted)
		components.Text(c, message).TextColor(t.TextMuted)
	})
}

// buildRepoTree turns the flat recursive listing into a hierarchy of folders and
// files, sorted with folders first and names case-insensitively.
func buildRepoTree(entries []github.TreeEntry) []*repoNode {
	root := &repoNode{dir: true}
	folders := map[string]*repoNode{"": root}
	var ensure func(path string) *repoNode
	ensure = func(path string) *repoNode {
		if node, ok := folders[path]; ok {
			return node
		}
		parentPath, name := "", path
		if index := strings.LastIndex(path, "/"); index >= 0 {
			parentPath, name = path[:index], path[index+1:]
		}
		parent := ensure(parentPath)
		node := &repoNode{name: name, path: path, dir: true}
		parent.children = append(parent.children, node)
		folders[path] = node
		return node
	}
	for _, entry := range entries {
		if entry.Type != "tree" && entry.Type != "blob" && entry.Type != "commit" {
			continue
		}
		parentPath, name := "", entry.Path
		if index := strings.LastIndex(entry.Path, "/"); index >= 0 {
			parentPath, name = entry.Path[:index], entry.Path[index+1:]
		}
		if name == "" {
			continue
		}
		parent := ensure(parentPath)
		node := &repoNode{name: name, path: entry.Path, dir: entry.Type == "tree"}
		parent.children = append(parent.children, node)
		if node.dir {
			folders[node.path] = node
		}
	}
	sortRepoTree(root)
	return root.children
}

func sortRepoTree(node *repoNode) {
	sort.SliceStable(node.children, func(i, j int) bool {
		a, b := node.children[i], node.children[j]
		if a.dir != b.dir {
			return a.dir
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
	for _, child := range node.children {
		if child.dir {
			sortRepoTree(child)
		}
	}
}

// countTree counts the files and folders of the whole tree.
func countTree(nodes []*repoNode) (files, dirs int) {
	for _, node := range nodes {
		if node.dir {
			dirs++
			f, d := countTree(node.children)
			files += f
			dirs += d
			continue
		}
		files++
	}
	return files, dirs
}

// isBinary guesses a binary file by the NUL byte text formats do not contain.
func isBinary(content []byte) bool {
	probe := content
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	return bytes.IndexByte(probe, 0) >= 0
}

// humanSize words a byte count.
func humanSize(size int) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%d B", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	}
}
