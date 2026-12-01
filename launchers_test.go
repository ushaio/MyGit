package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygit/launchers"
)

// The split control's halves join with square corners in the middle, so the
// two read as one button, and keep the outer edge round.
func TestSplitControlCorners(t *testing.T) {
	tl, tr, br, bl := splitRadius(4, true)
	if tl != 4 || bl != 4 || tr != 0 || br != 0 {
		t.Fatalf("left half corners: %v %v %v %v", tl, tr, br, bl)
	}
	tl, tr, br, bl = splitRadius(4, false)
	if tr != 4 || br != 4 || tl != 0 || bl != 0 {
		t.Fatalf("right half corners: %v %v %v %v", tl, tr, br, bl)
	}
}

// Every "open in" method carries the program whose icon it shows, so the list
// can draw the real application icon rather than a generic glyph.
func TestOpenMethodsCarryProgramIcons(t *testing.T) {
	s := &settings{systemLanguage: "en", installed: []launchers.Installed{
		{Launcher: launchers.Launcher{ID: "explorer", Name: "File Explorer", Kind: launchers.Files}, Path: `C:\Windows\explorer.exe`},
		{Launcher: launchers.Launcher{ID: "windows-terminal", Name: "Windows Terminal", Kind: launchers.Terminal}, Path: `C:\Windows\System32\wt.exe`},
		{Launcher: launchers.Launcher{ID: "vscode", Name: "Visual Studio Code", Kind: launchers.Editor}, Path: `C:\Program Files\Microsoft VS Code\Code.exe`},
	}}
	dir := t.TempDir()
	methods := s.openMethodDefs(dir)
	want := map[string]string{
		"folder":   `C:\Windows\explorer.exe`,
		"terminal": `C:\Windows\System32\wt.exe`,
		"code":     `C:\Program Files\Microsoft VS Code\Code.exe`,
	}
	for id, path := range want {
		if got := openMethodPath(methods, id); got != path {
			t.Fatalf("%s icon program: %q want %q", id, got, path)
		}
	}
	// The browser is the app's own, so it keeps its glyph.
	if got := openMethodPath(methods, "browser"); got != "" {
		t.Fatalf("the browser should have no program: %q", got)
	}
}

// The list opens under the chevron and names every method.
func TestOpenMenuOpens(t *testing.T) {
	s := &settings{systemLanguage: "en", installed: []launchers.Installed{
		{Launcher: launchers.Launcher{ID: "explorer", Name: "File Explorer", Kind: launchers.Files}, Path: `C:\Windows\explorer.exe`},
	}, loadIcon: func(string, int) ([]byte, error) { return nil, os.ErrNotExist }}
	dir := t.TempDir()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Justify(ui.End).Children(func() { s.openSplitButton(c, dir) })
	}, 700, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if s.openMenuOpen {
		t.Fatal("the list starts open")
	}
	if err := tt.Click("Choose how to open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.openMenuOpen {
		t.Fatalf("the chevron did not open the list: %v", tt.Texts())
	}
	if !tt.HasText("Open in File Explorer") {
		t.Fatalf("the list does not name its methods: %v", tt.Texts())
	}
	// The panel stays inside the window: no row reaches past its edge.
	for _, text := range []string{"Open in File Explorer", "Open in Browser (Not installed)"} {
		rect, ok := tt.Find(text)
		if !ok {
			continue
		}
		if rect.X < 0 || rect.X+rect.W > 700 {
			t.Fatalf("%q spills past the window: %+v", text, rect)
		}
	}
}

// A launcher's icon is read from the real program once, and drawn in place of
// the kind's glyph from the frame after it arrives.
func TestLauncherIconLoadsOnce(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "icon.png")
	fixturePNG, err := base64.StdEncoding.DecodeString(fixturePNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, fixturePNG, 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := &settings{systemLanguage: "en", installed: []launchers.Installed{
		{Launcher: launchers.Launcher{ID: "explorer", Name: "File Explorer", Kind: launchers.Files}, Path: `C:\Windows\explorer.exe`},
	}}
	s.repo.dispatch = func(fn func()) { fn() }
	s.loadIcon = func(path string, size int) ([]byte, error) {
		calls++
		if path != `C:\Windows\explorer.exe` {
			t.Fatalf("read %q", path)
		}
		return os.ReadFile(fixture)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() { s.openSplitButton(c, dir) })
	}, 700, 300)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if calls != 1 {
		t.Fatalf("the icon was read %d times in the first frame", calls)
	}
	// Frames after the read keep using the cache instead of reading again.
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if calls != 1 {
		t.Fatalf("the icon was read %d times", calls)
	}
	// The read runs off the UI thread, so wait for it rather than assume one
	// frame was enough.
	deadline := time.Now().Add(5 * time.Second)
	for s.appIcons[`C:\Windows\explorer.exe`] == nil && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if s.appIcons[`C:\Windows\explorer.exe`] == nil {
		t.Fatal("the icon never arrived")
	}
	if calls != 1 {
		t.Fatalf("the icon was read %d times", calls)
	}
}

// The list is drawn in the window, so it never spills past the window's edge
// as the system menu did: a narrow window keeps every row inside it.
func TestOpenMenuStaysInWindow(t *testing.T) {
	s := &settings{systemLanguage: "en", installed: []launchers.Installed{
		{Launcher: launchers.Launcher{ID: "explorer", Name: "File Explorer", Kind: launchers.Files}, Path: `C:\Windows\explorer.exe`},
	}, loadIcon: func(string, int) ([]byte, error) { return nil, os.ErrNotExist }}
	const width, height = 320, 400
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Justify(ui.End).Children(func() { s.openSplitButton(c, t.TempDir()) })
	}, width, height)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("Choose how to open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"Open in Browser (Not installed)", "Open in File Explorer", "Open in Terminal (Not installed)", "Open in VS Code (Not installed)"} {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%q is not drawn: %v", label, tt.Texts())
		}
		if rect.X < 0 || rect.X+rect.W > width || rect.Y+rect.H > height {
			t.Fatalf("%q spills past the %dx%d window: %+v", label, width, height, rect)
		}
	}
}

// fixturePNGBase64 is a 32×32 application icon, for the tests that draw one.
const fixturePNGBase64 = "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"
