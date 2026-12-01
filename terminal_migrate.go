package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// The Wails build (mygit-wails3) kept its terminal shortcuts in
// terminal-commands.json. This app reads that file once, to carry the
// shortcuts and their shells over, and never asks the old app for anything at
// runtime. Nothing in the old app's project is modified.
type wailsTerminalEntry struct {
	Label   string `json:"Label"`
	Command string `json:"Command"`
	Profile string `json:"Profile"`
	Path    string `json:"Path"`
}

type wailsTerminalCommands struct {
	Common   []wailsTerminalEntry            `json:"Common"`
	Projects map[string][]wailsTerminalEntry `json:"Projects"`
}

// wailsDataDir is where the earlier Wails build stored its workspace.
func wailsDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("MYGIT_WAILS3_DATA_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".mygit-wails3")
}

// migrateWailsTerminals merges the Wails build's terminal shortcuts into the
// saved state once. A shortcut already present under the same name keeps its
// own fields; only a missing terminal type, command or directory is filled.
func (s *settings) migrateWailsTerminals() {
	if s.state.TerminalImported || s.statePath == "" {
		return
	}
	dir := wailsDataDir()
	if dir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(dir, "terminal-commands.json"))
	if err != nil {
		return
	}
	var commands wailsTerminalCommands
	if err := json.Unmarshal(raw, &commands); err != nil {
		return
	}
	for _, entry := range commands.Common {
		s.state.TerminalCommon = mergeWailsTerminal(s.state.TerminalCommon, entry)
	}
	if len(commands.Projects) > 0 {
		if s.state.TerminalPresets == nil {
			s.state.TerminalPresets = make(map[string][]*terminalPreset)
		}
		for project, entries := range commands.Projects {
			key := terminalKey(project)
			list := s.state.TerminalPresets[key]
			for _, entry := range entries {
				list = mergeWailsTerminal(list, entry)
			}
			s.state.TerminalPresets[key] = list
		}
	}
	s.state.TerminalImported = true
	_ = s.saveSidebarState()
}

// mergeWailsTerminal adds a shortcut, or fills the gaps of one of the same
// name. It reports the list to store.
func mergeWailsTerminal(list []*terminalPreset, entry wailsTerminalEntry) []*terminalPreset {
	for _, preset := range list {
		if preset.Name != entry.Label {
			continue
		}
		if preset.Type == "" && entry.Profile != "" {
			preset.Type = entry.Profile
		}
		if preset.Command == "" {
			preset.Command = entry.Command
		}
		if preset.Dir == "" && entry.Path != "" {
			preset.Dir = filepath.Clean(entry.Path)
		}
		return list
	}
	preset := &terminalPreset{
		Name:    entry.Label,
		Type:    entry.Profile,
		Command: entry.Command,
	}
	if entry.Path != "" {
		preset.Dir = filepath.Clean(entry.Path)
	}
	return append(list, preset)
}
