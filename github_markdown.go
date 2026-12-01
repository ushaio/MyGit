package main

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/egoist/mygo/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark-emoji"
	emojiast "github.com/yuin/goldmark-emoji/ast"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"mygit/kit"
	"mygit/kit/lucide"
)

type markdownDocument struct {
	source string
	src    []byte
	root   ast.Node
	codes  map[markdownCodeKey][][]ui.Span
	html   markdownHTML
}

type markdownCodeKey struct {
	code, language string
	dark           bool
}

func newMarkdownDocument(source string) *markdownDocument {
	src := []byte(source)
	root := readmeMarkdown.Parser().Parse(text.NewReader(src))
	ids := map[string]bool{}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if heading, ok := node.(*ast.Heading); ok && entering {
			slug := strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_' {
					return unicode.ToLower(r)
				}
				if unicode.IsSpace(r) {
					return '-'
				}
				return -1
			}, html.UnescapeString(string(heading.Text(src))))
			id := slug
			for index := 1; ids[id]; index++ {
				id = fmt.Sprintf("%s-%d", slug, index)
			}
			ids[id] = true
			heading.SetAttributeString("id", []byte(id))
		}
		return ast.WalkContinue, nil
	})
	return &markdownDocument{source: source, src: src, root: root, codes: map[markdownCodeKey][][]ui.Span{}}
}

// The README renderer parses Markdown with goldmark's GitHub Flavored Markdown
// extensions and maps the tree onto native widgets. GitHub renders with
// cmark-gfm and CSS; this draws the same structure with the theme's own
// typography, so it reads like GitHub without an HTML engine.

var readmeMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.Typographer, emoji.Emoji),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

// markdown renders one README into the current container.
func (s *settings) markdown(c *ui.Context, source string) {
	b := s.gh.browse
	if b.document == nil || b.document.source != source {
		b.document = newMarkdownDocument(source)
	}
	s.mdBlocks(c, b.document.root, b.document.src)
}

// mdBlocks renders every block child of parent.
func (s *settings) mdBlocks(c *ui.Context, parent ast.Node, src []byte) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		ui.Column(c).Key(node).FillWidth().Shrink(0).Gap(c.Theme().Space(2)).Children(func() { s.mdBlock(c, node, src) })
	}
}

// mdBlock renders one block node.
func (s *settings) mdBlock(c *ui.Context, node ast.Node, src []byte) {
	t := c.Theme()
	switch node.Kind() {
	case ast.KindHeading:
		heading := node.(*ast.Heading)
		size := float32(15)
		switch heading.Level {
		case 1:
			size = 28
		case 2:
			size = 22
		case 3:
			size = 18
		}
		headingText := s.mdRich(c, s.mdRuns(c, node, src, mdStyle{size: size, weight: 600})).
			FillWidth().Margin(t.Space(3), 0, t.Space(1), 0).LineHeight(1.3)
		if value, ok := heading.AttributeString("id"); ok {
			id := string(value.([]byte))
			if s.gh.browse.anchor == id {
				headingText.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				s.gh.browse.anchor = ""
			}
		}
		if heading.Level <= 2 {
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		}

	case ast.KindParagraph, ast.KindTextBlock:
		s.mdParagraph(c, node, src)

	case ast.KindBlockquote:
		ui.Row(c).FillWidth().Shrink(0).Gap(t.Space(2)).AlignItems(ui.Stretch).Children(func() {
			ui.Box(c).Width(3).Shrink(0).AlignSelf(ui.Stretch).Background(t.Border)
			ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(1.5)).Children(func() {
				s.mdBlocks(c, node, src)
			})
		})

	case ast.KindList:
		s.mdList(c, node, src)

	case ast.KindFencedCodeBlock:
		fenced := node.(*ast.FencedCodeBlock)
		code := mdCodeText(fenced, src)
		s.mdCode(c, code, string(fenced.Language(src)))

	case ast.KindCodeBlock:
		block := node.(*ast.CodeBlock)
		s.mdCode(c, mdCodeText(block, src), "")

	case ast.KindThematicBreak:
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border).Margin(t.Space(1), 0, 0, 0)

	case gast.KindTable:
		s.mdTable(c, node.(*gast.Table), src)
	case gast.KindFootnote:
		footnote := node.(*gast.Footnote)
		row := ui.Row(c).FillWidth().Shrink(0).Gap(t.Space(2))
		if s.gh.browse.anchor == fmt.Sprintf("fn-%d", footnote.Index) {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
			s.gh.browse.anchor = ""
		}
		row.Children(func() {
			components.Text(c, fmt.Sprintf("%d.", footnote.Index)).FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { s.mdBlocks(c, node, src) })
		})

	case ast.KindHTMLBlock:
		s.mdHTML(c, string(node.Text(src)))

	default:
		if node.HasChildren() {
			s.mdBlocks(c, node, src)
		}
	}
}

