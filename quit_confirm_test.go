package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
)

// Closing asks first by default, naming the terminals the quit would end.
func TestQuitConfirmAsksAndCancels(t *testing.T) {
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	if !s.quitConfirmEnabled() {
		t.Fatal("a fresh install does not ask before quitting")
	}
	s.terminalTabs = map[string][]*terminalTab{"c:\a": {{id: 1}, {id: 2}}}
	s.terminalActive = map[string]int{"c:\a": 0}
	if !s.askQuit() {
		t.Fatal("closing did not open the sheet")
	}
	if !s.quitConfirm.open || s.quitConfirm.count != 2 {
		t.Fatalf("the sheet: %+v", s.quitConfirm)
	}
	// A second close while it shows is the same question, not a second sheet.
	if !s.askQuit() || !s.quitConfirm.open {
		t.Fatal("the open sheet was dropped by a repeated close")
	}
	// Cancelling closes nothing and keeps asking next time.
	s.finishQuit(false)
	if s.quitConfirmed {
		t.Fatal("Cancel let a close through")
	}
	if !s.quitConfirmEnabled() {
		t.Fatal("Cancel turned the question off")
	}
}

// Remembering the choice turns the question off; the general setting turns it
// back on.
func TestQuitConfirmRememberAndRestore(t *testing.T) {
	dir := t.TempDir()
	s := &settings{systemLanguage: "en", statePath: filepath.Join(dir, "state.yaml"), path: filepath.Join(dir, "config.yaml")}
	s.askQuit()
	s.quitConfirm.remember = true
	// The sheet closes the window on Quit; a test window is absent here, so
	// the remembered answer is what this asserts.
	s.finishQuit(true)
	if s.quitConfirmEnabled() {
		t.Fatal("the remembered choice did not turn the question off")
	}
	if s.askQuit() {
		t.Fatal("a turned-off question was asked anyway")
	}
	s.setQuitConfirm(true)
	if !s.quitConfirmEnabled() {
		t.Fatal("the setting did not turn the question back on")
	}
	if !s.askQuit() {
		t.Fatal("the question was not asked again")
	}
}

// The sheet names the running terminals, and its buttons answer it.
func TestQuitConfirmView(t *testing.T) {
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.terminalTabs = map[string][]*terminalTab{"c:\a": {{id: 1}, {id: 2}, {id: 3}}}
	s.terminalActive = map[string]int{"c:\a": 0}
	s.askQuit()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.quitConfirmView(c) })
	}, 720, 460)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Quit MyGit") {
		t.Fatalf("the sheet is not shown: %v", tt.Texts())
	}
	if !tt.HasText("3 terminals are still running; quitting closes them too.") {
		t.Fatalf("the sheet does not name the terminals: %v", tt.Texts())
	}
	if !tt.HasText("Remember my choice; don't ask again") {
		t.Fatalf("the sheet has no remember box: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.quitConfirm.open {
		t.Fatal("the sheet stayed open after Cancel")
	}
	if s.quitConfirmed {
		t.Fatal("Cancel let the app quit")
	}
}

// A session the OS is ending never asks, so a logout or shutdown is not held
// up by a sheet nobody can answer.
func TestQuitConfirmSkipsSessionEnding(t *testing.T) {
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	s.sessionEnding = true
	if s.askQuit() {
		t.Fatal("the shutdown was intercepted by the confirm sheet")
	}
	if s.quitConfirm.open {
		t.Fatal("the sheet opened during a shutdown")
	}
}

// The general settings carry the switch that turns the question back on.
func TestSettingsOffersQuitConfirm(t *testing.T) {
	dir := t.TempDir()
	s := &settings{systemLanguage: "en", path: filepath.Join(dir, "config.yaml"), statePath: filepath.Join(dir, "state.yaml")}
	off := false
	s.values.QuitConfirm = &off
	var general components.SettingsCategory
	for _, category := range s.categories() {
		if category.ID == "general" {
			general = category
		}
	}
	if general.ID == "" {
		t.Fatal("the settings have no General category")
	}
	found := false
	for _, group := range general.Groups {
		for _, item := range group.Items {
			if item.ID == "quitconfirm" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("General has no confirm-before-quitting setting")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			for _, group := range general.Groups {
				for _, item := range group.Items {
					if item.ID == "quitconfirm" && item.Build != nil {
						item.Build(c)
					}
				}
			}
		})
	}, 520, 200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("Confirm before quitting") {
		t.Fatalf("the switch is not shown: %v", tt.Texts())
	}
	track, ok := tt.Find("Confirm before quitting")
	if !ok {
		t.Fatalf("the switch is not findable: %v", tt.Texts())
	}
	// The switch itself toggles; its label beside the track does not.
	tt.ClickAt(track.X+track.W/2, track.Y+track.H/2)
	tt.Frame()
	if !s.quitConfirmEnabled() {
		t.Fatal("clicking the switch did not turn the question back on")
	}
}

// Choosing Quit actually quits: the sheet's answer is taken even though the
// dialog has already cleared its own open flag by then.
func TestQuitConfirmQuitRunsQuit(t *testing.T) {
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	quit := 0
	s.quitFunc = func() { quit++ }
	s.askQuit()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.quitConfirmView(c) })
	}, 720, 460)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("Quit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quit != 1 {
		t.Fatalf("choosing Quit did not quit: %d", quit)
	}
	if s.quitConfirm.open {
		t.Fatal("the sheet stayed open after Quit")
	}
	// A frame built again cannot answer the same question twice.
	tt.Frame()
	if quit != 1 {
		t.Fatalf("the answer was taken again: %d", quit)
	}
	// A fresh close asks a fresh question and answers it once more.
	if !s.askQuit() {
		t.Fatal("the next close did not ask")
	}
	s.finishQuit(true)
	if quit != 2 {
		t.Fatalf("the second question did not quit: %d", quit)
	}
}

// Cancelling does not quit, and the sheet's next appearance still asks.
func TestQuitConfirmCancelDoesNotQuit(t *testing.T) {
	s := &settings{systemLanguage: "en", statePath: filepath.Join(t.TempDir(), "state.yaml")}
	quit := 0
	s.quitFunc = func() { quit++ }
	s.askQuit()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { s.quitConfirmView(c) })
	}, 720, 460)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quit != 0 {
		t.Fatalf("Cancel quit anyway: %d", quit)
	}
	if !s.askQuit() {
		t.Fatal("a cancel stopped the next close from asking")
	}
	s.quitConfirm.remember = true
	s.finishQuit(false)
	if !s.quitConfirmEnabled() {
		t.Fatal("remembering a Cancel turned the question off")
	}
}
