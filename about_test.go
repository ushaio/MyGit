package main

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	appTheme "mygit/kit/theme"
)

func updateTestQueue(t *testing.T) (func(func()), func()) {
	t.Helper()
	queue := make(chan func(), 32)
	return func(fn func()) { queue <- fn }, func() {
		t.Helper()
		select {
		case fn := <-queue:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("update did not return to the UI thread")
		}
	}
}

func TestAboutSettingsNavigation(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN", open: true}
	page := ui.NewTester(s.render, 1240, 820)
	if err := page.Click("关于"); err != nil {
		t.Fatal(err)
	}
	if s.view.Category != "about" || !page.HasText("MyGit") || !page.HasText("检查更新") {
		t.Fatal("About page missing", page.Texts())
	}
	s.view.Query = "update"
	page.Frame()
	if !page.HasText("检查更新") {
		t.Fatal("update settings cannot be searched")
	}
}

func TestAppUpdateCheckAndRetry(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN"}
	dispatch, apply := updateTestQueue(t)
	reply := make(chan error, 1)
	check := func(ctx context.Context) (*mygo.Update, error) {
		if _, ok := ctx.Deadline(); !ok {
			return nil, errors.New("check has no timeout")
		}
		return nil, <-reply
	}
	s.startUpdateCheck(check, dispatch)
	s.startUpdateCheck(func(context.Context) (*mygo.Update, error) { panic("duplicate check") }, dispatch)
	if !s.updates.checking {
		t.Fatal("no immediate busy state")
	}
	reply <- errors.New("network failed")
	apply()
	if s.updates.checking || s.updates.err == "" || s.updates.checked || s.toast == nil {
		t.Fatalf("failed check looked successful: %+v", s.updates)
	}
	s.startUpdateCheck(func(context.Context) (*mygo.Update, error) {
		return &mygo.Update{Version: "0.6.0", Notes: "New release"}, nil
	}, dispatch)
	apply()
	if !s.updates.checked || s.updates.err != "" || s.updates.release.Version != "0.6.0" {
		t.Fatalf("retry did not show new version: %+v", s.updates)
	}
	s.startUpdateCheck(func(context.Context) (*mygo.Update, error) { return nil, nil }, dispatch)
	apply()
	if !s.updates.checked || s.updates.release != nil || s.updates.err != "" {
		t.Fatalf("latest version retained old release: %+v", s.updates)
	}
}

func TestAppUpdateInstallProgressFailureAndRetry(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN"}
	s.updates.release = &mygo.Update{Version: "0.6.0"}
	dispatch, apply := updateTestQueue(t)
	reply := make(chan error, 1)
	install := func(ctx context.Context, progress func(int64, int64)) error {
		progress(5, 10)
		return <-reply
	}
	s.startUpdateInstall(install, dispatch)
	s.startUpdateInstall(func(context.Context, func(int64, int64)) error { panic("duplicate install") }, dispatch)
	s.startUpdateCheck(func(context.Context) (*mygo.Update, error) { panic("check during install") }, dispatch)
	apply()
	if !s.updates.installing || s.updates.downloaded != 5 || s.updates.total != 10 || !s.preventCloseForUpdate() {
		t.Fatalf("progress or close guard missing: %+v", s.updates)
	}
	reply <- errors.New("signature mismatch")
	apply()
	if s.updates.installed || s.updates.err == "" || s.updates.release == nil || s.preventCloseForUpdate() {
		t.Fatalf("failed install was not retryable: %+v", s.updates)
	}
	s.startUpdateInstall(func(context.Context, func(int64, int64)) error { return nil }, dispatch)
	apply()
	if !s.updates.installed || s.updates.installing || s.updates.err != "" {
		t.Fatalf("successful install not ready to restart: %+v", s.updates)
	}
	s.startUpdateInstall(func(context.Context, func(int64, int64)) error { panic("install after success") }, dispatch)
	s.startUpdateCheck(func(context.Context) (*mygo.Update, error) { panic("check after success") }, dispatch)
}

