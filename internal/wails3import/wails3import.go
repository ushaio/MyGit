// Package wails3import converts the workspace of the earlier Wails build
// (mygit-wails3) into the data files of the MyGo build.
//
// The Wails app stored one workspace.json holding the sidebar tree, groups,
// selections, drafts and preferences. The MyGo app splits that into
// config.yaml (preferences) and state.yaml (sidebar and view state), with a
// different shape: cached trees keyed by their root, groups keyed by the
// shared sidebar scope, and Git view state under gitView. Import maps one to
// the other and never asks the Wails app for anything at runtime.
package wails3import

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"go.yaml.in/yaml/v3"
)

// workspace mirrors the Wails State JSON (its struct has no json tags, so the
// keys are the Go field names).
type workspace struct {
	Version     int                 `json:"Version"`
	Roots       []string            `json:"Roots"`
	Trees       []*node             `json:"Trees"`
	Groups      []group             `json:"Groups"`
	Selected    string              `json:"Selected"`
	Worktrees   map[string]string   `json:"Worktrees"`
	Drafts      map[string]string   `json:"Drafts"`
	PinnedRefs  map[string][]string `json:"PinnedRefs"`
	AutoFetch   map[string][]string `json:"AutoFetch"`
	Preferences preferences         `json:"Preferences"`
}

type node struct {
	Path       string   `json:"Path"`
	Repository bool     `json:"Repository"`
	Bare       bool     `json:"Bare"`
	Open       bool     `json:"Open"`
	Missing    bool     `json:"Missing"`
	Pinned     bool     `json:"Pinned"`
	Removed    bool     `json:"Removed"`
	Group      string   `json:"Group"`
	Icon       string   `json:"Icon"`
	Source     string   `json:"Source"`
	Sources    []string `json:"Sources"`
	Children   []*node  `json:"Children"`
}

type group struct {
	ID   string `json:"ID"`
	Name string `json:"Name"`
}

type preferences struct {
	Theme          string `json:"Theme"`
	Language       string `json:"Language"`
	Editor         string `json:"Editor"`
	Wrap           bool   `json:"Wrap"`
	SidebarWidth   int    `json:"SidebarWidth"`
	DefaultView    string `json:"DefaultView"`
	AIURL          string `json:"AIURL"`
	AIKey          string `json:"AIKey"`
	AIModel        string `json:"AIModel"`
	AICommitPrompt string `json:"AICommitPrompt"`
}

// terminal-commands.json shape.
type terminalCommands struct {
	Common   []terminalEntry            `json:"Common"`
	Projects map[string][]terminalEntry `json:"Projects"`
}

type terminalEntry struct {
	Label   string `json:"Label"`
	Command string `json:"Command"`
	Profile string `json:"Profile"`
	Path    string `json:"Path"`
}

// Output shapes, matching the yaml tags of the MyGo app's own structs.
type outPreferences struct {
	Roots          []string `yaml:"roots,omitempty"`
	Theme          string   `yaml:"theme,omitempty"`
	Language       string   `yaml:"language,omitempty"`
	Terminal       string   `yaml:"terminal,omitempty"`
	Editor         string   `yaml:"editor,omitempty"`
	AIURL          string   `yaml:"aiURL,omitempty"`
	AIKey          string   `yaml:"aiKey,omitempty"`
	AIModel        string   `yaml:"aiModel,omitempty"`
	AICommitPrompt string   `yaml:"aiCommitPrompt,omitempty"`
}

type outState struct {
	SidebarWidth      float32                `yaml:"sidebarWidth,omitempty"`
	SelectedProjects  map[string]string      `yaml:"selectedProjects,omitempty"`
	SelectedWorktrees map[string]string      `yaml:"selectedWorktrees,omitempty"`
	GitView           map[string]any         `yaml:"gitView,omitempty"`
	Roots             map[string]*outNode    `yaml:"roots,omitempty"`
	Groups            map[string][]outGroup  `yaml:"groups,omitempty"`
	TerminalPresets   map[string][]outPreset `yaml:"terminalPresets,omitempty"`
}

type outNode struct {
	Path       string     `yaml:"path"`
	Repository bool       `yaml:"repository,omitempty"`
	Bare       bool       `yaml:"bare,omitempty"`
	Open       bool       `yaml:"open"`
	Missing    bool       `yaml:"missing,omitempty"`
	Pinned     bool       `yaml:"pinned,omitempty"`
	Removed    bool       `yaml:"removed,omitempty"`
	Group      string     `yaml:"group,omitempty"`
	Icon       string     `yaml:"icon,omitempty"`
	Source     string     `yaml:"source,omitempty"`
	Children   []*outNode `yaml:"children,omitempty"`
}

