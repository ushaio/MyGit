// Command importwails imports the workspace of the earlier Wails build
// (mygit-wails3) into the MyGo build's data directory.
//
//	go run ./cmd/importwails                 # ~/.mygit-wails3 → ~/.mygit
//	go run ./cmd/importwails -from DIR -to DIR -force=false
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"mygit/internal/wails3import"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	from := flag.String("from", filepath.Join(home, ".mygit-wails3"), "Wails build data directory")
	to := flag.String("to", filepath.Join(home, ".mygit"), "MyGo build data directory")
	force := flag.Bool("force", true, "replace existing config.yaml/state.yaml (backed up first)")
	token := flag.Bool("token", true, "migrate the GitHub token from the system keyring")
	flag.Parse()

	report, err := wails3import.Import(*from, *to, *force)
	if err != nil {
		fmt.Fprintln(os.Stderr, "import failed:", err)
		os.Exit(1)
	}
	if report.Skipped {
		fmt.Println("target already has config.yaml; nothing written (pass -force to replace)")
		return
	}
	for _, bak := range report.Backups {
		fmt.Println("backed up:", bak)
	}
	fmt.Printf("imported %d roots, %d groups, %d drafts, %d terminal presets\n",
		report.Roots, report.Groups, report.Drafts, report.Presets)
	if *token {
		moved, err := wails3import.MigrateToken()
		switch {
		case err != nil:
			fmt.Println("token migration skipped:", err)
		case moved:
			fmt.Println("migrated GitHub token to the new keyring service")
		default:
			fmt.Println("no GitHub token to migrate")
		}
	}
	fmt.Println("done:", *to)
}
