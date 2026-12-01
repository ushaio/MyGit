package main

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"mygit/kit"
)

type markdownHTML map[string][]*nethtml.Node

func htmlAttribute(node *nethtml.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func (s *settings) mdHTML(c *ui.Context, source string) {
	doc := s.gh.browse.document
	if doc.html == nil {
		doc.html = map[string][]*nethtml.Node{}
	}
	nodes, ok := doc.html[source]
	if !ok {
		var err error
		nodes, err = nethtml.ParseFragment(strings.NewReader(source), &nethtml.Node{Type: nethtml.ElementNode, Data: "div", DataAtom: atom.Div})
		if err != nil {
			components.Text(c, err.Error()).Wrap().TextColor(c.Theme().Danger)
			return
		}
		doc.html[source] = nodes
	}
	for _, node := range nodes {
		s.mdHTMLBlock(c, node)
	}
}

func (s *settings) mdHTMLBlock(c *ui.Context, node *nethtml.Node) {
	if node.Type == nethtml.CommentNode || node.Data == "script" || node.Data == "style" {
		return
	}
	if node.Type == nethtml.TextNode && strings.TrimSpace(node.Data) == "" {
		return
	}
	switch node.Data {
	case "div", "section", "article":
		ui.Column(c).FillWidth().Shrink(0).Gap(c.Theme().Space(2)).Children(func() {
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				s.mdHTMLBlock(c, child)
			}
		})
	default:
		alignment := ui.Start
		if htmlAttribute(node, "align") == "center" {
			alignment = ui.Center
		}
		ui.Column(c).FillWidth().Shrink(0).AlignItems(alignment).Gap(c.Theme().Space(2)).Children(func() {
			runs := []mdRun{}
			var images []*nethtml.Node
			var walk func(*nethtml.Node, mdStyle)
			walk = func(n *nethtml.Node, style mdStyle) {
				if n.Type == nethtml.CommentNode || n.Data == "script" || n.Data == "style" {
					return
				}
				if n.Type == nethtml.TextNode {
					runs = append(runs, mdRun{span: ui.Span{Text: n.Data, Size: style.size, Weight: style.weight, Italic: style.italic, Color: style.color}, href: style.href})
					return
				}
				switch n.Data {
				case "img":
					images = append(images, n)
					return
				case "br":
					runs = append(runs, mdRun{span: ui.Span{Text: "\n", Size: style.size}})
					return
				case "strong", "b":
					style.weight = 600
				case "em", "i":
					style.italic = true
				case "a":
					style.href = htmlAttribute(n, "href")
					style.color = c.Theme().Accent
				case "h1":
					style.size = 28
					style.weight = 600
				case "h2":
					style.size = 22
					style.weight = 600
				}
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					walk(child, style)
				}
			}
			walk(node, mdStyle{size: 14})
			if len(runs) > 0 {
				s.mdRich(c, runs).FillWidth().TextAlign(alignment).LineHeight(1.6)
			}
			if len(images) > 0 {
				ui.Row(c).FillWidth().Wrap().Justify(alignment).AlignItems(ui.Center).Gap(c.Theme().Space(2)).Children(func() {
					for _, img := range images {
						destination := htmlAttribute(img, "src")
						if source := s.readmeImage(destination); source != nil {
							element := s.mdImageElement(c, source).Label(htmlAttribute(img, "alt"))
							if width, err := strconv.ParseFloat(htmlAttribute(img, "width"), 32); err == nil && width > 0 {
								element.Width(min(float32(width), s.gh.browse.readmeWidth))
							}
							if img.Parent != nil && img.Parent.Data == "a" {
								s.mdLinkAction(c, element, htmlAttribute(img.Parent, "href"))
							}
						} else {
							label := htmlAttribute(img, "alt")
							address := s.readmeImageURL(destination)
							if address == "" {
								components.Text(c, s.text("不支持的图片地址：")+label).FontSize(12).TextColor(c.Theme().TextMuted)
							} else if s.assets.failed[address] {
								components.Text(c, s.text("图片加载失败：")+label).FontSize(12).TextColor(c.Theme().TextMuted)
								if components.Button(c, s.text("重试"), components.ButtonLink).Clicked() {
									delete(s.assets.failed, address)
									c.Invalidate()
								}
							} else {
								components.Text(c, s.text("图片加载中：")+label).FontSize(12).TextColor(c.Theme().TextMuted)
							}
						}
					}
				})
			}
		})
	}
}