// mdParagraph renders a paragraph's inline content, then any images it holds.
func (s *settings) mdParagraph(c *ui.Context, node ast.Node, src []byte) {
	runs := s.mdRuns(c, node, src, mdStyle{size: 14})
	images := mdImages(node)
	if len(runs) > 0 {
		s.mdRich(c, runs).FillWidth().LineHeight(1.6)
	}
	if len(images) > 0 {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(c.Theme().Space(2)).Children(func() {
			for _, image := range images {
				s.mdImage(c, image, src)
			}
		})
	}
}

// mdImage draws one image, from the cache, or a placeholder while it loads.
func (s *settings) mdImage(c *ui.Context, node *ast.Image, src []byte) {
	t := c.Theme()
	alt := strings.TrimSpace(string(node.Text(src)))
	dest := string(node.Destination)
	if source := s.readmeImage(dest); source != nil {
		image := s.mdImageElement(c, source)
		if alt != "" {
			image.Label(alt)
		}
		if link, ok := node.Parent().(*ast.Link); ok {
			s.mdLinkAction(c, image, string(link.Destination))
		}
		return
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(1.5), t.Space(2)).
		Radius(t.Radius).Border(1, t.Border).Children(func() {
		components.Icon(c, lucide.Image()).Size(t.Space(3.5), t.Space(3.5)).TextColor(t.TextMuted)
		label := alt
		if label == "" {
			label = s.text("图片")
		}
		address := s.readmeImageURL(dest)
		if address == "" {
			components.Text(c, s.text("不支持的图片地址：")+label).FontSize(12).TextColor(t.TextMuted)
			return
		}
		if s.assets.failed[address] {
			components.Text(c, s.text("图片加载失败：")+label).FontSize(12).TextColor(t.TextMuted)
			if components.Button(c, s.text("重试"), components.ButtonLink).Clicked() {
				delete(s.assets.failed, address)
				c.Invalidate()
			}
		} else {
			components.Text(c, s.text("图片加载中：")+label).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		}
	})
}

// mdList renders a list, recursing into nested lists.
func (s *settings) mdList(c *ui.Context, node ast.Node, src []byte) {
	list := node.(*ast.List)
	index := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d.", index)
			index++
		}
		ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Start).Gap(c.Theme().Space(1.5)).
			Padding(0, 0, 0, c.Theme().Space(3)).Children(func() {
			if !isTaskItem(item) {
				components.Text(c, marker).Width(c.Theme().Space(6)).TextAlign(ui.End).FontSize(14).Shrink(0).TextColor(c.Theme().TextMuted)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(c.Theme().Space(1)).Children(func() {
				s.mdListItem(c, item, src)
			})
		})
	}
}

// mdListItem renders one item: a task check box when it has one, then its blocks.
func (s *settings) mdListItem(c *ui.Context, item ast.Node, src []byte) {
	if checkbox := findTaskCheckBox(item); checkbox != nil {
		first := item.FirstChild()
		s.mdTaskLine(c, first, src, checkbox.IsChecked)
		for child := first.NextSibling(); child != nil; child = child.NextSibling() {
			s.mdBlock(c, child, src)
		}
	} else {
		s.mdBlocks(c, item, src)
	}
}

