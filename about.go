package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

//go:embed assets/icon.png
var aboutIconPNG []byte

var aboutIcon = sync.OnceValue(func() *ui.Bitmap {
	icon, err := ui.DecodeBitmap(aboutIconPNG)
	if err != nil {
		panic(err)
	}
	return icon
})

type appUpdates struct {
	checking, checked, installing, installed, closed bool
	release                                          *mygo.Update
	err                                              string
	downloaded, total                                int64
	cancel                                           context.CancelFunc
	relaunch                                         func()
}

func (s *settings) showAbout() {
	s.view.Category, s.view.Query = "about", ""
	s.show()
}

func (s *settings) aboutCategory() components.SettingsCategory {
	return components.SettingsCategory{
		ID: "about", Title: s.text("关于"), Section: s.text("应用"), Icon: lucide.Info(),
		Groups: []components.SettingsGroup{
			{ID: "identity", Items: []components.SettingsItem{{
				ID: "app", Title: "MyGit", Keywords: []string{"about", "version", "关于", "版本"}, Content: s.aboutIdentity,
			}}},
			{ID: "updates", Title: s.text("软件更新"), Items: []components.SettingsItem{{
				ID: "update", Title: s.text("检查更新"), Keywords: []string{"update", "download", "install", "更新", "下载", "安装"}, Content: s.aboutUpdate,
			}}},
			{ID: "project", Items: []components.SettingsItem{{
				ID: "project", Title: s.text("开源项目"), Description: "MIT · © 2026 ushaio", Build: func(c *ui.Context) {
					if components.Button(c, "GitHub", components.ButtonSecondary).Clicked() {
						go func() {
							err := mygo.Shell.OpenExternal("https://github.com/ushaio/MyGit")
							if err != nil {
								mygo.RunOnMain(func() {
									if !s.updates.closed {
										s.toast = &ui.Toast{ID: "about-link", Title: s.text("无法打开链接"), Description: err.Error(), Type: components.ToastError}
										s.invalidate()
									}
								})
							}
						}()
					}
				},
			}}},
		},
	}
}

func (s *settings) aboutIdentity(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(4)).Children(func() {
		ui.Image(c, aboutIcon()).Size(t.Space(16), t.Space(16)).Fit(ui.Contain).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
			components.Text(c, "MyGit").FontSize(t.Rem(1.6)).Bold()
			version := mygo.App.Version()
			if version == "" {
				version = s.text("开发版本")
			} else {
				version = "v" + version
			}
			components.Text(c, version+" · "+runtime.GOOS+" / "+runtime.GOARCH).TextColor(t.TextMuted).Wrap()
		})
	})
}

func (s *settings) aboutUpdate(c *ui.Context) {
	t, u := c.Theme(), &s.updates
	ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
		status := s.text("手动检查 MyGit 的新版本。")
		switch {
		case u.installing:
			status = s.text("正在下载并安装…")
		case u.installed:
			status = fmt.Sprintf(s.text("版本 %s 已安装，重启后生效。"), u.release.Version)
		case u.checking:
			status = s.text("正在检查更新…")
		case u.release != nil:
			status = fmt.Sprintf(s.text("发现新版本 %s"), u.release.Version)
		case u.checked:
			status = s.text("当前已是最新版本。")
		}
		components.Text(c, status).Bold().Wrap().FillWidth()
		if u.err != "" {
			components.Text(c, u.err).TextColor(t.Danger).Wrap().FillWidth()
		}
		if u.installing {
			progress := -1.0
			if u.total > 0 {
				progress = float64(u.downloaded) / float64(u.total)
			}
			components.Progress(c, progress).Label(s.text("更新下载进度"))
			if u.total > 0 {
				components.Text(c, fmt.Sprintf("%.1f / %.1f MiB", float64(u.downloaded)/(1<<20), float64(u.total)/(1<<20))).TextColor(t.TextMuted)
			}
			if u.total > 0 && u.downloaded >= u.total {
				components.Text(c, s.text("正在校验并安装，请稍候…")).TextColor(t.TextMuted).Wrap()
			}
		} else {
			ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).Children(func() {
				switch {
				case u.installed:
					if components.Button(c, s.text("重启应用"), components.ButtonPrimary).Clicked() {
						s.requestUpdateRestart()
					}
				case u.release != nil && !u.checking:
					if components.Button(c, s.text("下载并安装"), components.ButtonPrimary).Clicked() {
						s.startUpdateInstall(u.release.Install, s.repositoryDispatch())
					}
				}
				if !u.installed {
					if components.Button(c, s.text("检查更新"), components.ButtonSecondary).Disabled(u.checking || u.installing).Clicked() {
						s.startUpdateCheck(mygo.Updater.Check, s.repositoryDispatch())
					}
				}
			})
		}
		if u.release != nil && u.release.Notes != "" && !u.installing && !u.installed {
			components.Text(c, s.text("更新说明")).Bold()
			ui.Scroll(c).FillWidth().Height(t.Space(32)).Children(func() {
				components.Text(c, u.release.Notes).Wrap().FillWidth().TextColor(t.TextMuted)
			})
		}
	})
}

