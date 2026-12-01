package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

func (s *settings) projectImportDialogView(c *ui.Context) {
	d := s.projectImport
	if d == nil {
		return
	}
	confirm, refresh := false, false
	ui.Box(c).Key("project-import-dialog").Absolute().Children(func() {
		components.Dialog(c, &d.open, components.DialogOptions{Label: s.text("选择要导入的 Git 项目")}, func(panel ui.Element) {
			t := c.Theme()
			_, height := c.Size()
			panel.Width(t.Space(185)).Height(min(t.Space(150), height-2*t.Space(8))).Gap(t.Space(2))
			components.Text(c, s.text("选择要导入的 Git 项目")).Bold().FontSize(t.Rem(1.1)).Shrink(0)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Shrink(0).Children(func() {
				components.Icon(c, lucide.Folder()).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
				path := components.Text(c, d.root).FontSize(12).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).TextColor(t.TextMuted)
				components.Tooltip(c, path, d.root)
				components.Text(c, fmt.Sprintf(s.text("找到 %d 个仓库"), len(d.choices))).Shrink(0).FontSize(11).TextColor(t.TextMuted)
				if components.Button(c, s.text("刷新"), components.ButtonGhost).Padding(t.Space(1), t.Space(2)).Disabled(d.scanning).Clicked() {
					refresh = true
				}
				disabled := d.scanning || len(d.choices) == 0 || d.err != ""
				if components.Button(c, s.text("全选"), components.ButtonGhost).Padding(t.Space(1), t.Space(2)).Disabled(disabled).Clicked() {
					d.selectAll(true)
				}
				if components.Button(c, s.text("取消全选"), components.ButtonGhost).Padding(t.Space(1), t.Space(2)).Disabled(disabled).Clicked() {
					d.selectAll(false)
				}
			})
			components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0).
				Border(1, t.Border).Radius(t.Radius).Background(t.Background).Children(func() {
				ui.Column(c).FillWidth().MinWidth(0).Shrink(0).Padding(t.Space(1)).Children(func() {
					switch {
					case d.scanning:
						components.Text(c, s.text("正在查找 Git 项目…")).FontSize(12).Wrap().FillWidth().Padding(t.Space(3)).TextColor(t.TextMuted)
					case d.err != "":
						components.Text(c, d.err).FontSize(12).Wrap().FillWidth().Padding(t.Space(3)).TextColor(t.TextMuted)
					case len(d.choices) == 0:
						components.Text(c, s.text("未找到 Git 项目。")).FontSize(12).Padding(t.Space(3)).TextColor(t.TextMuted)
					default:
						choices := make(map[*projectNode]*projectImportChoice, len(d.choices))
						for i := range d.choices {
							choices[d.choices[i].node] = &d.choices[i]
						}
						if d.tree.Repository {
							s.projectImportTreeRow(c, d.tree, 0, choices)
						} else {
							for _, node := range d.tree.Children {
								s.projectImportTreeRow(c, node, 0, choices)
							}
						}
					}
				})
			})
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				count := d.selectedCount()
				components.Text(c, fmt.Sprintf(s.text("已选择 %d 个仓库"), count)).Grow(1).FontSize(12).TextColor(t.TextMuted)
				if components.Button(c, s.text("取消"), components.ButtonSecondary).Clicked() {
					d.open = false
				}
				if components.Button(c, fmt.Sprintf(s.text("导入所选（%d）"), count), components.ButtonPrimary).
					Disabled(d.scanning || d.err != "" || count == 0).Clicked() {
					confirm = true
				}
			})
		})
	})
	if !d.open {
		s.closeProjectImport()
	} else if refresh {
		s.startProjectImport(d.root, s.repositoryDispatch())
	} else if confirm {
		s.confirmProjectImport()
	}
}

