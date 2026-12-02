package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/kit/sidebar"
)

// reposID is the reserved ID of the Repositories section.
const reposID = "repos"

func (s *settings) scanProjects() {
	s.startProjectScan(mygo.RunOnMain)
}

const rescanQuietly = 30 * time.Second

// rescanOnFocus refreshes imported projects when the window regains focus.
func (s *settings) rescanOnFocus() {
	if len(s.roots()) == 0 || s.scanning {
		return
	}
	if time.Since(s.lastFocusScan) < rescanQuietly {
		return
	}
	s.lastFocusScan = time.Now()
	s.scanProjects()
}

// rescan is the user's request to refresh imported projects.
func (s *settings) rescan() {
	if len(s.roots()) == 0 {
		s.toast = &ui.Toast{
			ID: "rescan-empty", Title: s.text("还没有导入项目"),
			Description: s.text("先用工具栏的 + 导入 Git 项目。"), Type: components.ToastInfo,
		}
		s.invalidate()
		return
	}
	s.toast = &ui.Toast{ID: "rescan", Title: s.text("正在重新扫描…"), Type: components.ToastInfo}
	s.scanProjects()
	s.invalidate()
}

// startProjectScan refreshes each imported path independently.
func (s *settings) startProjectScan(onMain func(func())) {
	if s.scanCancel != nil {
		s.scanCancel()
	}
	s.scanVersion++
	version := s.scanVersion
	s.scanProblem = ""
	s.rebuildTree()
	if s.selectedProject != nil && !treeContains(s.projectTree, s.selectedProject) {
		s.cancelWorktrees()
		s.selectedProject = nil
	}
	// Restore the remembered project from the cache before the scan finishes,
	// so a restart shows it immediately instead of after the scan.
	if s.selectedProject == nil {
		s.restoreProjectSelection(onMain)
	}
	roots := s.roots()
	if len(roots) == 0 {
		s.scanning = false
		s.restoreProjectSelection(onMain)
		s.offerTerminalRestore()
		s.invalidate()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.scanCancel = cancel
	s.scanning = true
	remaining := len(roots)
	for _, root := range roots {
		root := root
		var paths []string
		walkProjects(s.state.Roots[root], func(n *projectNode) { paths = append(paths, n.Path) })
		go func() {
			tree, err := scanProjects(ctx, root)
			// A missing folder, such as an unmounted volume, keeps the cache;
			// only paths under a present folder are dropped.
			missing := map[string]bool{}
			if _, statErr := os.Stat(root); errors.Is(statErr, os.ErrNotExist) {
				paths = nil
			}
			for _, path := range paths {
				if ctx.Err() != nil {
					return
				}
				_, statErr := os.Stat(path)
				if statErr == nil || errors.Is(statErr, os.ErrNotExist) {
					missing[path] = errors.Is(statErr, os.ErrNotExist)
				}
			}
			onMain(func() {
				if version != s.scanVersion {
					return
				}
				s.state.Roots[root] = mergeProjects(s.state.Roots[root], tree, missing)
				s.rebuildTree()
				if err != nil && s.scanProblem == "" {
					s.scanProblem = err.Error()
				}
				remaining--
				if s.window != nil {
					s.window.Invalidate()
				}
				if remaining > 0 {
					return
				}
				s.scanning = false
				s.restoreProjectSelection(onMain)
				if path := s.pendingSelectPath; path != "" {
					s.pendingSelectPath = ""
					var target *projectNode
					walkProjects(s.projectTree, func(n *projectNode) {
						if target == nil && n.Repository && samePath(n.Path, path) {
							target = n
						}
					})
					if target != nil {
						s.selectProject(target, onMain)
					}
				}
				// The scan has named the repositories, so the last close's
				// terminals can be offered now.
				s.offerTerminalRestore()
				s.saveSidebarState()
				if s.window != nil {
					s.window.Invalidate()
				}
			})
		}()
	}
}

func (s *settings) worktreeSidebar(c *ui.Context) {
	if s.toast != nil {
		c.AddToast(*s.toast)
		s.toast = nil
	}
	defer func() {
		changed := false
		walkProjects(s.projectTree, func(n *projectNode) { changed = changed || n.Open != n.savedOpen })
		if changed {
			s.saveSidebarState()
		}
	}()
	s.groupDialogView(c)
	t := c.Theme()
	// The layout follows Neorio's Git window sidebar. Collapsible indents its
	// panel by half a space, which the scroll content gives up and the group
	// headings add back.
	ui.Column(c).Fill().MinHeight(0).Background(t.Surface).Padding(sidebar.HeaderHeight(c), 0, 0, 0).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).Padding(0, t.Space(2)).Children(func() { s.commandTrigger(c) })
		if len(s.roots()) == 0 {
			return
		}
		platforms := s.usedPlatforms()
		if len(platforms) > 0 {
			s.platformTabBar(c, platforms)
		}
		active := s.activePlatform(platforms)
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.ContextMenu(func(m *ui.Menu) {
			if m.Item(s.text("导入本地项目…")).Chosen() {
				s.addFolder()
			}
			if m.Item(s.text("重新扫描")).Chosen() {
				s.rescan()
			}
		})
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1)).Padding(t.Space(1.5), t.Space(2), t.Space(1.5), t.Space(1.5)).Children(func() {
				for _, problem := range []string{s.stateProblem, s.scanProblemText()} {
					if problem != "" {
						components.Text(c, problem).FontSize(12).Wrap().FillWidth().TextColor(t.TextMuted).Padding(t.Space(1), t.Space(2)+t.Space(0.5))
					}
				}
				query := strings.ToLower(strings.TrimSpace(s.sidebarQuery))
				if active != "" {
					// The GitHub tab is not only a filter over local projects: it
					// reads the account's repositories and merges the clones.
					if active == "github" {
						s.githubSection(c)
						return
					}
					for _, node := range filterProjectNodes(s.platformProjects(active), query) {
						s.projectRow(c, node, 0, nil, platformOrderKey(active))
					}
					return
				}
				pinned, grouped, visible := s.sidebarProjects(s.projectTree, s.groupIDs())
				repos := s.allProjects(s.projectTree)
				if query != "" {
					pinned = filterProjectNodes(pinned, query)
					repos = filterProjectNodes(repos, query)
					for id, nodes := range grouped {
						grouped[id] = filterProjectNodes(nodes, query)
					}
					visible = filterTreeVisible(s.projectTree, query)
				}
				if query == "" || len(pinned) > 0 {
					s.projectGroup(c, "", s.text("置顶"), &s.state.PinnedOpen, len(pinned), func() {
						for _, node := range pinned {
							s.projectRow(c, node, 0, nil, "pinned")
						}
					})
				}
				// Every repository of the added folders, flat, beside the folder
				// tree: pinning or grouping a project moves it out of the tree,
				// but it stays listed here.
				if query == "" || len(repos) > 0 {
					s.projectGroup(c, reposID, s.text("仓库"), &s.state.ReposOpen, len(repos), func() {
						for _, node := range repos {
							s.projectRow(c, node, 0, nil, reposID)
						}
					})
				}
				for _, group := range s.projectGroups() {
					if group.ID != ungroupedID {
						if query != "" && len(grouped[group.ID]) == 0 {
							continue
						}
						s.projectGroup(c, group.ID, group.Name, &group.Open, len(grouped[group.ID]), func() {
							for _, node := range grouped[group.ID] {
								s.projectRow(c, node, 0, nil, group.ID)
							}
						})
						continue
					}
					ungrouped := 0
					for node := range visible {
						if node.Repository {
							ungrouped++
						}
					}
					if query != "" && ungrouped == 0 {
						continue
					}
					s.projectGroup(c, ungroupedID, s.text("未分组项目"), &s.state.OtherOpen, ungrouped, func() {
						if s.projectTree == nil {
							return
						}
						// The tree's children are the folders the user added, so
						// each stays a top-level row even when every project under
						// it is pinned, grouped or removed. Hiding such a row made
						// the sidebar look empty while the folder was still listed.
						for _, child := range s.projectTree.Children {
							if query == "" || visible[child] {
								s.projectRow(c, child, 0, visible, "")
							}
						}
					})
				}
			})
		})
		// The search box stays pinned below the list, above the sidebar toolbar,
		// so scrolling never hides it; it narrows whichever tab is shown.
		s.sidebarSearchBar(c)
	})
}