func (s *settings) startUpdateCheck(check func(context.Context) (*mygo.Update, error), dispatch func(func())) {
	u := &s.updates
	if u.checking || u.installing || u.installed || u.closed {
		return
	}
	u.checking, u.checked, u.err, u.release = true, false, "", nil
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	u.cancel = cancel
	s.invalidate()
	go func() {
		defer cancel()
		release, err := check(ctx)
		dispatch(func() {
			if u.closed {
				return
			}
			u.checking, u.cancel = false, nil
			if err != nil {
				if errors.Is(err, mygo.ErrUpdatesDisabled) {
					u.err = s.text("此构建无法自行更新。请使用已安装的正式版本，并确保安装目录可写。")
				} else {
					u.err = s.text("检查更新失败：") + err.Error()
				}
				s.updateError(s.text("检查更新失败"))
			} else {
				u.checked, u.release = true, release
			}
			s.invalidate()
		})
	}()
}

func (s *settings) startUpdateInstall(install func(context.Context, func(int64, int64)) error, dispatch func(func())) {
	u := &s.updates
	if u.release == nil || u.checking || u.installing || u.installed || u.closed {
		return
	}
	u.installing, u.err, u.downloaded, u.total = true, "", 0, 0
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	u.cancel = cancel
	s.invalidate()
	go func() {
		defer cancel()
		last := time.Time{}
		err := install(ctx, func(downloaded, total int64) {
			if time.Since(last) < 100*time.Millisecond && downloaded != total {
				return
			}
			last = time.Now()
			dispatch(func() {
				if !u.closed && u.installing {
					u.downloaded, u.total = downloaded, total
					s.invalidate()
				}
			})
		})
		dispatch(func() {
			if u.closed {
				return
			}
			u.installing, u.cancel = false, nil
			if err != nil {
				u.err = s.text("安装更新失败：") + err.Error()
				s.updateError(s.text("安装更新失败"))
			} else {
				u.installed = true
			}
			s.invalidate()
		})
	}()
}

func (s *settings) updateError(title string) {
	s.toast = &ui.Toast{ID: "app-update-error", Title: title, Description: s.updates.err, Type: components.ToastError}
}

func (s *settings) closeUpdates() {
	s.updates.closed = true
	if s.updates.cancel != nil {
		s.updates.cancel()
		s.updates.cancel = nil
	}
}

func (s *settings) preventCloseForUpdate() bool {
	if !s.updates.installing || s.sessionEnding {
		return false
	}
	s.toast = &ui.Toast{ID: "app-update-busy", Title: s.text("正在安装更新，请完成后再退出。"), Type: components.ToastError}
	s.invalidate()
	return true
}

func (s *settings) requestUpdateRestart() {
	if !s.updates.installed {
		return
	}
	s.open = false
	if s.askQuit() {
		s.quitConfirm.restart = true
		return
	}
	s.relaunchAfterUpdate()
}

func (s *settings) relaunchAfterUpdate() {
	if s.updates.relaunch != nil {
		s.updates.relaunch()
		return
	}
	go func() {
		mygo.RunOnMain(func() {
			s.quitConfirmed = true
			mygo.App.Relaunch()
		})
	}()
}
