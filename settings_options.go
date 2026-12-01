package main

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/launchers"
)

func (s *settings) theme() mygo.ThemeSource {
	if s.values.Theme == "" {
		return mygo.ThemeSystem
	}
	return s.values.Theme
}

func (s *settings) themeLabel(value mygo.ThemeSource) string {
	switch value {
	case mygo.ThemeLight:
		return s.text("浅色")
	case mygo.ThemeDark:
		return s.text("深色")
	default:
		return s.text("跟随系统")
	}
}

func (s *settings) setTheme(value mygo.ThemeSource) {
	next := s.values
	next.Theme = value
	if s.save(next) && s.window != nil {
		mygo.Theme.SetSource(value)
		s.window.Invalidate()
	}
}

func (s *settings) setLanguage(value string) {
	next := s.values
	next.Language = value
	if s.save(next) && s.window != nil {
		mygo.App.SetMenu(s.menu())
		s.window.Invalidate()
	}
}

func (s *settings) categories() []components.SettingsCategory {
	return []components.SettingsCategory{
		{ID: "general", Title: s.text("通用"), Section: s.text("应用"), Icon: lucide.Settings(), Groups: []components.SettingsGroup{
			{ID: "language", Items: []components.SettingsItem{{ID: "language", Title: s.text("语言"), Description: s.text("修改后立即生效，并自动保存。"), Build: func(c *ui.Context) {
				value := s.values.Language
				if settingsSelect(c, &value, s.text("语言偏好"), []string{"", "zh-Hans", "en"}, func(v string) string {
					switch v {
					case "zh-Hans":
						return "简体中文"
					case "en":
						return "English"
					default:
						return s.text("跟随系统")
					}
				}).Changed() {
					s.setLanguage(value)
					c.Invalidate()
				}
			}}}},
			// The confirm sheet's "remember my choice" turns this off; it is
			// here so a user who turned it off can turn it back on.
			{ID: "quitconfirm", Items: []components.SettingsItem{{ID: "quitconfirm", Title: s.text("退出前确认"),
				Description: s.text("关闭窗口时先询问一次，避免误关正在运行的终端。"),
				Keywords:    []string{"quit", "exit", "confirm", "close", "退出", "确认", "关闭"},
				Build: func(c *ui.Context) {
					// The row's own title names the switch, so the switch keeps
					// only its accessible label.
					// Switch reports a change on the track it builds, not on
					// the row it returns, so the value it writes is compared
					// instead.
					enabled := s.quitConfirmEnabled()
					components.Switch(c, &enabled, s.text("退出前确认"), components.SwitchOptions{HideLabel: true})
					if enabled != s.quitConfirmEnabled() {
						s.setQuitConfirm(enabled)
						c.Invalidate()
					}
				}}}},
		}},
		{ID: "tools", Title: s.text("工具"), Section: s.text("应用"), Icon: lucide.Wrench(), Groups: []components.SettingsGroup{{ID: "launchers", Items: []components.SettingsItem{
			{ID: "terminal", Title: s.text("终端"), Keywords: []string{"terminal", "shell", "console", "命令行"}, Build: func(c *ui.Context) {
				s.launcherSetting(c, &s.values.Terminal, launchers.Terminal, s.text("终端"))
			}},
			{ID: "editor", Title: s.text("开发工具"), Keywords: []string{"editor", "IDE", "code", "编辑器", "代码"}, Build: func(c *ui.Context) {
				s.launcherSetting(c, &s.values.Editor, launchers.Editor, s.text("开发工具"))
			}},
		}}}},
		{ID: "appearance", Title: s.text("外观"), Section: s.text("应用"), Icon: lucide.Palette(), Groups: []components.SettingsGroup{{ID: "theme", Items: []components.SettingsItem{{
			ID: "theme", Title: s.text("主题"), Description: s.text("与侧边栏底部的主题选项同步。"), Build: func(c *ui.Context) {
				value := string(s.theme())
				if settingsSelect(c, &value, s.text("主题偏好"), []string{"system", "light", "dark"}, func(v string) string { return s.themeLabel(mygo.ThemeSource(v)) }).Changed() {
					s.setTheme(mygo.ThemeSource(value))
					c.Invalidate()
				}
			},
		}}}}},
		{ID: "ai", Title: s.text("AI"), Section: s.text("应用"), Icon: lucide.Atom(), Groups: []components.SettingsGroup{{ID: "ai", Items: []components.SettingsItem{
			{ID: "ai_url", Title: s.text("服务地址"), Description: s.text("OpenAI 兼容端点，例如 https://api.example.com/v1"), Keywords: []string{"ai", "url", "endpoint", "api"}, Stacked: true, Build: func(c *ui.Context) {
				value := s.values.AIURL
				components.TextBox(c, &value, components.TextBoxOptions{}).FillWidth().Label(s.text("服务地址")).Placeholder("https://api.example.com/v1")
				if value != s.values.AIURL {
					next := s.values
					next.AIURL = value
					s.save(next)
				}
			}},
			{ID: "ai_key", Title: s.text("API 密钥"), Description: s.text("用于访问端点的密钥，可留空"), Keywords: []string{"ai", "key", "token", "secret"}, Stacked: true, Build: func(c *ui.Context) {
				value := s.values.AIKey
				components.TextBox(c, &value, components.TextBoxOptions{}).FillWidth().Password().Label(s.text("API 密钥"))
				if value != s.values.AIKey {
					next := s.values
					next.AIKey = value
					s.save(next)
				}
			}},
			{ID: "ai_model", Title: s.text("模型"), Description: s.text("从端点拉取模型列表，或直接填写模型 ID"), Keywords: []string{"ai", "model"}, Stacked: true, Build: func(c *ui.Context) {
				if len(s.aiModels) > 0 {
					value := s.values.AIModel
					if settingsSelect(c, &value, s.text("选择模型"), s.aiModels, func(v string) string { return v }).Changed() {
						next := s.values
						next.AIModel = value
						s.save(next)
					}
				} else {
					value := s.values.AIModel
					components.TextBox(c, &value, components.TextBoxOptions{}).FillWidth().Label(s.text("模型")).Placeholder("gpt-4o-mini")
					if value != s.values.AIModel {
						next := s.values
						next.AIModel = value
						s.save(next)
					}
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(c.Theme().Space(2)).Children(func() {
					if components.Button(c, s.text("刷新模型"), components.ButtonSecondary).Shrink(0).Clicked() {
						s.refreshAIModels()
					}
					switch {
					case s.aiModelBusy:
						components.Text(c, s.text("正在获取模型…")).FontSize(12).TextColor(c.Theme().TextMuted)
					case s.aiModelErr != "":
						components.Text(c, s.aiModelErr).FontSize(12).Wrap().TextColor(c.Theme().Danger)
					}
				})
			}},
			{ID: "ai_prompt", Title: s.text("提交信息提示词"), Description: s.text("留空使用内置提示词"), Keywords: []string{"ai", "prompt", "commit"}, Stacked: true, Build: func(c *ui.Context) {
				value := s.values.AICommitPrompt
				components.TextBox(c, &value, components.TextBoxOptions{Multiline: true}).FillWidth().Lines(3, 10).FontSize(12).Label(s.text("提交信息提示词"))
				if value != s.values.AICommitPrompt {
					next := s.values
					next.AICommitPrompt = value
					s.save(next)
				}
			}},
		}}}},
		s.githubSettingsCategory(),
		s.aboutCategory(),
	}
}

// refreshAIModels lists the endpoint's models for the Settings dialog, off the
// UI thread, then offers them in the model select.
func (s *settings) refreshAIModels() {
	if s.aiModelBusy {
		return
	}
	if strings.TrimSpace(s.values.AIURL) == "" {
		s.aiModelErr = s.text("先填写服务地址")
		s.invalidate()
		return
	}
	s.aiModelBusy = true
	s.aiModelErr = ""
	address, key := s.values.AIURL, s.values.AIKey
	go func() {
		models, err := s.aiModelList(address, key)
		mygo.RunOnMain(func() {
			s.aiModelBusy = false
			if err != nil {
				s.aiModelErr = err.Error()
			} else {
				s.aiModels = s.aiModels[:0]
				for _, m := range models {
					s.aiModels = append(s.aiModels, m.ID)
				}
			}
			s.invalidate()
		})
	}()
}

func settingsSelect(c *ui.Context, value *string, label string, choices []string, title func(string) string) ui.Element {
	sel := components.Select(c, value)
	sel.Trigger.Label(label).Width(c.Theme().Space(32)).Shrink(0).Children(func() { components.Text(c, title(*value)).SingleLine() })
	sel.Popup(func(panel ui.Element) {
		for _, choice := range choices {
			sel.Item(choice).Label(title(choice)).Children(func() { components.Text(c, title(choice)) })
		}
	})
	return sel.Trigger
}
