package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"mygit/kit/sidebar"
	"mygit/kit/theme"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	configDir := filepath.Join(home, ".mygit")
	if dir := strings.TrimSpace(os.Getenv("MYGIT_DATA_DIR")); dir != "" {
		configDir = dir
	}
	if err := os.MkdirAll(configDir, 0700); err != nil {
		log.Fatal(err)
	}
	mygo.App.SetPath(mygo.PathUserData, configDir)
	mygo.App.SetName("MyGit")
	mygo.App.WhenReady(func() {
		settings := newSettings(configDir)
		// MyGo restores and saves the window's bounds through the store.
		mygo.App.SetWindowStateStore(windowStateStore{settings})
		shell := sidebar.NewShell(sidebar.ShellOptions{
			Title:        "MyGit",
			Theme:        theme.Default,
			StateKey:     mainWindowStateKey,
			Width:        1240,
			Height:       820,
			MinWidth:     960,
			MinHeight:    640,
			LeftWidth:    212,
			LeftMinWidth: 184,
			LeftMaxWidth: 440,
			Left:         settings.worktreeSidebar,
			LeftToolbar:  settings.toolbar,
			Content:      settings.rootContent,
			ContentTitle: settings.repositoryTitle,
		})
		settings.window = shell.Window()
		settings.restoreShell(shell)
		settings.scanProjects()
		settings.detectLaunchers(mygo.RunOnMain)
		mygo.App.SetMenu(settings.menu())
		// Coming back to the window is the moment a repository cloned in
		// another app becomes visible, so look again then. The scan is cheap
		// and debounced; it also keeps a focus storm from scanning twice.
		shell.Window().OnFocus(settings.rescanOnFocus)
		// A session the OS ends takes the app down whatever the sheet says, so
		// the close that follows must not ask.
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if e.SessionEnding {
				settings.sessionEnding = true
			}
		})
		shell.Window().OnClose(func(e *mygo.CloseEvent) {
			if settings.preventCloseForUpdate() {
				e.PreventDefault()
				return
			}
			// Closing the window quits the app, so it asks first unless the
			// user turned the question off; the sheet closes the window again
			// once answered.
			if !settings.quitConfirmed && settings.askQuit() {
				e.PreventDefault()
				return
			}
			settings.quitConfirmed = false
			// The open terminals are recorded before the state is written, so
			// the next launch can offer to start them again.
			settings.rememberTerminalSessions()
			settings.saveSidebarState()
		})
		shell.Window().OnClosed(func() {
			settings.closeUpdates()
			if settings.projectImport != nil {
				settings.projectImport.cancel()
				settings.projectImport = nil
			}
			settings.cancelWorktrees()
			if settings.repo.view != nil {
				settings.repo.view.Close()
			}
			settings.scanVersion++
			if settings.scanCancel != nil {
				settings.scanCancel()
			}
			settings.closeTerminals()
			mygo.App.Quit()
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
