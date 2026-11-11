package wails3import

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportWorkspace(t *testing.T) {
	legacy := t.TempDir()
	target := t.TempDir()

	ws := workspace{
		Version: 1,
		Roots:   []string{`D:\Projects\GitHub`, `D:\Projects\Blog`},
		Trees: []*node{{
			Path: `D:\Projects\GitHub`,
			Open: true,
			Children: []*node{{
				Path: `D:\Projects\GitHub\mygit`, Repository: true, Open: true, Source: "github",
			}},
		}},
		Groups:    []group{{ID: "g1", Name: "Work"}},
		Selected:  `D:\Projects\GitHub\mygit`,
		Worktrees: map[string]string{`D:\Projects\GitHub\mygit`: `D:\Projects\GitHub\mygit`},
		Drafts:    map[string]string{`D:\Projects\GitHub\mygit`: "feat: x", `D:\Projects\GitHub\empty`: "  "},
		Preferences: preferences{
			Theme: "dark", Language: "zh-CN", Wrap: true, SidebarWidth: 232,
			AIURL: "https://api.example.com/v1", AIModel: "gpt-4o-mini",
		},
	}
	writeJSON(t, filepath.Join(legacy, "workspace.json"), ws)
	writeJSON(t, filepath.Join(legacy, "terminal-commands.json"), terminalCommands{
		Common:   []terminalEntry{{Label: "cloudflare", Command: "cloudflared", Path: `D:\Projects\GitHub\mygit`}},
		Projects: map[string][]terminalEntry{`D:\Projects\GitHub\mygit`: {{Label: "dev", Command: "pnpm dev", Path: `D:\Projects\GitHub\mygit\website`}}},
	})

	report, err := Import(legacy, target, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Roots != 2 || report.Groups != 1 || report.Drafts != 1 || report.Presets != 2 {
		t.Fatalf("report: %+v", report)
	}

	var cfg outPreferences
	readYAML(t, filepath.Join(target, "config.yaml"), &cfg)
	if len(cfg.Roots) != 2 || cfg.Theme != "dark" || cfg.Language != "zh-Hans" || cfg.AIModel != "gpt-4o-mini" {
		t.Fatalf("config: %+v", cfg)
	}

	var st outState
	readYAML(t, filepath.Join(target, "state.yaml"), &st)
	if st.SidebarWidth != 232 {
		t.Fatalf("sidebar width: %v", st.SidebarWidth)
	}
	if st.SelectedProjects[""] != `D:\Projects\GitHub\mygit` {
		t.Fatalf("selection: %+v", st.SelectedProjects)
	}
	if st.Groups[""][0].ID != "g1" || len(st.Groups[""]) != 1 {
		t.Fatalf("groups: %+v", st.Groups)
	}
	root := st.Roots[`D:\Projects\GitHub`]
	if root == nil || len(root.Children) != 1 || !root.Children[0].Repository {
		t.Fatalf("tree: %+v", root)
	}
	if drafts, _ := st.GitView["drafts"].(map[string]any); len(drafts) != 1 {
		t.Fatalf("drafts: %+v", st.GitView)
	}
	presets := st.TerminalPresets[terminalKey(`D:\Projects\GitHub\mygit`)]
	if len(presets) != 2 {
		t.Fatalf("presets: %+v", st.TerminalPresets)
	}
}

func TestImportRefusesAndBacksUp(t *testing.T) {
	legacy := t.TempDir()
	target := t.TempDir()
	writeJSON(t, filepath.Join(legacy, "workspace.json"), workspace{Version: 1, Roots: []string{`D:\x`}})
	if err := os.WriteFile(filepath.Join(target, "config.yaml"), []byte("roots:\n  - D:\\old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := Import(legacy, target, false)
	if err != nil || !report.Skipped {
		t.Fatalf("expected skip: %+v %v", report, err)
	}
	report, err = Import(legacy, target, true)
	if err != nil || len(report.Backups) != 1 {
		t.Fatalf("expected backup: %+v %v", report, err)
	}
	if _, err := os.Stat(report.Backups[0]); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}

func readYAML(t *testing.T, path string, value any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, value); err != nil {
		t.Fatalf("%s: %v\n%s", filepath.Base(path), err, data)
	}
}
