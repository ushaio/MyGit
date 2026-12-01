package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/github"
	"mygit/kit"
	"mygit/kit/lucide"
)

type githubViewedFile struct {
	path    string
	content []byte
	size    int
	loading bool
	err     string
	readme  bool
}

func (b *githubBrowse) viewedFile() githubViewedFile {
	if b.filePath != "" {
		file := githubViewedFile{path: b.filePath, loading: b.fileBusy, err: b.fileErr}
		if b.file != nil {
			file.content, file.size = b.file.Content, b.file.Size
		}
		return file
	}
	file := githubViewedFile{path: b.readmePath, size: b.readmeSize, loading: !b.readDone, err: b.readErr, readme: true}
	if b.readDone && b.readErr == "" && b.readmePath != "" && !b.readmeUnavailable {
		file.content = []byte(b.readme)
	}
	return file
}

func markdownFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".mkdn":
		return true
	}
	return strings.EqualFold(path.Base(name), "README")
}

func githubFileURL(repo github.Repo, ref, filePath string) string {
	if filePath == "" || repo.Owner == "" || repo.Name == "" {
		return ""
	}
	if ref == "" {
		ref = "HEAD"
	}
	return fmt.Sprintf("https://github.com/%s/%s/blob/%s/%s", url.PathEscape(repo.Owner), url.PathEscape(repo.Name), url.PathEscape(ref), escapeRepoPath(filePath))
}

func (s *settings) githubPreview(c *ui.Context) {
	b, t := s.gh.browse, c.Theme()
	file := b.viewedFile()
	key := b.ref + "\x00" + file.path
	if b.fileViewKey != key {
		b.fileViewKey = key
		b.fileMode = 0
		b.readmeScroll = ui.ScrollState{}
		b.anchor = ""
		b.document = nil
		b.sourceView = nil
	}
	ui.Column(c).Key("github-file-pane").Grow(1).MinWidth(0).FillHeight().Children(func() {
		s.githubFileToolbar(c, file)
		if b.filePath != "" && file.readme || b.filePath == "" && !file.readme {
			return
		}
		ready := !file.loading && file.err == "" && file.content != nil
		markdown := markdownFile(file.path)
		if markdown {
			ui.Box(c).FillWidth().Shrink(0).Padding(0, t.Space(3)).Children(func() {
				components.Tabs(c, &b.fileMode, components.TabsUnderline, s.text("预览"), s.text("源代码")).List.Disabled(!ready)
			})
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		switch {
		case file.loading:
			s.githubRepoMessage(c, s.text("正在读取文件…"))
		case file.err != "":
			ui.Column(c).Fill().Padding(t.Space(4)).Gap(t.Space(3)).Children(func() {
				components.Text(c, file.err).FontSize(12).Wrap().FillWidth().TextColor(t.Danger)
				if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
					if file.readme {
						s.loadGitHubReadme()
					} else {
						s.openGitHubFile(file.path)
					}
				}
			})
		case file.readme && file.path == "":
			s.githubFileNotice(c, s.text("这个仓库没有 README。"))
		case file.content == nil:
			s.githubFileNotice(c, s.text("文件内容无法预览，可使用下载按钮保存原始文件。"))
		case isBinary(file.content):
			s.githubFileNotice(c, s.text("这是二进制文件，无法预览。"))
		case markdown && b.fileMode == 0:
			s.githubMarkdownPreview(c, string(file.content))
		default:
			s.githubCodeSource(c, file)
		}
	})
}

