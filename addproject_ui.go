package main

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

const (
	addProjectOptions = iota
	addProjectClone
)

const (
	clonePick = iota
	cloneURL
	cloneRunning
	cloneDone
	cloneError
)

// addProjectDialog is the two-option "add project" sheet and its clone flow.
type addProjectDialog struct {
	open    bool
	stage   int
	phase   int
	target  string
	url     string
	percent int
	log     []string
	err     string
}

func (s *settings) openAddProjectDialog() {
	s.addProject = addProjectDialog{open: true, percent: -1}
	s.invalidate()
}

func (s *settings) closeAddProjectDialog() {
	s.addProject.open = false
	s.invalidate()
}

// addProjectDialogView draws the add-project sheet: first the two choices,
// then the clone flow with progress and log.
func (s *settings) addProjectDialogView(c *ui.Context) {
	d := &s.addProject
	if !d.open {
		return
	}
	running := d.phase == cloneRunning && d.stage == addProjectClone
	title := s.text("添加项目")
	if d.stage == addProjectClone {
		title = s.text("从 Git 克隆")
	}
	ui.Box(c).Key("add-project-dialog").Absolute().Children(func() {
		components.Dialog(c, &d.open, components.DialogOptions{
			Label:                title,
			DisableBackdropClose: running,
			DisableEscapeClose:   running,
		}, func(panel ui.Element) {
			t := c.Theme()
			if d.stage == addProjectOptions {
				panel.Width(t.Space(96)).Padding(t.Space(3)).Gap(t.Space(1))
				ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, t.Space(1), t.Space(1), t.Space(2)).Children(func() {
					components.Text(c, title).Grow(1).FontSize(t.Rem(1.1)).FontWeight(600)
					if components.IconButton(c, lucide.X(), s.text("关闭"), components.IconButtonPlain).Clicked() {
						s.closeAddProjectDialog()
					}
				})
				ui.Column(c).FillWidth().Children(func() {
					if addProjectOption(c, lucide.GitFork(), s.text("从 Git 克隆"), s.text("通过仓库地址克隆到本地")).AutoFocus().Clicked() {
						d.stage = addProjectClone
						d.phase = clonePick
						s.chooseCloneTarget()
					}
					ui.Box(c).AlignSelf(ui.Stretch).Height(1).Margin(0, t.Space(2)).Background(t.Border)
					if addProjectOption(c, lucide.FolderPlus(), s.text("导入本地项目"), s.text("扫描文件夹，选择要导入的仓库")).Clicked() {
						s.closeAddProjectDialog()
						s.addFolder()
					}
				})
				return
			}

			// Clone stage.
			components.Text(c, title).Bold().FontSize(t.Rem(1.1))
			components.Text(c, s.text("选择克隆位置，然后输入仓库地址。")).FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
				components.Text(c, s.text("目标文件夹")).FontSize(12).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Height(t.Space(9)).Padding(0, t.Space(2)).
						AlignItems(ui.Center).Gap(t.Space(1)).Radius(t.Radius).Border(1, t.Border).
						Background(t.Background).Children(func() {
						components.Icon(c, lucide.Folder()).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
						label := d.target
						if label == "" {
							label = s.text("未选择文件夹")
						}
						components.Text(c, label).FontSize(12).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
					})
					if components.Button(c, s.text("浏览…"), components.ButtonSecondary).Disabled(running).Clicked() {
						s.chooseCloneTarget()
					}
				})
				if d.target != "" {
					components.Text(c, s.text("仓库地址")).FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						components.TextBox(c, &d.url, components.TextBoxOptions{}).Grow(1).
							Label(s.text("仓库地址")).Placeholder("https://github.com/owner/repo.git").
							Disabled(running || d.phase == cloneDone)
						if components.Button(c, s.text("克隆"), components.ButtonPrimary).
							Disabled(strings.TrimSpace(d.url) == "" || running || d.phase == cloneDone).
							Clicked() {
							s.startClone()
						}
					})
				}
			})
			if d.phase == cloneRunning || d.phase == cloneDone || d.phase == cloneError {
				percent := d.percent
				if percent < 0 {
					percent = 0
				}
				percent = min(100, max(0, percent))
				ui.Box(c).FillWidth().Height(t.Space(1.5)).Shrink(0).Radius(t.Space(0.75)).
					Background(t.Border).Draw(func(p *ui.Painter, r ui.Rect) {
					if d.phase == cloneRunning && d.percent < 0 {
						p.Fill(r, t.Accent.Alpha(.35), 1)
						return
					}
					if percent > 0 {
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * float32(percent) / 100, H: r.H}, t.Accent, 1)
					}
				})
				ui.Box(c).FillWidth().Height(t.Space(30)).Shrink(0).Radius(t.Radius).
					Border(1, t.Border).Background(t.Background).Children(func() {
					scroll := components.ScrollView(c, components.ScrollViewOptions{}).Fill()
					scroll.Children(func() {
						ui.Column(c).FillWidth().Shrink(0).Padding(t.Space(1.5)).Children(func() {
							text := strings.Join(d.log, "\n")
							if text == "" {
								text = s.text("正在克隆…")
								if d.phase == cloneDone {
									text = s.text("仓库已克隆。")
								}
							}
							components.Text(c, text).FontSize(11).Wrap().TextColor(t.TextMuted)
						})
					})
				})
				if d.phase == cloneError && d.err != "" {
					components.Text(c, d.err).FontSize(12).Wrap().TextColor(ui.RGB(220, 80, 80))
				}
			}
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(t.Space(2)).Children(func() {
				if d.phase == cloneDone {
					if components.Button(c, s.text("完成"), components.ButtonPrimary).Clicked() {
						s.closeAddProjectDialog()
					}
				} else if components.Button(c, s.text("取消"), components.ButtonSecondary).Disabled(running).Clicked() {
					s.closeAddProjectDialog()
				}
			})
		})
	})
}