// filterProjectNodes keeps the projects whose folder name contains query, which
// is already lower case.
func filterProjectNodes(nodes []*projectNode, query string) []*projectNode {
	if query == "" {
		return nodes
	}
	kept := make([]*projectNode, 0, len(nodes))
	for _, node := range nodes {
		if strings.Contains(strings.ToLower(projectName(node.Path)), query) ||
			strings.Contains(strings.ToLower(filepath.Base(node.Path)), query) {
			kept = append(kept, node)
		}
	}
	return kept
}

// filterTreeVisible marks the projects matching query and the folders leading to
// them, for the folder tree the sidebar renders under 未分组项目.
func filterTreeVisible(node *projectNode, query string) map[*projectNode]bool {
	visible := make(map[*projectNode]bool)
	var visit func(*projectNode) bool
	visit = func(node *projectNode) bool {
		if node == nil {
			return false
		}
		if node.Repository {
			if !node.Removed && strings.Contains(strings.ToLower(projectName(node.Path)), query) {
				visible[node] = true
			}
			return visible[node]
		}
		for _, child := range node.Children {
			if visit(child) {
				visible[node] = true
			}
		}
		return visible[node]
	}
	visit(node)
	return visible
}

func (s *settings) scanProblemText() string {
	if s.scanProblem == "" {
		return ""
	}
	return s.text("扫描未完成：") + s.scanProblem
}

