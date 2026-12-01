package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"mygit/kit"
	"mygit/kit/lucide"
)

type githubSourceView struct {
	text  string
	state editor.State
}

func newGitHubSource(file githubViewedFile) *githubSourceView {
	source := string(file.content)
	buffer := editor.NewBuffer(source)
	language := editor.LanguageForText(file.path, source)
	if markdownFile(file.path) {
		language = editor.LanguageNamed("markdown")
	}
	buffer.SetLanguage(language)
	return &githubSourceView{text: source, state: editor.State{Buffer: buffer, ReadOnly: true, NoScrollPastEnd: true, NoActiveLine: true, Font: ui.Font{Family: "monospace", Size: 13}}}
}

func (s *settings) githubCodeSource(c *ui.Context, file githubViewedFile) {
	b, t := s.gh.browse, c.Theme()
	if b.sourceView == nil || b.sourceView.text != string(file.content) {
		b.sourceView = newGitHubSource(file)
	}
	source := b.sourceView
	source.state.Label = s.text("文件源代码")
	ui.Column(c).Key("source:" + b.fileViewKey).Fill().MinWidth(0).Children(func() {
		ui.Row(c).FillWidth().Shrink(0).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(1.5), t.Space(3)).Children(func() {
			language := s.text("纯文本")
			if lang := source.state.Buffer.Language(); lang != nil {
				language = lang.Name
			}
			components.Text(c, language).FontSize(11).TextColor(t.TextMuted).SingleLine()
			components.Text(c, fmt.Sprintf(s.text("%d 行"), source.state.Buffer.LineCount())).FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			components.Checkbox(c, &source.state.SoftWrap, s.text("自动换行")).FontSize(11)
			if components.IconButton(c, lucide.Search(), s.text("查找代码"), components.IconButtonCompact).Clicked() {
				source.state.Run(editor.Find)
			}
		})
		editor.View(c, &source.state).FillWidth().Grow(1).MinHeight(0)
	})
}