func TestAppUpdateCloseCancelsAndIgnoresLateResult(t *testing.T) {
	s := &settings{}
	dispatch, apply := updateTestQueue(t)
	cancelled := make(chan struct{})
	s.startUpdateCheck(func(ctx context.Context) (*mygo.Update, error) {
		<-ctx.Done()
		close(cancelled)
		return &mygo.Update{Version: "9.0.0"}, nil
	}, dispatch)
	s.closeUpdates()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("window close did not cancel check")
	}
	apply()
	if s.updates.release != nil || s.toast != nil {
		t.Fatal("late result updated closed UI")
	}
}

func TestAppUpdateRestartConfirmation(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN", open: true}
	s.view.Category = "about"
	restarts := 0
	s.updates.relaunch = func() { restarts++ }
	s.requestUpdateRestart()
	if restarts != 0 || s.quitConfirm.open {
		t.Fatal("restart offered before installation")
	}
	s.updates.installed = true
	s.updates.release = &mygo.Update{Version: "0.6.0"}
	s.requestUpdateRestart()
	if !s.quitConfirm.open || !s.quitConfirm.restart {
		t.Fatal("restart did not ask before closing terminals")
	}
	page := ui.NewTester(func(c *ui.Context) { s.quitConfirmView(c); s.render(c) }, 960, 640)
	if err := page.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if restarts != 0 {
		t.Fatal("cancel restarted app")
	}
	s.requestUpdateRestart()
	page.Frame()
	if err := page.Click("重启"); err != nil {
		t.Fatal(err)
	}
	if restarts != 1 {
		t.Fatalf("confirmed restart count: %d", restarts)
	}
	no := false
	s.values.QuitConfirm = &no
	s.requestUpdateRestart()
	if restarts != 2 {
		t.Fatal("disabled confirmation prevented restart")
	}
}

func TestAboutUpdateLayouts(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en"} {
		for _, width := range []int{960, 1240} {
			for _, state := range []string{"idle", "checking", "latest", "available", "downloading", "failed", "installed"} {
				t.Run(fmt.Sprintf("%s-%d-%s", lang, width, state), func(t *testing.T) {
					s := &settings{systemLanguage: lang, open: true}
					s.view.Category = "about"
					s.updates.checked = state != "idle" && state != "checking"
					s.updates.checking = state == "checking"
					if state == "available" || state == "downloading" || state == "failed" || state == "installed" {
						s.updates.release = &mygo.Update{Version: "0.6.0", Notes: "Improved Git workflow.\n新增功能与问题修复。"}
					}
					s.updates.installing = state == "downloading"
					s.updates.downloaded, s.updates.total = 32<<20, 64<<20
					s.updates.installed = state == "installed"
					if state == "failed" {
						s.updates.err = "signature verification failed"
					}
					height := 820
					if width == 960 {
						height = 640
					}
					page := ui.NewTester(func(c *ui.Context) { c.SetTheme(appTheme.Palette(width == 960)); s.render(c) }, width, height)
					page.SetPreferences(ui.Preferences{ReduceMotion: true})
					label := s.text("检查更新")
					if state == "available" || state == "failed" {
						label = s.text("下载并安装")
					}
					if state == "installed" {
						label = s.text("重启应用")
					}
					if state != "downloading" {
						button, ok := page.Find(label)
						panel, _ := page.Find(s.text("设置"))
						if !ok || button.W <= 0 || button.X < panel.X || button.X+button.W > panel.X+panel.W+1 || button.Y+button.H > panel.Y+panel.H+1 {
							t.Fatalf("action outside settings: %+v / %+v, %v", button, panel, page.Texts())
						}
					}
					if out := os.Getenv("MYGIT_ABOUT_REVIEW_OUT"); out != "" {
						if err := os.MkdirAll(out, 0755); err != nil {
							t.Fatal(err)
						}
						file, err := os.Create(filepath.Join(out, fmt.Sprintf("%s-%d-%s.png", lang, width, state)))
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
	}
}