// Group collapse is a sidebar preference, independent of project expansion.
// Every group but Pinned, whose id is empty, reorders by dragging its header
// onto another group. Headings follow Neorio's Git window sidebar, ending in
// their number of projects unless they have none.
func (s *settings) projectGroup(c *ui.Context, id, label string, expanded **bool, count int, children func()) {
	if *expanded == nil {
		// Repositories is a long list of every project, so it starts closed;
		// the other headings start open.
		open := id != reposID
		*expanded = &open
	}
	key := "group:" + id
	if id == "" {
		key = "pinned"
	}
	t := c.Theme()
	group := ui.Column(c).Key(key).FillWidth().Shrink(0).Radius(t.Radius)
	if id != "" && id != reposID {
		if dragged, ok := ui.DragOver[groupDrag](group); ok && dragged.id != id {
			group.Background(t.Accent.Alpha(.12))
		}
		if dropped, ok := ui.Drop[groupDrag](group); ok {
			s.moveGroup(dropped.id, id)
		}
	}
	group.Children(func() {
		var options components.CollapsibleOptions
		// Every group's disclosure arrow sits on the left, before its label.
		options.ArrowPosition = components.ArrowLeft
		// The heading stays at the top of the sidebar while its section scrolls.
		options.Sticky = true
		if count > 0 {
			// The trigger's vertical padding centers the count on the label.
			options.Trailing = func() {
				components.Text(c, strconv.Itoa(count)).FontSize(t.Rem(.8)).TextColor(t.TextMuted).
					Padding(t.Space(1), t.Space(2), t.Space(1), 0)
			}
		}
		parts := components.Collapsible(c, label, *expanded, options, func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(1).Children(children)
		})
		parts.Root.FillWidth()
		// The trigger shares a row with the count, if any, and takes its room.
		if count > 0 {
			parts.Trigger.Grow(1)
		} else {
			parts.Trigger.FillWidth()
		}
		parts.Trigger.FontSize(t.Rem(.8)).Bold().TextColor(t.TextMuted).
			Padding(t.Space(1), t.Space(2), t.Space(1), t.Space(2)+t.Space(0.5))
		if id != "" && id != reposID {
			parts.Trigger.Drag(groupDrag{id})
		}
		if id != reposID {
			parts.Trigger.ContextMenu(func(m *ui.Menu) { s.groupMenu(m, id) })
		}
		if parts.Changed() {
			s.saveSidebarState()
		}
	})
}

// projectDrag is the value a sidebar project row drags to reorder its list.
// order names that list, so a drop only accepts a project from the list the
// pointer is in.
type projectDrag struct {
	path  string
	order string
}

