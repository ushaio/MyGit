package main

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// quitConfirmDialog asks before the app exits. Closing the window asks it too:
// a running dev server or agent in a terminal is easy to end by accident, and
// the sheet says how many terminals would go with it.
type quitConfirmDialog struct {
	open    bool
	restart bool
	// remember turns the question off for the next closes.
	remember bool
	// count is how many terminals are running, so the sheet can say what the
	// quit would end.
	count int
	// handled records that the answer was taken, so a frame that still builds
	// the sheet cannot answer it twice.
	handled bool
}

// quitConfirmEnabled reports whether closing asks first. The preference starts
// unset, which asks.
func (s *settings) quitConfirmEnabled() bool {
	return s.values.QuitConfirm == nil || *s.values.QuitConfirm
}

// setQuitConfirm stores whether closing asks first.
func (s *settings) setQuitConfirm(enabled bool) {
	next := s.values
	next.QuitConfirm = &enabled
	if s.save(next) && s.window != nil {
		s.window.Invalidate()
	}
}

// askQuit opens the confirm sheet instead of closing. It reports whether the
// close was intercepted; a false answer lets the window close as usual. A
// session the OS is ending is never asked about: the OS has already decided
// and there is nobody left to answer.
func (s *settings) askQuit() bool {
	if s.sessionEnding || !s.quitConfirmEnabled() {
		return false
	}
	if s.quitConfirm.open {
		// A second close while the sheet shows is the same question.
		return true
	}
	s.quitConfirm = quitConfirmDialog{open: true, count: s.openTerminalCount()}
	s.invalidate()
	return true
}

// finishQuit answers the sheet: quitting closes the app for real, and a
// remembered answer stops the question next time. Cancelling keeps asking, as
// a "remember" ticked before choosing Cancel says nothing about the choice.
// It runs after the sheet's own open flag is already false, so that flag cannot
// guard the call: a separate one marks the answer as taken.
func (s *settings) finishQuit(quit bool) {
	d := &s.quitConfirm
	if d.handled {
		return
	}
	d.handled = true
	remember := d.remember
	d.remember, d.count = false, 0
	if !quit {
		s.invalidate()
		return
	}
	if remember {
		s.setQuitConfirm(false)
	}
	if d.restart {
		s.relaunchAfterUpdate()
		return
	}
	s.quitApp()
}

// quitApp closes the window, which ends the app: its OnClose records the
// session and the OnClosed hook quits. The close is posted from a fresh
// goroutine so it runs after the frame that answered the sheet has finished,
// since the sheet is answered from inside a build and a window must not be torn
// down while it is being drawn.
func (s *settings) quitApp() {
	if s.quitFunc != nil {
		s.quitFunc()
		return
	}
	window := s.window
	if window == nil {
		return
	}
	go func() {
		mygo.RunOnMain(func() {
			// The close that follows is the one the user already answered.
			s.quitConfirmed = true
			window.Close()
		})
	}()
}

// quitConfirmView is the sheet asking whether to exit.
func (s *settings) quitConfirmView(c *ui.Context) {
	d := &s.quitConfirm
	if !d.open {
		return
	}
	quit := false
	title, action := s.text("退出 MyGit"), s.text("退出")
	if d.restart {
		title, action = s.text("重启 MyGit"), s.text("重启")
	}
	ui.Box(c).Key("quit-confirm-dialog").Absolute().Children(func() {
		components.Dialog(c, &d.open, components.DialogOptions{Label: title}, func(panel ui.Element) {
			t := c.Theme()
			panel.Width(t.Space(96))
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				components.Icon(c, lucide.LogOut()).Size(t.Space(5), t.Space(5)).Shrink(0).TextColor(t.TextMuted)
				components.Text(c, title).Bold().FontSize(t.Rem(1.1))
			})
			// Naming what the quit ends is the point of asking: a dev server
			// or an agent in a terminal dies with the app.
			message := s.text("确定要退出 MyGit 吗？")
			if d.count > 0 {
				message = fmt.Sprintf(s.text("还有 %d 个终端在运行，退出会一并关闭它们。"), d.count)
			}
			if d.restart {
				message = s.text("重启应用以使用新版本。")
				if d.count > 0 {
					message = fmt.Sprintf(s.text("还有 %d 个终端在运行，重启会一并关闭它们。"), d.count)
				}
			}
			components.Text(c, message).FontSize(12).Wrap().FillWidth().TextColor(t.TextMuted)
			components.Checkbox(c, &d.remember, s.text("记住我的选择，下次不再询问"))
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(t.Space(2)).Children(func() {
				if components.Button(c, s.text("取消"), components.ButtonSecondary).Clicked() {
					quit = false
					d.open = false
				}
				if components.Button(c, action, components.ButtonPrimary).Clicked() {
					quit = true
					d.open = false
				}
			})
		})
	})
	if !d.open {
		s.finishQuit(quit)
	}
}
