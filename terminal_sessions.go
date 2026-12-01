package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
)

// terminalSession is one terminal that was open when the app closed: the
// repository it belonged to, the shortcut it ran, and whether it was the shown
// one. The next launch turns these back into running terminals instead of
// making the user reopen every shortcut by hand.
type terminalSession struct {
	Key    string         `yaml:"key"`
	Preset terminalPreset `yaml:"preset"`
	Active bool           `yaml:"active,omitempty"`
}

// terminalRestoreDialog asks whether the terminals of the last session should
// run again.
type terminalRestoreDialog struct {
	open     bool
	sessions []*terminalSession
	// handled guards the one-shot answer: the sheet can close by its own
	// buttons, a backdrop click or Escape, and only the first close counts.
	handled bool
}

// snapshotTerminalSessions records every open terminal, ordered by repository
// and tab, so a restart puts them back in the same place.
func (s *settings) snapshotTerminalSessions() []*terminalSession {
	if len(s.terminalTabs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(s.terminalTabs))
	for key := range s.terminalTabs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var sessions []*terminalSession
	for _, key := range keys {
		tabs := s.terminalTabs[key]
		active := s.terminalActiveIndex(key)
		for index, tab := range tabs {
			sessions = append(sessions, &terminalSession{
				Key:    key,
				Preset: tab.preset,
				Active: index == active,
			})
		}
	}
	return sessions
}

// rememberTerminalSessions records the open terminals for the next launch. A
// question still on screen keeps its list instead: closing the app without
// answering leaves the terminals unasked about, not forgotten.
func (s *settings) rememberTerminalSessions() {
	if s.statePath == "" {
		return
	}
	if s.terminalRestore.open && !s.terminalRestore.handled && len(s.state.TerminalSessions) > 0 {
		return
	}
	s.state.TerminalSessions = s.snapshotTerminalSessions()
	if s.content == contentTerminal && len(s.state.TerminalSessions) > 0 {
		s.state.TerminalPage = true
	} else {
		s.state.TerminalPage = false
	}
}

// offerTerminalRestore offers the terminals of the last session once the
// project scan has run, so their repositories are known. Sessions whose folder
// is gone are dropped instead of asked about.
func (s *settings) offerTerminalRestore() {
	pending := s.pendingTerminals
	s.pendingTerminals = nil
	live := make([]*terminalSession, 0, len(pending))
	for _, session := range pending {
		if session == nil || session.Key == "" {
			continue
		}
		if info, err := os.Stat(session.Key); err != nil || !info.IsDir() {
			continue
		}
		live = append(live, session)
	}
	if len(live) == 0 {
		// Nothing to offer: the remembered list has served its purpose.
		if len(pending) > 0 {
			s.state.TerminalSessions = nil
			s.state.TerminalPage = false
			s.saveSidebarState()
		}
		return
	}
	s.terminalRestore = terminalRestoreDialog{open: true, sessions: live}
	s.invalidate()
}

// finishTerminalRestore answers the offer once: it starts the remembered
// terminals, or forgets them, and clears the list either way so the question is
// asked only about the last close.
func (s *settings) finishTerminalRestore(restore bool) {
	d := &s.terminalRestore
	if d.handled {
		return
	}
	sessions := d.sessions
	// The answer stays in place after the sheet clears, so a later frame
	// cannot answer a second time.
	*d = terminalRestoreDialog{handled: true}
	page := s.pendingTerminalPage && restore
	s.pendingTerminalPage = false
	s.state.TerminalSessions = nil
	s.state.TerminalPage = false
	if restore {
		s.restoreTerminalSessions(sessions, page)
	}
	s.saveSidebarState()
	s.invalidate()
}

// restoreTerminalSessions starts the terminals recorded at close, skipping the
// ones whose folder no longer exists. With page set, the terminal page shows
// again when the selected repository has one of them.
func (s *settings) restoreTerminalSessions(sessions []*terminalSession, page bool) {
	if len(sessions) == 0 {
		return
	}
	s.ensureTerminalMaps()
	active := make(map[string]int, len(sessions))
	touched := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		if session == nil || session.Key == "" {
			continue
		}
		preset := session.Preset
		dir := preset.Dir
		if dir == "" {
			dir = session.Key
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		tab := s.newTerminalTab(preset, dir)
		if tab == nil {
			continue
		}
		s.terminalTabs[session.Key] = append(s.terminalTabs[session.Key], tab)
		touched[session.Key] = true
		if session.Active {
			active[session.Key] = len(s.terminalTabs[session.Key]) - 1
		}
	}
	for key := range touched {
		index, ok := active[key]
		if !ok || index < 0 || index >= len(s.terminalTabs[key]) {
			index = 0
		}
		s.terminalActive[key] = index
	}
	if !page || s.content == contentTerminal {
		return
	}
	if dir := s.terminalDir(); dir != "" && touched[terminalKey(dir)] {
		s.content = contentTerminal
	}
}

// terminalRestoreView is the sheet asking whether the last session's terminals
// should run again.
func (s *settings) terminalRestoreView(c *ui.Context) {
	d := &s.terminalRestore
	if !d.open {
		return
	}
	restore := false
	ui.Box(c).Key("terminal-restore-dialog").Absolute().Children(func() {
		components.Dialog(c, &d.open, components.DialogOptions{Label: s.text("恢复终端")}, func(panel ui.Element) {
			t := c.Theme()
			panel.Width(t.Space(104))
			components.Text(c, s.text("恢复终端")).Bold().FontSize(t.Rem(1.1))
			components.Text(c, fmt.Sprintf(s.text("上次关闭时有 %d 个终端，是否重新打开？"), len(d.sessions))).
				FontSize(12).Wrap().TextColor(t.TextMuted)
			// The list names what will start, so the answer is informed rather
			// than a blind yes. With several repositories involved, each row
			// also says which one it belongs to.
			several := false
			for _, session := range d.sessions {
				if session.Key != d.sessions[0].Key {
					several = true
					break
				}
			}
			list := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().
				Shrink(0).MaxHeight(t.Space(40))
			list.Children(func() {
				ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Children(func() {
					for _, session := range d.sessions {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
							s.terminalTypeGlyph(c, session.Preset.Type, 14, t.TextMuted)
							components.Text(c, s.terminalName(session.Preset)).FontSize(12).
								SingleLine().Ellipsis("…").Shrink(0).TextColor(t.Text)
							detail := session.Preset.Command
							if detail == "" {
								detail = filepath.Base(session.Key)
							}
							components.Text(c, detail).FontSize(11).SingleLine().Ellipsis("…").
								Grow(1).MinWidth(0).TextColor(t.TextMuted)
							if several {
								components.Text(c, filepath.Base(session.Key)).FontSize(11).
									SingleLine().Ellipsis("…").Shrink(1).MaxWidth(t.Space(28)).
									TextColor(t.TextMuted.Alpha(.8))
							}
						})
					}
				})
			})
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(t.Space(2)).Children(func() {
				if components.Button(c, s.text("不恢复"), components.ButtonSecondary).Clicked() {
					restore = false
					d.open = false
				}
				if components.Button(c, s.text("恢复"), components.ButtonPrimary).Clicked() {
					restore = true
					d.open = false
				}
			})
		})
	})
	if !d.open {
		s.finishTerminalRestore(restore)
	}
}