// projectRow shows a repository led by the icon it chose or the mark of its
// host, or a folder led by a folder icon; a folder's children follow, indented,
// while it is open. Clicking a folder, Right and Left open and close it.
//
// order names the sidebar list the row belongs to, such as a group's ID, so a
// project dragged onto another reorders that list; empty leaves the row
// undraggable, as inside a folder's own tree.
func (s *settings) projectRow(c *ui.Context, node *projectNode, depth int, visible map[*projectNode]bool, order string) {
	label := filepath.Base(node.Path)
	if node.Root {
		label = projectName(node.Path)
	}
	if node.Missing {
		label += s.text("（已不存在）")
	}
	// A folder row can expand; a folder that is itself a repository stays a
	// selectable project row, so adding a single repository works.
	folder := !node.Repository && (node.Root || len(node.Children) > 0)
	// A repository with running terminals carries a badge on its right: the
	// count and a disclosure arrow, which together open its terminal list.
	key := terminalKey(node.Path)
	openTerminals := 0
	if node.Repository {
		openTerminals = len(s.terminalTabsOf(key))
	}
	// Only a repository inside a sidebar list can be reordered by dragging;
	// a folder's own children keep the file system's order.
	draggable := node.Repository && order != "" && !node.Missing
	bucket := ui.Column(c).Key(node.Path).FillWidth().Shrink(0)
	bucket.Children(func() {
		t := c.Theme()
		leading := func(c *ui.Context, size float32) {
			switch {
			case node.Repository:
				switch {
				case node.Icon != "":
					if img := s.projectImage(node); img != nil {
						ui.Image(c, img).Size(size, size).Fit(ui.Contain).Radius(size * .2).Shrink(0)
					} else {
						// A blank tile holds the place while a chosen icon loads.
						ui.Box(c).Size(size, size).Radius(size * .2).Shrink(0).Background(t.TextMuted.Alpha(.18))
					}
				case node.Source != "":
					// A project without a chosen icon leads with its host's mark.
					components.Icon(c, sourceIcon(node.Source)).Size(size, size).Shrink(0).TextColor(t.TextMuted)
				default:
					// A blank tile holds the place of a project without an icon.
					ui.Box(c).Size(size, size).Radius(size * .2).Shrink(0).Background(t.TextMuted.Alpha(.18))
				}
			case folder && node.Open:
				components.Icon(c, lucide.FolderOpen).Size(size, size).Shrink(0).TextColor(t.TextMuted)
			default:
				components.Icon(c, lucide.Folder).Size(size, size).Shrink(0).TextColor(t.TextMuted)
			}
		}
		var row ui.Element
		if openTerminals > 0 {
			row = components.SidebarItemWithSlots(c, label, s.selectedProject == node && !s.showingGitHub(), leading, func(c *ui.Context, _ float32) {
				s.projectTerminalBadge(c, node, key, openTerminals)
			})
		} else {
			row = components.SidebarItemWithLeading(c, label, s.selectedProject == node && !s.showingGitHub(), leading)
		}
		if depth > 0 {
			row.Padding(t.Space(1.25), t.Space(2), t.Space(1.25), t.Space(2)+t.Space(4)*float32(depth))
		}
		if draggable {
			row.Drag(projectDrag{path: node.Path, order: order})
			// The row itself takes the drop: a container drawn around it is
			// not what the pointer is over, so it would never receive it.
			if dragged, ok := ui.DragOver[projectDrag](row); ok && dragged.path != node.Path && dragged.order == order {
				row.Background(t.Accent.Alpha(.12))
			}
			if dropped, ok := ui.Drop[projectDrag](row); ok && dropped.order == order {
				// Which half of the row the pointer let go over picks the
				// slot: above its middle the project goes before this one,
				// below it after.
				after := false
				if y, _, over := row.PointerPosition(); over {
					if bounds := row.LayoutBounds(); bounds.H > 0 {
						after = y > bounds.Y+bounds.H/2
					}
				}
				s.moveProjectIn(order, dropped.path, node.Path, after)
			}
		}
		if folder {
			row.Expanded(node.Open).
				OnShortcut(0, ui.KeyRight, func() { node.Open = true }).
				OnShortcut(0, ui.KeyLeft, func() { node.Open = false })
			if row.Clicked() {
				node.Open = !node.Open
			}
		} else if row.Clicked() {
			s.selectProject(node, mygo.RunOnMain)
		}
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item(s.text("打开文件夹")).Chosen() {
				s.openFolder(node.Path)
			}
			if node.Root {
				m.Separator()
				if m.Item(s.text("导入本地项目…")).Chosen() {
					s.addFolder()
				}
				if m.Item(s.text("重新扫描")).Chosen() {
					s.rescan()
				}
				if hasRemovedIn(node) && m.Item(s.text("恢复已移除的项目")).Chosen() {
					s.restoreRemovedIn(node)
				}
				removeLabel := "移除文件夹"
				if node.Repository {
					removeLabel = "移除项目"
				}
				if m.Item(s.text(removeLabel)).Chosen() {
					s.removeFolder(node.Path)
				}
			}
			if !node.Repository {
				return
			}
			m.Separator()
			if m.Item(s.text("进入终端")).Chosen() {
				s.enterTerminal(node)
			}
			action := "置顶项目"
			if node.Pinned {
				action = "取消置顶"
			}
			if m.Item(s.text(action)).Chosen() {
				node.Pinned = !node.Pinned
				s.saveSidebarState()
			}
			s.projectGroupMenu(m, node)
			m.Separator()
			if m.Item(s.text("选择图标…")).Chosen() {
				s.chooseProjectIcon(node)
			}
			if node.Icon != "" && m.Item(s.text("恢复默认图标")).Chosen() {
				s.resetProjectIcon(node)
			}
			// A listed folder is removed as a whole, not hidden project by
			// project, so its row keeps disappearing from the sidebar.
			if !node.Root {
				m.Separator()
				if m.Item(s.text("移除项目")).Chosen() {
					s.removeProject(node, s.repositoryDispatch())
				}
			}
		})
		// A repository with running terminals lists them under its row while
		// the badge's arrow is expanded; saved shortcuts that are not running
		// stay out of the tree.
		if openTerminals > 0 && !node.Missing {
			s.projectTerminalRows(c, node, depth+1)
		}
	})
	if folder && node.Open {
		for _, child := range node.Children {
			if visible[child] {
				s.projectRow(c, child, depth+1, visible, "")
			}
		}
	}
}