func (s *settings) projectImportTreeRow(c *ui.Context, node *projectNode, depth int, choices map[*projectNode]*projectImportChoice) {
	t := c.Theme()
	indent, slot := t.Space(4), t.Space(4)
	ui.Column(c).Key(node.Path).FillWidth().MinWidth(0).Shrink(0).Children(func() {
		row := ui.Row(c).FillWidth().MinWidth(0).Height(t.Space(8)).Shrink(0).
			Padding(0, t.Space(2)).Gap(t.Space(1)).AlignItems(ui.Center).Radius(t.Radius)
		if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			choice := choices[node]
			ui.Row(c).Width(t.Space(6)).FillHeight().Shrink(0).Center().Children(func() {
				if node.Repository {
					checked := choice.imported || choice.selected
					box := components.Checkbox(c, &checked, "").Label(node.Path).Disabled(choice.imported)
					if box.Changed() && !choice.imported {
						choice.selected = checked
					}
					return
				}
				state, available := projectImportFolderSelection(node, choices)
				box := components.CheckboxState(c, &state, "").Label(s.text("选择文件夹") + " " + node.Path).Disabled(available == 0)
				if box.Changed() {
					walkProjects(node, func(child *projectNode) {
						if child.Repository && !choices[child].imported {
							choices[child].selected = state == ui.CheckOn
						}
					})
				}
			})
			label := node.Path
			if node.Repository {
				label = filepath.Base(node.Path)
			}
			name := ui.ButtonBase(c).Label(label).Grow(1).MinWidth(0).FillHeight().
				Padding(0, 0, 0, indent*float32(depth)).Gap(t.Space(1)).AlignItems(ui.Center).
				Disabled(node.Repository && choice.imported)
			if !node.Repository {
				name.Expanded(node.Open).
					OnShortcut(0, ui.KeyLeft, func() { node.Open = false }).
					OnShortcut(0, ui.KeyRight, func() { node.Open = true })
			}
			name.Draw(func(p *ui.Painter, r ui.Rect) {
				if depth == 0 {
					return
				}
				var guide ui.Path
				for level := 0; level < depth; level++ {
					x := r.X + indent*float32(level) + slot/2
					guide.MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
				}
				guide.MoveTo(r.X+indent*float32(depth-1)+slot/2, r.Y+r.H/2).
					LineTo(r.X+indent*float32(depth), r.Y+r.H/2)
				p.StrokePath(&guide, 1, t.Border.Alpha(.65))
			})
			name.Children(func() {
				ui.Box(c).Width(slot).Height(slot).Shrink(0).Children(func() {
					if !node.Repository {
						icon := lucide.ChevronRight()
						if node.Open {
							icon = lucide.ChevronDown()
						}
						components.Icon(c, icon).Size(slot, slot).TextColor(t.TextMuted)
					}
				})
				icon := lucide.Folder()
				if node.Repository {
					icon = lucide.FolderGit2()
				}
				components.Icon(c, icon).Size(slot, slot).Shrink(0).TextColor(t.TextMuted)
				components.Text(c, filepath.Base(node.Path)).FontSize(12).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			})
			if name.Clicked() {
				if node.Repository {
					choice.selected = !choice.selected
				} else {
					node.Open = !node.Open
				}
			}
			status := ""
			if node.Repository {
				switch {
				case choice.imported:
					status = s.text("已导入")
				case node.Bare:
					status = s.text("裸仓库")
				}
			}
			components.Text(c, status).FontSize(11).Width(t.Space(22)).Shrink(0).SingleLine().TextAlign(ui.End).TextColor(t.TextMuted)
		})
		components.Tooltip(c, row, node.Path)
		if !node.Repository && node.Open {
			for _, child := range node.Children {
				s.projectImportTreeRow(c, child, depth+1, choices)
			}
		}
	})
}
func projectImportFolderSelection(node *projectNode, choices map[*projectNode]*projectImportChoice) (ui.CheckState, int) {
	selected, total, available := 0, 0, 0
	walkProjects(node, func(child *projectNode) {
		if !child.Repository {
			return
		}
		total++
		choice := choices[child]
		if !choice.imported {
			available++
		}
		if choice.imported || choice.selected {
			selected++
		}
	})
	switch {
	case total > 0 && selected == total:
		return ui.CheckOn, available
	case selected > 0:
		return ui.CheckMixed, available
	default:
		return ui.CheckOff, available
	}
}