type outGroup struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"`
	Open *bool  `yaml:"open,omitempty"`
}

type outPreset struct {
	Name    string `yaml:"name,omitempty"`
	Command string `yaml:"command,omitempty"`
	Dir     string `yaml:"dir,omitempty"`
}

// Report summarizes what an import wrote.
type Report struct {
	From          string
	To            string
	Skipped       bool
	Roots         int
	Groups        int
	Drafts        int
	Presets       int
	Backups       []string
	TokenMigrated bool
}

// Import converts legacyDir/workspace.json into toDir/config.yaml and
// toDir/state.yaml. When the target files exist it refuses unless force is set;
// with force it copies each existing file to a timestamped .bak first.
func Import(legacyDir, toDir string, force bool) (Report, error) {
	report := Report{From: legacyDir, To: toDir}
	raw, err := os.ReadFile(filepath.Join(legacyDir, "workspace.json"))
	if err != nil {
		return report, fmt.Errorf("read workspace.json: %w", err)
	}
	var ws workspace
	if err := json.Unmarshal(raw, &ws); err != nil {
		return report, fmt.Errorf("parse workspace.json: %w", err)
	}
	if ws.Version != 1 {
		return report, fmt.Errorf("unsupported workspace version %d", ws.Version)
	}

	configPath := filepath.Join(toDir, "config.yaml")
	statePath := filepath.Join(toDir, "state.yaml")
	if !force {
		if _, err := os.Stat(configPath); err == nil {
			report.Skipped = true
			return report, nil
		}
	}
	if err := os.MkdirAll(toDir, 0o700); err != nil {
		return report, err
	}
	if force {
		stamp := time.Now().Format("20060102-150405")
		for _, path := range []string{configPath, statePath} {
			if _, err := os.Stat(path); err == nil {
				bak := path + ".bak-" + stamp
				if err := copyFile(path, bak); err != nil {
					return report, fmt.Errorf("back up %s: %w", filepath.Base(path), err)
				}
				report.Backups = append(report.Backups, bak)
			}
		}
	}

	prefs := outPreferences{
		Roots:          dedupe(ws.Roots),
		Theme:          theme(ws.Preferences.Theme),
		Language:       language(ws.Preferences.Language),
		Editor:         editor(ws.Preferences.Editor),
		AIURL:          strings.TrimSpace(ws.Preferences.AIURL),
		AIKey:          strings.TrimSpace(ws.Preferences.AIKey),
		AIModel:        strings.TrimSpace(ws.Preferences.AIModel),
		AICommitPrompt: strings.TrimSpace(ws.Preferences.AICommitPrompt),
	}
	if err := writeYAML(configPath, prefs); err != nil {
		return report, fmt.Errorf("write config.yaml: %w", err)
	}
	report.Roots = len(prefs.Roots)

	state := outState{
		SelectedProjects:  map[string]string{},
		SelectedWorktrees: map[string]string{},
		Roots:             map[string]*outNode{},
		Groups:            map[string][]outGroup{},
	}
	if ws.Preferences.SidebarWidth > 0 {
		state.SidebarWidth = float32(ws.Preferences.SidebarWidth)
	}
	if ws.Selected != "" {
		state.SelectedProjects[""] = ws.Selected
	}
	for project, worktree := range ws.Worktrees {
		if project != "" && worktree != "" {
			state.SelectedWorktrees[project] = worktree
		}
	}
	// Git view state: drafts, line wrapping, pinned refs and auto-fetch.
	gv := map[string]any{}
	drafts := map[string]string{}
	for path, message := range ws.Drafts {
		if strings.TrimSpace(message) != "" {
			drafts[path] = message
		}
	}
	if len(drafts) > 0 {
		gv["drafts"] = drafts
		report.Drafts = len(drafts)
	}
	if ws.Preferences.Wrap {
		gv["diffWrap"] = true
	}
	if len(ws.PinnedRefs) > 0 {
		gv["pinned"] = ws.PinnedRefs
	}
	if len(ws.AutoFetch) > 0 {
		gv["autoFetch"] = ws.AutoFetch
	}
	if len(gv) > 0 {
		state.GitView = gv
	}

	// Cached trees, keyed by the configured root spelling.
	treeByPath := map[string]*node{}
	for _, tree := range ws.Trees {
		if tree != nil {
			treeByPath[pathKey(tree.Path)] = tree
		}
	}
	for _, root := range prefs.Roots {
		if tree := treeByPath[pathKey(root)]; tree != nil {
			state.Roots[root] = convertNode(tree)
		} else {
			state.Roots[root] = &outNode{Path: root, Open: true}
		}
	}
	// Groups share the sidebar scope the MyGo app keys as "".
	if len(ws.Groups) > 0 {
		groups := make([]outGroup, 0, len(ws.Groups))
		for _, g := range ws.Groups {
			if g.ID == "" {
				continue
			}
			open := true
			groups = append(groups, outGroup{ID: g.ID, Name: g.Name, Open: &open})
		}
		state.Groups[""] = groups
		report.Groups = len(groups)
	}

	// Terminal launch shortcuts, keyed the way the MyGo terminal panel looks
	// them up (terminalKey: cleaned, lower-case on Windows).
	if presets := loadTerminalPresets(legacyDir); len(presets) > 0 {
		state.TerminalPresets = presets
		for _, list := range presets {
			report.Presets += len(list)
		}
	}

	if err := writeYAML(statePath, state); err != nil {
		return report, fmt.Errorf("write state.yaml: %w", err)
	}
	return report, nil
}