// openFolder shows a path in the file manager: Finder, Explorer or the
// desktop's file manager. Tests inject the platform call.
func (s *settings) openFolder(path string) {
	open := s.openPath
	if open == nil {
		open = mygo.Shell.OpenPath
	}
	if err := open(path); err != nil {
		s.toast = &ui.Toast{ID: "open-folder", Title: s.text("无法打开目录"), Description: err.Error(), Type: components.ToastError}
	}
	s.invalidate()
}

// removeProject hides a project from the sidebar without touching its files.
// The hidden flag lives in the cached tree, so scans and restarts keep it.
func (s *settings) removeProject(node *projectNode, onMain func(func())) {
	if node == nil || !node.Repository || node.Removed {
		return
	}
	node.Removed = true
	selected := s.selectedProject == node
	if selected {
		s.cancelWorktrees()
		s.selectedProject = nil
		if s.state.SelectedProjects != nil {
			delete(s.state.SelectedProjects, globalRoot)
		}
	}
	s.saveSidebarState()
	s.toast = &ui.Toast{
		ID: "project-removed:" + node.Path, Title: s.text("已移除项目"), Description: projectName(node.Path),
		Action: s.text("撤销"), Timeout: 8 * time.Second,
		OnAction: func() {
			node.Removed = false
			s.saveSidebarState()
			if s.selectedProject == nil {
				s.restoreProjectSelection(s.repositoryDispatch())
			}
			s.invalidate()
		},
	}
	if selected {
		s.restoreProjectSelection(onMain)
	}
	s.invalidate()
}

// restoreRemovedIn brings back every project removed under a folder, so an
// older sidebar whose projects were all removed can be brought back.
func (s *settings) restoreRemovedIn(folder *projectNode) {
	restored := false
	walkProjects(folder, func(node *projectNode) {
		if node.Removed {
			node.Removed = false
			restored = true
		}
	})
	if !restored {
		return
	}
	s.saveSidebarState()
	if s.selectedProject == nil {
		s.restoreProjectSelection(s.repositoryDispatch())
	}
	s.invalidate()
}

// hasRemovedIn reports whether a folder holds a project the user removed.
func hasRemovedIn(folder *projectNode) bool {
	found := false
	walkProjects(folder, func(node *projectNode) { found = found || node.Removed })
	return found
}

// restoreRemovedProjects brings back every project removed from the current
// parent directory.
func (s *settings) restoreRemovedProjects() {
	restored := false
	walkProjects(s.projectTree, func(node *projectNode) {
		if node.Removed {
			node.Removed = false
			restored = true
		}
	})
	if !restored {
		return
	}
	s.saveSidebarState()
	if s.selectedProject == nil {
		s.restoreProjectSelection(s.repositoryDispatch())
	}
	s.invalidate()
}