func addProjectOption(c *ui.Context, icon *ui.SVG, title, detail string) ui.Element {
	t := c.Theme()
	row := components.Button(c, "", components.ButtonGhost).Label(title).Description(detail).
		FillWidth().MinWidth(0).MinHeight(t.Space(15)).Padding(t.Space(2), t.Space(2)).
		AlignItems(ui.Center).Gap(t.Space(2.5)).Cursor(ui.CursorPointer)
	row.Children(func() {
		ui.Box(c).Size(t.Space(8), t.Space(8)).Shrink(0).Center().Radius(t.Radius).
			Background(t.Accent.Alpha(.10)).Children(func() {
			components.Icon(c, icon).Size(t.Space(4.5), t.Space(4.5)).TextColor(t.Accent)
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(t.Space(.5)).Children(func() {
			components.Text(c, title).FillWidth().Wrap().TextAlign(ui.Start).FontWeight(600)
			components.Text(c, detail).FillWidth().Wrap().TextAlign(ui.Start).FontSize(t.Rem(.875)).TextColor(t.TextMuted)
		})
		components.Icon(c, lucide.ChevronRight()).Size(t.Space(3.5), t.Space(3.5)).Shrink(0).TextColor(t.TextMuted)
	})
	return row
}

// chooseCloneTarget asks for the folder git clones into.
func (s *settings) chooseCloneTarget() {
	open := s.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	d := &s.addProject
	opts := mygo.OpenDialogOptions{
		Parent: s.window, Title: s.text("选择克隆位置"), Message: s.text("请选择克隆的目标文件夹。"),
		ButtonLabel: s.text("选择"), Directory: true,
	}
	if d.target != "" {
		opts.DefaultPath = d.target
	} else if roots := s.roots(); len(roots) > 0 {
		opts.DefaultPath = filepath.Dir(roots[len(roots)-1])
	}
	onMain := s.repositoryDispatch()
	go func() {
		paths, err := open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		onMain(func() {
			if !s.addProject.open {
				return
			}
			s.addProject.target = filepath.Clean(paths[0])
			if s.addProject.phase == clonePick {
				s.addProject.phase = cloneURL
			}
			s.invalidate()
		})
	}()
}

// startClone runs git clone in the background, streaming log and percentage to
// the dialog, then adds the result as a root and selects it.
func (s *settings) startClone() {
	d := &s.addProject
	if d.phase == cloneRunning {
		return
	}
	url := strings.TrimSpace(d.url)
	target := strings.TrimSpace(d.target)
	if url == "" {
		d.phase, d.err = cloneError, s.text("请输入仓库地址")
		s.invalidate()
		return
	}
	if target == "" {
		d.phase, d.err = cloneError, s.text("请选择目标文件夹")
		s.invalidate()
		return
	}
	d.phase, d.percent, d.log, d.err = cloneRunning, -1, nil, ""
	onMain := s.repositoryDispatch()
	go func() {
		destination, err := cloneRepository(context.Background(), target, url, func(line string, percent int) {
			onMain(func() {
				d := &s.addProject
				if !d.open || d.phase != cloneRunning {
					return
				}
				if line != "" {
					d.log = append(d.log, line)
					if len(d.log) > 200 {
						d.log = d.log[len(d.log)-200:]
					}
				}
				if percent >= 0 && percent > d.percent {
					d.percent = percent
				}
				s.invalidate()
			})
		})
		onMain(func() {
			d := &s.addProject
			if err != nil {
				d.phase, d.err = cloneError, s.text("克隆失败：")+err.Error()
				s.invalidate()
				return
			}
			d.phase, d.percent = cloneDone, 100
			s.pendingSelectPath = destination
			if !s.addRoot(destination) {
				s.pendingSelectPath = ""
				if d.err == "" {
					d.err = s.text("仓库已克隆，但无法导入项目。")
				}
			}
			s.invalidate()
		})
	}()
}
