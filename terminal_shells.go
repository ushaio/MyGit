package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
)

// terminalShell is one shell a terminal can run: the operating system's own
// shells on Windows, the login shells found on other platforms. Type IDs are
// stored in state.yaml, so they must stay stable.
type terminalShell struct {
	ID        string
	Label     string // localized through settings.text
	Command   []string
	Available bool
}

// terminalShellCatalog lists the shells a terminal can run, the preferred one
// first. There is no generic "default" entry: a shortcut always names a
// concrete shell, so the type chooser never shows a placeholder.
var terminalShellCatalog = sync.OnceValue(func() []terminalShell {
	if runtime.GOOS == "windows" {
		return windowsTerminalShells()
	}
	return unixTerminalShells()
})

func windowsTerminalShells() []terminalShell {
	shells := []terminalShell{
		{ID: "powershell", Label: "Windows PowerShell", Command: windowsShellCommand(findWindowsPowerShell(), "-NoLogo")},
		{ID: "pwsh", Label: "PowerShell 7", Command: windowsShellCommand(findPowerShell7(), "-NoLogo")},
		{ID: "cmd", Label: "命令提示符", Command: windowsShellCommand(findCommandPrompt())},
		{ID: "gitbash", Label: "Git Bash", Command: windowsShellCommand(findGitBash(), "--login", "-i")},
		{ID: "wsl", Label: "WSL", Command: windowsShellCommand(findWSL())},
	}
	// Missing shells stay listed, disabled, so a familiar option never
	// vanishes from the chooser.
	for i := range shells {
		shells[i].Available = len(shells[i].Command) > 0
	}
	return shells
}

func unixTerminalShells() []terminalShell {
	shells := make([]terminalShell, 0, 4)
	seen := map[string]bool{}
	add := func(id, label, name string) {
		if id == "" || seen[id] {
			return
		}
		path := executablePath(name)
		if path == "" {
			return
		}
		seen[id] = true
		shells = append(shells, terminalShell{ID: id, Label: label, Command: []string{path, "-l"}, Available: true})
	}
	add("zsh", "Zsh", "zsh")
	add("bash", "Bash", "bash")
	add("fish", "Fish", "fish")
	add("sh", "sh", "sh")
	return shells
}

func windowsShellCommand(path string, args ...string) []string {
	if path == "" {
		return nil
	}
	return append([]string{path}, args...)
}

func executablePath(names ...string) string {
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func firstExistingPath(paths ...string) string {
	for _, path := range paths {
		if path == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

func findCommandPrompt() string {
	if path := firstExistingPath(os.Getenv("COMSPEC")); path != "" {
		return path
	}
	if path := executablePath("cmd.exe"); path != "" {
		return path
	}
	return firstExistingPath(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
}

func findWindowsPowerShell() string {
	if path := executablePath("powershell.exe"); path != "" {
		return path
	}
	return firstExistingPath(filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"))
}

func findPowerShell7() string {
	if path := executablePath("pwsh.exe"); path != "" {
		return path
	}
	var candidates []string
	for _, root := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root != "" {
			candidates = append(candidates, filepath.Join(root, "PowerShell", "7", "pwsh.exe"))
		}
	}
	return firstExistingPath(candidates...)
}

func findGitBash() string {
	var candidates []string
	if git := executablePath("git.exe", "git"); git != "" {
		root := filepath.Dir(filepath.Dir(git))
		candidates = append(candidates,
			filepath.Join(root, "bin", "bash.exe"),
			filepath.Join(root, "usr", "bin", "bash.exe"),
		)
	}
	for _, root := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root != "" {
			candidates = append(candidates, filepath.Join(root, "Git", "bin", "bash.exe"))
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Programs", "Git", "bin", "bash.exe"))
	}
	return firstExistingPath(candidates...)
}

func findWSL() string {
	shell := executablePath("wsl.exe")
	if shell == "" {
		return ""
	}
	// Windows ships wsl.exe even without a distribution. Listing them does not
	// boot one, and the timeout keeps a slow service from stalling the UI.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "--list", "--quiet")
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil || ctx.Err() != nil || !hasWSLDistributions(out) {
		return ""
	}
	return shell
}

// hasWSLDistributions decodes wsl.exe's listings, normally UTF-16LE without a
// byte order mark.
func hasWSLDistributions(output []byte) bool {
	if len(output) == 0 {
		return false
	}
	text := string(output)
	if bytes.Contains(output, []byte{0}) || bytes.HasPrefix(output, []byte{0xff, 0xfe}) {
		units := make([]uint16, len(output)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(output[i*2:])
		}
		text = string(utf16.Decode(units))
	}
	return strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")) != ""
}

// terminalShellByID finds a shell of the catalog, falling back to the first
// installed one for an unknown or missing type.
func terminalShellByID(id string) terminalShell {
	catalog := terminalShellCatalog()
	for _, shell := range catalog {
		if shell.ID == id && shell.Available {
			return shell
		}
	}
	for _, shell := range catalog {
		if shell.Available {
			return shell
		}
	}
	return terminalShell{}
}

// terminalShellAvailable reports whether a type is installed on this machine.
func terminalShellAvailable(id string) bool {
	for _, shell := range terminalShellCatalog() {
		if shell.ID == id {
			return shell.Available
		}
	}
	return false
}

// terminalShellArgs is what a typed preset runs: the shell itself.
func terminalShellArgs(id string) []string {
	return terminalShellByID(id).Command
}

// terminalShellLabel names a type in the current language.
func (s *settings) terminalShellLabel(id string) string {
	shell := terminalShellByID(id)
	if shell.Label == "" {
		return s.text("终端")
	}
	return s.text(shell.Label)
}

// preferredTerminalShell is the type a new shortcut starts with: the first
// shell installed here.
func preferredTerminalShell() string {
	for _, shell := range terminalShellCatalog() {
		if shell.Available {
			return shell.ID
		}
	}
	return ""
}

//go:embed assets/terminals/*.png
var terminalIconFiles embed.FS

var terminalIconSet = sync.OnceValue(func() map[string]ui.ImageSource {
	icons := map[string]ui.ImageSource{}
	for _, id := range []string{"powershell", "pwsh", "cmd", "gitbash", "wsl"} {
		data, err := terminalIconFiles.ReadFile("assets/terminals/" + id + ".png")
		if err != nil {
			continue
		}
		img, err := ui.DecodeBitmap(data)
		if err != nil {
			continue
		}
		icons[id] = img
	}
	return icons
})

// terminalTypeIcon is the real icon of a terminal type: the executable's own
// icon on Windows. A type without an icon leaves the caller's glyph.
func terminalTypeIcon(id string) ui.ImageSource {
	return terminalIconSet()[id]
}

// terminalTypeGlyph draws a type's real icon, or the terminal glyph while a
// type has none.
func (s *settings) terminalTypeGlyph(c *ui.Context, id string, size float32, color ui.Color) {
	if img := terminalTypeIcon(id); img != nil {
		ui.Image(c, img).Size(size, size).Fit(ui.Contain).Shrink(0)
		return
	}
	components.Icon(c, lucide.SquareTerminal()).Size(size, size).Shrink(0).TextColor(color)
}
