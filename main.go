package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/internal/wails3import"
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
	// Bring an existing Wails workspace over on first run, or on demand with
	// MYGIT_IMPORT_WAILS3=1 (which replaces the current data after backing it up).
	migrateWails3IfNeeded(configDir, home)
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

// migrateWails3IfNeeded imports the earlier Wails build's workspace when this
// is a fresh data directory, or when MYGIT_IMPORT_WAILS3=1 asks for it. It
// never overwrites existing data unless forced, and backs up what it replaces.
func migrateWails3IfNeeded(configDir, home string) {
	legacy := filepath.Join(home, ".mygit-wails3")
	force := os.Getenv("MYGIT_IMPORT_WAILS3") == "1"
	if !force {
		if _, err := os.Stat(filepath.Join(configDir, "config.yaml")); err == nil {
			return
		}
	}
	if _, err := os.Stat(filepath.Join(legacy, "workspace.json")); err != nil {
		return
	}
	report, err := wails3import.Import(legacy, configDir, force)
	if err != nil {
		log.Printf("import Wails workspace: %v", err)
		return
	}
	if report.Skipped {
		return
	}
	log.Printf("imported Wails workspace: %d roots, %d groups, %d drafts", report.Roots, report.Groups, report.Drafts)
	if moved, err := wails3import.MigrateToken(); err == nil && moved {
		log.Printf("migrated the GitHub token to the MyGo keyring service")
	}
}
