package main

import (
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
)

func (s *settings) markdownPath() string {
	if s.gh.browse.filePath != "" {
		return s.gh.browse.filePath
	}
	return s.gh.browse.readmePath
}

func (s *settings) readmeLinkURL(destination string) string {
	u, err := url.Parse(strings.TrimSpace(destination))
	if err != nil || u.User != nil {
		return ""
	}
	if u.IsAbs() {
		if u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto" {
			return u.String()
		}
		return ""
	}
	if u.Host != "" {
		u.Scheme = "https"
		return u.String()
	}
	b := s.gh.browse
	if b == nil {
		return ""
	}
	if u.Path == "" && u.Fragment != "" {
		return "#" + u.Fragment
	}
	relative := path.Join(path.Dir(s.markdownPath()), u.Path)
	if strings.HasPrefix(u.Path, "/") {
		relative = strings.TrimPrefix(path.Clean(u.Path), "/")
	}
	if relative == ".." || strings.HasPrefix(relative, "../") {
		return ""
	}
	base, err := url.Parse(fmt.Sprintf("https://github.com/%s/%s/blob/%s/%s", url.PathEscape(b.repo.Owner), url.PathEscape(b.repo.Name), url.PathEscape(b.ref), escapeRepoPath(relative)))
	if err != nil {
		return ""
	}
	base.RawQuery, base.Fragment = u.RawQuery, u.Fragment
	return base.String()
}

func (s *settings) mdLinkAction(c *ui.Context, element ui.Element, destination string) {
	address := s.readmeLinkURL(destination)
	if address == "" {
		element.Disabled(true)
		return
	}
	element.Focusable().Cursor(ui.CursorPointer).OnClick(func() {
		if strings.HasPrefix(address, "#") {
			s.gh.browse.anchor = strings.TrimPrefix(address, "#")
			c.Invalidate()
			return
		}
		c.OpenURL(address)
	})
	components.Tooltip(c, element, address)
}

func (s *settings) mdRich(c *ui.Context, runs []mdRun) ui.Element {
	linked := false
	spans := make([]ui.Span, 0, len(runs))
	for _, run := range runs {
		linked = linked || run.href != ""
		spans = append(spans, run.span)
	}
	if !linked {
		return components.RichText(c, spans...).Selectable()
	}
	return components.RichText(c).Selectable().Children(func() {
		for _, run := range runs {
			if run.href == "" {
				components.RichText(c, run.span)
				continue
			}
			span := run.span
			span.Color = c.Theme().Accent
			span.Underline = true
			link := ui.Link(c, "", "").TextColor(c.Theme().Accent).Underline().Label(span.Text).Children(func() { components.RichText(c, span) })
			s.mdLinkAction(c, link, run.href)
		}
	})
}

func (s *settings) mdImageElement(c *ui.Context, source ui.ImageSource) ui.Element {
	w, h := ui.ImageSize(source)
	return components.Image(c, source).Fit(ui.Contain).Width(min(w, s.gh.browse.readmeWidth)).MaxWidth(w).AspectRatio(w / h).Shrink(1)
}
