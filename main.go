package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
			LeftWidth:    244,
			LeftMinWidth: 184,
			LeftMaxWidth: 440,
			Left:         settings.worktreeSidebar,
			LeftToolbar:  settings.toolbar,
			Content: func(c *ui.Context) {
				settings.welcome(c)
				settings.render(c)
				settings.renderCommands(c)
			},
			ContentTitle: settings.repositoryTitle,
		})
		settings.window = shell.Window()
		settings.restoreShell(shell)
		settings.scanProjects()
		settings.detectLaunchers(mygo.RunOnMain)
		mygo.App.SetMenu(settings.menu())
		shell.Window().OnClose(func(*mygo.CloseEvent) { settings.saveSidebarState() })
		shell.Window().OnClosed(func() {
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