func convertNode(n *node) *outNode {
	if n == nil {
		return nil
	}
	out := &outNode{
		Path:       n.Path,
		Repository: n.Repository,
		Bare:       n.Bare,
		Open:       n.Open,
		Missing:    n.Missing,
		Pinned:     n.Pinned,
		Removed:    n.Removed,
		Group:      n.Group,
		Icon:       n.Icon,
		Source:     n.Source,
	}
	if out.Source == "" && len(n.Sources) > 0 {
		out.Source = n.Sources[0]
	}
	for _, child := range n.Children {
		if c := convertNode(child); c != nil {
			out.Children = append(out.Children, c)
		}
	}
	return out
}

func loadTerminalPresets(legacyDir string) map[string][]outPreset {
	raw, err := os.ReadFile(filepath.Join(legacyDir, "terminal-commands.json"))
	if err != nil {
		return nil
	}
	var cmds terminalCommands
	if err := json.Unmarshal(raw, &cmds); err != nil {
		return nil
	}
	out := map[string][]outPreset{}
	add := func(repoPath string, entry terminalEntry) {
		if strings.TrimSpace(entry.Command) == "" {
			return
		}
		dir := entry.Path
		if dir == "" {
			dir = repoPath
		}
		key := terminalKey(repoPath)
		out[key] = append(out[key], outPreset{Name: entry.Label, Command: entry.Command, Dir: dir})
	}
	for repoPath, entries := range cmds.Projects {
		for _, entry := range entries {
			add(repoPath, entry)
		}
	}
	for _, entry := range cmds.Common {
		if entry.Path != "" {
			add(entry.Path, entry)
		}
	}
	return out
}

// MigrateToken copies the Wails build's GitHub Actions token from its keyring
// service to the MyGo build's service. Supported platforms without the token
// simply do nothing.
func MigrateToken() (bool, error) {
	const (
		from = "mygit-wails3.workflows"
		to   = "mygit.workflows"
	)
	for _, host := range []string{"github.com"} {
		account := "github|" + host
		token, err := keyringGet(from, account)
		if err != nil || strings.TrimSpace(token) == "" {
			continue
		}
		if err := keyringSet(to, account, token); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// --- helpers ---------------------------------------------------------

func theme(value string) string {
	switch value {
	case "light", "dark", "system":
		return value
	}
	return ""
}

func language(value string) string {
	v := strings.ToLower(value)
	switch {
	case strings.HasPrefix(v, "zh"):
		return "zh-Hans"
	case v == "en" || strings.HasPrefix(v, "en-"):
		return "en"
	}
	return ""
}

func editor(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "none":
		return ""
	case "code", "vscode", "vs-code":
		return "vscode"
	case "cursor":
		return "cursor"
	}
	return strings.ToLower(strings.TrimSpace(value))
}

func terminalKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func dedupe(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = filepath.Clean(value)
		key := pathKey(value)
		if value == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}

func writeYAML(path string, value any) error {
	data, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".import-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o600)
}

func keyringGet(service, account string) (string, error) { return keyring.Get(service, account) }
func keyringSet(service, account, secret string) error   { return keyring.Set(service, account, secret) }