// findTaskCheckBox returns the item's task check box, which sits inside the
// item's first text block rather than directly under the item.
func findTaskCheckBox(item ast.Node) *gast.TaskCheckBox {
	var found *gast.TaskCheckBox
	if item.FirstChild() == nil {
		return nil
	}
	_ = ast.Walk(item.FirstChild(), func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if box, ok := node.(*gast.TaskCheckBox); ok {
			found = box
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return found
}

// isTaskItem reports whether a list item carries a task check box.
func isTaskItem(item ast.Node) bool { return findTaskCheckBox(item) != nil }

// mdTaskLine renders a task item's remaining text beside a check mark.
func (s *settings) mdTaskLine(c *ui.Context, item ast.Node, src []byte, checked bool) {
	t := c.Theme()
	mark := "☐"
	if checked {
		mark = "☑"
	}
	runs := s.mdRuns(c, item, src, mdStyle{size: 14})
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Start).Gap(t.Space(1.5)).Children(func() {
		components.Text(c, mark).FontSize(14).Shrink(0).TextColor(t.TextMuted)
		s.mdRich(c, runs).Grow(1).MinWidth(0).LineHeight(1.6)
	})
}

// mdCode draws a fenced block, highlighted with GitHub's palette when the
// language is known.
func (s *settings) mdCode(c *ui.Context, code, language string) {
	t := c.Theme()
	key := markdownCodeKey{code, language, t.Dark}
	lines, ok := s.gh.browse.document.codes[key]
	if !ok {
		lines = highlightCode(code, language, t.Dark)
		s.gh.browse.document.codes[key] = lines
	}
	ui.Column(c).FillWidth().Shrink(0).Radius(t.Radius).Clip().Background(t.Text.Alpha(.045)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(1.5), t.Space(3)).Children(func() {
			components.Text(c, language).FontSize(11).TextColor(t.TextMuted).Grow(1)
			if components.Button(c, s.text("复制代码"), components.ButtonGhost).FontSize(11).Clicked() {
				c.WriteClipboard(code)
			}
		})
		width := float32(0)
		for _, line := range lines {
			w, _ := c.MeasureText(0, line...)
			width = max(width, w)
		}
		scroll := components.ScrollView(c, components.ScrollViewOptions{Axes: components.ScrollHorizontal}).FillWidth().Shrink(0).
			Height(float32(len(lines))*19 + t.Space(6)).Label(s.text("代码内容"))
		scroll.Children(func() {
			ui.Column(c).Width(width+t.Space(6)).Shrink(0).Padding(t.Space(2), t.Space(3), t.Space(4), t.Space(3)).Children(func() {
				for _, spans := range lines {
					if len(spans) == 0 {
						components.Text(c, " ").Font("monospace").FontSize(12).FixedLineHeight(19).Shrink(0)
						continue
					}
					components.RichText(c, spans...).SingleLine().FixedLineHeight(19).Selectable().Shrink(0)
				}
			})
		})
	})
}