func (s *settings) hasRemovedProjects() bool {
	found := false
	walkProjects(s.projectTree, func(node *projectNode) { found = found || node.Removed })
	return found
}

// Derive display groups without moving cached nodes or changing expansion
// state. Pinning wins over a group; projects of unknown groups are ungrouped.
// Each list follows the order the user dragged its projects into.
func (s *settings) sidebarProjects(root *projectNode, groups map[string]bool) (pinned []*projectNode, grouped map[string][]*projectNode, visible map[*projectNode]bool) {
	grouped = make(map[string][]*projectNode)
	visible = make(map[*projectNode]bool)
	var visit func(*projectNode) bool
	visit = func(node *projectNode) bool {
		if node == nil {
			return false
		}
		if node.Repository {
			switch {
			case node.Removed:
			case node.Pinned:
				pinned = append(pinned, node)
			case groups[node.Group]:
				grouped[node.Group] = append(grouped[node.Group], node)
			default:
				visible[node] = true
			}
			return visible[node]
		}
		for _, child := range node.Children {
			if visit(child) {
				visible[node] = true
			}
		}
		return visible[node]
	}
	visit(root)
	s.sortProjectsIn("pinned", pinned)
	for id, nodes := range grouped {
		s.sortProjectsIn(id, nodes)
	}
	return pinned, grouped, visible
}

// allProjects lists every repository of the tree, sorted like a flat group.
// Removed projects stay hidden, as everywhere else.
func (s *settings) allProjects(root *projectNode) []*projectNode {
	var repos []*projectNode
	walkProjects(root, func(node *projectNode) {
		if node.Repository && !node.Removed {
			repos = append(repos, node)
		}
	})
	s.sortProjectsIn(reposID, repos)
	return repos
}

// sortProjects orders flat groups by name case-insensitively, then by path.
// Tests and callers without a sidebar use this default order.
func sortProjects(nodes []*projectNode) {
	sort.Slice(nodes, func(i, j int) bool {
		left := strings.ToLower(filepath.Base(nodes[i].Path))
		right := strings.ToLower(filepath.Base(nodes[j].Path))
		if left == right {
			return nodes[i].Path < nodes[j].Path
		}
		return left < right
	})
}

// sortProjectsIn orders a sidebar list: the projects the user dragged into
// place keep exactly that order, and any the list does not name follow
// alphabetically, so a newly scanned project never displaces a chosen one.
func (s *settings) sortProjectsIn(key string, nodes []*projectNode) {
	if len(nodes) < 2 {
		return
	}
	order := s.state.ProjectOrder[key]
	if len(order) == 0 {
		sortProjects(nodes)
		return
	}
	rank := make(map[string]int, len(order))
	for index, path := range order {
		if _, seen := rank[path]; !seen {
			rank[path] = index
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		left, leftKnown := rank[nodes[i].Path]
		right, rightKnown := rank[nodes[j].Path]
		switch {
		case leftKnown && rightKnown:
			return left < right
		case leftKnown != rightKnown:
			return leftKnown
		}
		// Both are new: they keep the default order among themselves.
		a := strings.ToLower(filepath.Base(nodes[i].Path))
		b := strings.ToLower(filepath.Base(nodes[j].Path))
		if a == b {
			return nodes[i].Path < nodes[j].Path
		}
		return a < b
	})
}

// moveProjectIn places project from where it is in list key just before or
// after the project at, which the drop landed on, and records that order.
func (s *settings) moveProjectIn(key, from, at string, after bool) {
	if from == at || from == "" || at == "" {
		return
	}
	// The list as the user sees it, dragged order included, so a move is
	// relative to what the pointer was over rather than the raw tree. A list
	// without a dragged order yet starts from the one it currently shows.
	list := s.projectsIn(key)
	fromIndex, atIndex := -1, -1
	for index, path := range list {
		switch path {
		case from:
			fromIndex = index
		case at:
			atIndex = index
		}
	}
	if fromIndex < 0 || atIndex < 0 {
		return
	}
	moved := list[fromIndex]
	kept := append(append([]string{}, list[:fromIndex]...), list[fromIndex+1:]...)
	// The target's index shifts when the moved project was above it.
	to := atIndex
	if fromIndex < atIndex {
		to--
	}
	if after {
		to++
	}
	to = max(0, min(to, len(kept)))
	order := append(kept[:to], append([]string{moved}, kept[to:]...)...)
	if s.state.ProjectOrder == nil {
		s.state.ProjectOrder = make(map[string][]string)
	}
	s.state.ProjectOrder[key] = order
	s.saveSidebarState()
	s.invalidate()
}