func (s *settings) githubFileToolbar(c *ui.Context, file githubViewedFile) {
	b, t := s.gh.browse, c.Theme()
	ready := !file.loading && file.err == "" && file.content != nil
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(2), t.Space(3)).Children(func() {
		icon := lucide.FileText()
		if file.readme {
			icon = lucide.BookOpen()
		}
		components.Icon(c, icon).Size(16, 16).Shrink(0).TextColor(t.TextMuted)
		name := file.path
		if file.readme {
			name = "README"
			if file.path != "" {
				name = path.Base(file.path)
			}
		}
		label := components.Text(c, name).FontSize(13).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		detail := file.path
		if ready && file.size > 0 {
			detail = fmt.Sprintf("%s · %s", file.path, humanSize(file.size))
		}
		components.Tooltip(c, label, detail)
		if components.IconButton(c, lucide.Copy(), s.text("复制文件内容"), components.IconButtonCompact).Disabled(!ready || isBinary(file.content)).Clicked() {
			c.WriteClipboard(string(file.content))
			s.toast = &ui.Toast{Title: s.text("已复制文件内容"), Description: file.path}
		}
		link := githubFileURL(b.repo, b.ref, file.path)
		if components.IconButton(c, lucide.Link(), s.text("复制文件链接"), components.IconButtonCompact).Disabled(link == "" || file.loading || file.err != "").Clicked() {
			c.WriteClipboard(link)
			s.toast = &ui.Toast{Title: s.text("已复制文件链接"), Description: file.path}
		}
		if b.downloading {
			components.Spinner(c, components.SpinnerRing).Size(16, 16).Label(s.text("正在下载…"))
		} else {
			if components.IconButton(c, lucide.Download(), s.text("下载文件"), components.IconButtonCompact).Disabled(file.path == "" || file.loading || file.err != "").Clicked() {
				s.downloadGitHubFile(file)
			}
		}
		if !file.readme && components.IconButton(c, lucide.X(), s.text("关闭文件"), components.IconButtonCompact).Clicked() {
			b.fileSeq++
			b.filePath = ""
			b.file = nil
			b.fileErr = ""
			b.fileBusy = false
			s.invalidate()
		}
	})
}

func (s *settings) githubFileNotice(c *ui.Context, message string) {
	ui.Column(c).Fill().Padding(c.Theme().Space(5)).Center().Children(func() {
		components.Text(c, message).FontSize(13).Wrap().FillWidth().TextAlign(ui.Center).TextColor(c.Theme().TextMuted)
	})
}

func (s *settings) githubMarkdownPreview(c *ui.Context, source string) {
	b, t := s.gh.browse, c.Theme()
	components.ScrollView(c, components.ScrollViewOptions{}).TrackScroll(&b.readmeScroll).FillWidth().Grow(1).MinHeight(0).Label(s.text("README 内容")).Children(func() {
		ui.Row(c).FillWidth().Shrink(0).Justify(ui.Center).Children(func() {
			body := ui.Column(c).FillWidth().MaxWidth(t.Space(220)).Shrink(0).Gap(t.Space(3)).Padding(0, t.Space(6), t.Space(8), t.Space(6))
			body.Draw(func(_ *ui.Painter, r ui.Rect) {
				width := max(0, r.W-t.Space(12))
				if b.readmeWidth != width {
					b.readmeWidth = width
					c.Invalidate()
				}
			})
			body.Children(func() { s.markdown(c, source) })
		})
	})
}

func (s *settings) downloadGitHubFile(file githubViewedFile) {
	b := s.gh.browse
	if b == nil || b.downloading || file.path == "" || file.loading || file.err != "" {
		return
	}
	b.downloading = true
	repo, ref := b.repo, b.ref
	save := s.githubSaveDialog
	if save == nil {
		save = mygo.Dialog.Save
	}
	options := mygo.SaveDialogOptions{Parent: s.window, Title: s.text("下载文件"), DefaultPath: path.Base(file.path)}
	failed, success := s.text("下载失败"), s.text("文件已保存")
	onMain := s.repositoryDispatch()
	s.invalidate()
	go func() {
		destination, err := save(options)
		if err == nil && destination != "" {
			data := file.content
			if data == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				token, tokenErr := resolveGitHubToken("github.com")
				err = tokenErr
				if err == nil {
					data, err = github.NewClient(token).DownloadFile(ctx, repo.Owner, repo.Name, file.path, ref)
				}
				cancel()
			}
			if err == nil {
				err = os.WriteFile(destination, data, 0600)
			}
		}
		onMain(func() {
			b.downloading = false
			if err != nil {
				s.toast = &ui.Toast{Title: failed, Description: fmt.Sprintf("%s: %v", file.path, err), Type: components.ToastError}
			} else if destination != "" {
				s.toast = &ui.Toast{Title: success, Description: destination}
			}
			s.invalidate()
		})
	}()
}