// mdTable draws a GFM table with a shaded header row.
func (s *settings) mdTable(c *ui.Context, table *gast.Table, src []byte) {
	t := c.Theme()
	var rows [][]ast.Node
	if header := table.FirstChild(); header != nil && header.Kind() == gast.KindTableHeader {
		var cells []ast.Node
		for cell := header.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, cell)
		}
		rows = append(rows, cells)
	}
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		if row.Kind() != gast.KindTableRow {
			continue
		}
		var cells []ast.Node
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, cell)
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return
	}
	columns := 0
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	widths := make([]float32, columns)
	for _, row := range rows {
		for col, cell := range row {
			w, _ := c.MeasureText(0, s.mdSpans(c, cell, src, mdStyle{size: 13})...)
			widths[col] = max(widths[col], min(t.Space(70), max(t.Space(24), w+t.Space(5))))
		}
	}
	total := float32(0)
	for _, width := range widths {
		total += width
	}
	scroll := components.ScrollView(c, components.ScrollViewOptions{Axes: components.ScrollHorizontal}).FillWidth().Shrink(0).Label(s.text("表格内容"))
	var heights []float32
	for _, row := range rows {
		height := float32(0)
		for col, cell := range row {
			_, h := c.MeasureText(widths[col]-t.Space(4), s.mdSpans(c, cell, src, mdStyle{size: 13})...)
			height = max(height, h+t.Space(4))
		}
		heights = append(heights, height)
	}
	height := t.Space(2)
	for _, h := range heights {
		height += h
	}
	scroll.Height(height).Children(func() {
		ui.Column(c).Width(total).Shrink(0).Children(func() {
			for index, row := range rows {
				ui.Row(c).Width(total).Height(heights[index]).Shrink(0).Children(func() {
					for col, cell := range row {
						box := ui.Box(c).Width(widths[col]).FillHeight().Shrink(0).Padding(t.Space(2)).Border(1, t.Border)
						if index == 0 {
							box.Background(t.Text.Alpha(.04))
						}
						box.Children(func() {
							weight := 400
							if index == 0 {
								weight = 600
							}
							align := ui.Start
							if col < len(table.Alignments) {
								switch table.Alignments[col] {
								case gast.AlignCenter:
									align = ui.Center
								case gast.AlignRight:
									align = ui.End
								}
							}
							s.mdRich(c, s.mdRuns(c, cell, src, mdStyle{size: 13, weight: weight})).FillWidth().TextAlign(align)
						})
					}
				})
			}
		})
	})
}

// mdStyle is the inherited inline style while walking a block.
type mdStyle struct {
	size   float32
	weight int
	color  ui.Color
	italic bool
	mono   bool
	strike bool
	href   string
}

type mdRun struct {
	span ui.Span
	href string
}

// mdSpans turns a node's inline content into styled spans.
func (s *settings) mdSpans(c *ui.Context, parent ast.Node, src []byte, style mdStyle) []ui.Span {
	runs := s.mdRuns(c, parent, src, style)
	spans := make([]ui.Span, 0, len(runs))
	for _, run := range runs {
		spans = append(spans, run.span)
	}
	return spans
}

func (s *settings) mdRuns(c *ui.Context, parent ast.Node, src []byte, style mdStyle) []mdRun {
	var spans []mdRun
	var walk func(node ast.Node, style mdStyle)
	appendText := func(text string, style mdStyle) {
		if text == "" {
			return
		}
		span := ui.Span{
			Text: text, Size: style.size, Weight: style.weight, Color: style.color,
			Italic: style.italic, Font: fontFor(style),
			Strikethrough: style.strike,
		}
		if style.mono {
			span.Background = c.Theme().Text.Alpha(.07)
			span.Radius = 3
			span.PaddingX = 3
		}
		spans = append(spans, mdRun{span: span, href: style.href})
	}
	walk = func(node ast.Node, style mdStyle) {
		switch n := node.(type) {
		case *ast.Text:
			appendText(html.UnescapeString(string(util.UnescapePunctuations(n.Segment.Value(src)))), style)
			if n.SoftLineBreak() {
				appendText(" ", style)
			}
			if n.HardLineBreak() {
				appendText("\n", style)
			}
			return
		case *ast.String:
			appendText(html.UnescapeString(string(n.Value)), style)
			return
		case *ast.CodeSpan:
			code := style
			code.mono = true
			code.color = c.Theme().Text
			appendText(string(n.Text(src)), code)
			return
		case *ast.Emphasis:
			next := style
			if n.Level >= 2 {
				next.weight = 600
			} else {
				next.italic = true
			}
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				walk(child, next)
			}
			return
		case *ast.Link:
			link := style
			link.color = c.Theme().Accent
			link.href = string(n.Destination)
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				walk(child, link)
			}
			return
		case *ast.AutoLink:
			link := style
			link.color = c.Theme().Accent
			link.href = string(n.URL(src))
			if n.AutoLinkType == ast.AutoLinkEmail {
				link.href = "mailto:" + strings.TrimPrefix(link.href, "mailto:")
			}
			appendText(string(n.Label(src)), link)
			return
		case *gast.Strikethrough:
			next := style
			next.strike = true
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				walk(child, next)
			}
			return
		case *ast.RawHTML:
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(n.Text(src)))), "<br") {
				appendText("\n", style)
			}
			return
		case *gast.FootnoteLink:
			style.href = fmt.Sprintf("#fn-%d", n.Index)
			style.color = c.Theme().Accent
			appendText(fmt.Sprintf("[%d]", n.Index), style)
			return
		case *emojiast.Emoji:
			appendText(string(n.Value.Unicode), style)
			return
		case *ast.Image:
			return // drawn as a block by mdParagraph
		}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			walk(child, style)
		}
	}
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		walk(child, style)
	}
	return spans
}

