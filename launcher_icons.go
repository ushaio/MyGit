package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
)

// appIconSize is the pixel size an application icon is read at: twice the
// menu row's glyph, so it stays sharp on a high-density display.
const appIconSize = 32

// loadAppIcon reads the icon the operating system shows for a program or an
// application bundle, as a PNG. MyGo's shell reads it on the application's
// main thread and waits for it, so this blocks its caller until that thread
// runs: callers load it off the UI thread. Tests replace it.
func loadAppIcon(path string, size int) ([]byte, error) {
	return mygo.Shell.FileIcon(path, size)
}

// launcherIcon is the icon of the program at path, or nil while it loads or
// when it has none. A frame never waits for one: the first frame that asks
// starts the read, and the icon shows from the frame after it arrives, with
// the kind's glyph in the meantime. Each path is read once, failures too.
func (s *settings) launcherIcon(path string) ui.ImageSource {
	if path == "" {
		return nil
	}
	if s.appIcons == nil {
		s.appIcons = make(map[string]ui.ImageSource)
	}
	if icon, ok := s.appIcons[path]; ok {
		return icon
	}
	// A nil entry marks the path as loading, so a later frame does not start
	// the same read again.
	s.appIcons[path] = nil
	load := s.loadIcon
	if load == nil {
		load = loadAppIcon
	}
	onMain := s.repositoryDispatch()
	go func() {
		data, err := load(path, appIconSize)
		if err != nil {
			return
		}
		icon, err := ui.DecodeBitmap(data)
		if err != nil {
			return
		}
		onMain(func() {
			s.appIcons[path] = icon
			s.invalidate()
		})
	}()
	return nil
}

// launcherGlyph draws a launcher's real icon, or its kind's glyph while the
// icon loads or the program has none.
func (s *settings) launcherGlyph(c *ui.Context, path string, glyph func() *ui.SVG, size float32) {
	if icon := s.launcherIcon(path); icon != nil {
		ui.Image(c, icon).Size(size, size).Fit(ui.Contain).Shrink(0)
		return
	}
	components.Icon(c, glyph()).Size(size, size).Shrink(0).TextColor(c.Theme().TextMuted)
}