// projectsIn returns the paths of a sidebar list in the order it shows them,
// so a drag can be expressed relative to what the user sees.
func (s *settings) projectsIn(key string) []string {
	var nodes []*projectNode
	switch {
	case key == "pinned":
		nodes, _, _ = s.sidebarProjects(s.projectTree, s.groupIDs())
	case key == "repos":
		nodes = s.allProjects(s.projectTree)
	case strings.HasPrefix(key, "platform:"):
		nodes = s.platformProjects(strings.TrimPrefix(key, "platform:"))
	default:
		_, grouped, _ := s.sidebarProjects(s.projectTree, s.groupIDs())
		nodes = grouped[key]
	}
	paths := make([]string, len(nodes))
	for index, node := range nodes {
		paths[index] = node.Path
	}
	return paths
}

// --- platform tabs ---------------------------------------------------

// projectSources lists every code host a project is reachable on, falling back
// to its preferred source for files that predate Sources.
func projectSources(n *projectNode) []string {
	if n == nil {
		return nil
	}
	if len(n.Sources) > 0 {
		return n.Sources
	}
	if n.Source != "" {
		return []string{n.Source}
	}
	return nil
}

// usedPlatforms lists the code hosts the sidebar has projects for, in tab order.
func (s *settings) usedPlatforms() []string {
	used := map[string]bool{}
	walkProjects(s.projectTree, func(n *projectNode) {
		if !n.Repository || n.Removed {
			return
		}
		for _, source := range projectSources(n) {
			if sourceIcon(source) != nil {
				used[source] = true
			}
		}
	})
	// GitHub gets a tab even before a project points there, so the account's
	// repositories can be browsed and cloned.
	if s.githubTabAvailable() {
		used["github"] = true
	}
	out := make([]string, 0, len(used))
	for _, source := range knownSources {
		if used[source] {
			out = append(out, source)
		}
	}
	return out
}

// activePlatform is the platform tab to show, or "" for the grouped sidebar.
// A tab that lost its last project falls back to "" so no empty pane remains.
func (s *settings) activePlatform(platforms []string) string {
	for _, platform := range platforms {
		if platform == s.platformTab {
			return platform
		}
	}
	return ""
}

// platformProjects lists every project reachable on a platform, flat, in the
// order the user dragged its tab's projects into.
func (s *settings) platformProjects(platform string) []*projectNode {
	var out []*projectNode
	for _, node := range s.allProjects(s.projectTree) {
		for _, source := range projectSources(node) {
			if source == platform {
				out = append(out, node)
				break
			}
		}
	}
	s.sortProjectsIn(platformOrderKey(platform), out)
	return out
}

// platformOrderKey names a platform tab's own project order.
func platformOrderKey(platform string) string { return "platform:" + platform }

// platformTabBar filters the sidebar by code host; only hosts in use get a tab.
func (s *settings) platformTabBar(c *ui.Context, platforms []string) {
	t := c.Theme()
	active := s.activePlatform(platforms)
	ui.Row(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Padding(t.Space(0.5), t.Space(2)).Children(func() {
		s.platformTabButton(c, "", s.text("全部"), nil, active == "")
		for _, platform := range platforms {
			s.platformTabButton(c, platform, platformName(platform), sourceIcon(platform), active == platform)
		}
	})
}

func (s *settings) platformTabButton(c *ui.Context, id, label string, icon func() *ui.SVG, active bool) {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Shrink(0).Height(t.Space(6)).Padding(0, t.Space(2)).
		Radius(t.Radius).Gap(t.Space(1)).AlignItems(ui.Center).TextColor(t.TextMuted)
	if active {
		b.Background(t.Accent.Alpha(.12)).TextColor(t.Accent)
	}
	b.Children(func() {
		if icon != nil {
			components.Icon(c, icon()).Size(14, 14).Shrink(0)
		}
		components.Text(c, label).FontSize(12).SingleLine()
	})
	if b.Clicked() {
		s.platformTab = id
		c.Invalidate()
	}
}

func platformName(id string) string {
	switch id {
	case "github":
		return "GitHub"
	case "gitee":
		return "Gitee"
	case "gitcode":
		return "GitCode"
	}
	return id
}