// fontFor returns the font family a style asks for.
func fontFor(style mdStyle) string {
	if style.mono {
		return "monospace"
	}
	return ""
}

// mdImages collects the image nodes of a paragraph, including ones wrapped in a
// link.
func mdImages(parent ast.Node) []*ast.Image {
	var images []*ast.Image
	_ = ast.Walk(parent, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if image, ok := node.(*ast.Image); ok {
			images = append(images, image)
		}
		return ast.WalkContinue, nil
	})
	return images
}

// mdCodeText joins a code block's lines.
func mdCodeText(block ast.Node, src []byte) string {
	var lines []string
	if node, ok := block.(*ast.FencedCodeBlock); ok {
		lines = segmentsText(node.Lines(), src)
	} else if node, ok := block.(*ast.CodeBlock); ok {
		lines = segmentsText(node.Lines(), src)
	}
	return strings.Join(lines, "")
}

func segmentsText(segments *text.Segments, src []byte) []string {
	if segments == nil {
		return nil
	}
	lines := make([]string, 0, segments.Len())
	for i := 0; i < segments.Len(); i++ {
		segment := segments.At(i)
		lines = append(lines, string(segment.Value(src)))
	}
	return lines
}

// highlightCode splits code into lines of colored spans, using chroma's GitHub
// style when the language is recognized, else plain monospace.
func highlightCode(code, language string, dark bool) [][]ui.Span {
	style := styles.Get("github")
	if dark {
		style = styles.Get("github-dark")
	}
	lexer := lexers.Get(language)
	if lexer == nil {
		lexer = lexers.Analyse(code)
	}
	if lexer == nil {
		return plainCodeLines(code)
	}
	tokens, err := chroma.Tokenise(lexer, nil, code)
	if err != nil {
		return plainCodeLines(code)
	}
	lines := [][]ui.Span{{}}
	for _, token := range tokens {
		entry := style.Get(token.Type)
		color := ui.Color{}
		if entry.Colour.IsSet() {
			color = ui.Hex(entry.Colour.String())
		}
		weight := 0
		if entry.Bold == chroma.Yes {
			weight = 600
		}
		italic := entry.Italic == chroma.Yes
		parts := strings.Split(token.Value, "\n")
		for i, part := range parts {
			if i > 0 {
				lines = append(lines, []ui.Span{})
			}
			if part == "" {
				continue
			}
			lines[len(lines)-1] = append(lines[len(lines)-1], ui.Span{
				Text: part, Size: 12, Font: "monospace", Color: color, Weight: weight, Italic: italic,
			})
		}
	}
	if strings.HasSuffix(code, "\n") && len(lines) > 1 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// plainCodeLines is the fallback without a lexer.
func plainCodeLines(code string) [][]ui.Span {
	lines := strings.Split(strings.TrimSuffix(code, "\n"), "\n")
	out := make([][]ui.Span, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			out = append(out, nil)
			continue
		}
		out = append(out, []ui.Span{{Text: line, Size: 12, Font: "monospace"}})
	}
	return out
}
