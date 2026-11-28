package webcache

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// skipped elements hold no text a reader sees.
var skipped = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "svg": true,
	"iframe": true, "canvas": true, "head": true, "object": true, "embed": true,
}

// blocks are the elements that start a new block in the Markdown.
var blocks = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "body": true, "dd": true,
	"details": true, "div": true, "dl": true, "dt": true, "fieldset": true, "figcaption": true,
	"figure": true, "footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "header": true, "hr": true, "html": true, "li": true, "main": true,
	"nav": true, "ol": true, "p": true, "pre": true, "section": true, "summary": true,
	"table": true, "ul": true,
}

var (
	spaceRun   = regexp.MustCompile(`[ \t\r\n\f]+`)
	blankLines = regexp.MustCompile(`\n{3,}`)
)

// converter turns one parsed page into Markdown. base resolves relative links.
type converter struct{ base *url.URL }

// Markdown converts an HTML document to Markdown and returns the page title.
// With whole false it converts the page's <main> (or role=main, or its one
// <article>) when the page has one, which drops menus and footers. With whole
// true, or with no such element, it converts the whole body.
func Markdown(doc *html.Node, base *url.URL, whole bool) (title, md string) {
	c := converter{base: base}
	root := doc
	if !whole {
		if main := mainOf(doc); main != nil {
			root = main
		}
	}
	md = strings.TrimSpace(blankLines.ReplaceAllString(c.children(root), "\n\n"))
	title = strings.TrimSpace(spaceRun.ReplaceAllString(textOf(find(doc, "title")), " "))
	if title == "" {
		title = strings.TrimSpace(c.inlineAll(find(doc, "h1")))
	}
	return title, md
}

// mainOf is the element that holds the page's main content, or nil.
func mainOf(doc *html.Node) *html.Node {
	if n := find(doc, "main"); n != nil {
		return n
	}
	if n := findFunc(doc, func(n *html.Node) bool { return attr(n, "role") == "main" }); n != nil {
		return n
	}
	var articles []*html.Node
	walk(doc, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "article" {
			articles = append(articles, n)
		}
	})
	if len(articles) == 1 {
		return articles[0]
	}
	return nil
}

// children renders n's children: runs of inline content become paragraphs
// and each block element renders as its own block.
func (c converter) children(n *html.Node) string {
	if n == nil {
		return ""
	}
	var out, run strings.Builder
	flush := func() {
		if text := strings.TrimSpace(run.String()); text != "" {
			out.WriteString(text + "\n\n")
		}
		run.Reset()
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && skipped[child.Data] {
			continue
		}
		if child.Type == html.ElementNode && blocks[child.Data] {
			flush()
			if text := strings.TrimSpace(c.block(child)); text != "" {
				out.WriteString(text + "\n\n")
			}
			continue
		}
		run.WriteString(c.inline(child))
	}
	flush()
	return out.String()
}

// block renders one block element.
func (c converter) block(n *html.Node) string {
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		text := strings.TrimSpace(c.inlineAll(n))
		if text == "" {
			return ""
		}
		return strings.Repeat("#", int(n.Data[1]-'0')) + " " + text
	case "pre":
		return fence(n)
	case "ul", "ol":
		return c.list(n)
	case "blockquote":
		return prefix(strings.TrimSpace(c.children(n)), "> ", "> ")
	case "table":
		return c.table(n)
	case "hr":
		return "---"
	}
	return c.children(n)
}

// list renders the items of a <ul> or <ol>, nested content indented under its item.
func (c converter) list(n *html.Node) string {
	var out strings.Builder
	i := 0
	for item := n.FirstChild; item != nil; item = item.NextSibling {
		if item.Type != html.ElementNode || item.Data != "li" {
			continue
		}
		i++
		mark := "- "
		if n.Data == "ol" {
			mark = fmt.Sprintf("%d. ", i)
		}
		body := strings.TrimSpace(blankLines.ReplaceAllString(c.children(item), "\n\n"))
		if body == "" {
			continue
		}
		out.WriteString(prefix(body, mark, strings.Repeat(" ", len(mark))) + "\n")
	}
	return out.String()
}

// table renders a table as a pipe table, the first row as its header.
func (c converter) table(n *html.Node) string {
	var rows [][]string
	walk(n, func(row *html.Node) {
		if row.Type != html.ElementNode || row.Data != "tr" {
			return
		}
		var cells []string
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
				text := strings.TrimSpace(c.inlineAll(cell))
				cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(text, "\n", " "), "|", `\|`))
			}
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	})
	var out strings.Builder
	for i, cells := range rows {
		out.WriteString("| " + strings.Join(cells, " | ") + " |\n")
		if i == 0 {
			out.WriteString("|" + strings.Repeat(" --- |", len(cells)) + "\n")
		}
	}
	return out.String()
}

// inlineAll renders all of n's content as inline text, block children included.
func (c converter) inlineAll(n *html.Node) string {
	if n == nil {
		return ""
	}
	var out strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		out.WriteString(c.inline(child))
	}
	return out.String()
}

// inline renders one node as inline Markdown.
func (c converter) inline(n *html.Node) string {
	if n.Type == html.TextNode {
		return spaceRun.ReplaceAllString(n.Data, " ")
	}
	if n.Type != html.ElementNode || skipped[n.Data] {
		return ""
	}
	inner := c.inlineAll(n)
	switch n.Data {
	case "br":
		return "\n"
	case "strong", "b":
		return wrap(inner, "**")
	case "em", "i":
		return wrap(inner, "*")
	case "code", "kbd", "samp":
		return wrap(textOf(n), "`")
	case "a":
		return c.link(strings.TrimSpace(inner), attr(n, "href"))
	case "img":
		if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
			return "![" + alt + "](" + c.resolve(attr(n, "src")) + ")"
		}
		return ""
	}
	if blocks[n.Data] {
		return " " + inner + " "
	}
	return inner
}

// link renders a link; one with no text, or one that only moves within the page, renders as its text.
func (c converter) link(text, href string) string {
	href = strings.TrimSpace(href)
	if text == "" || href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
		return text
	}
	return "[" + text + "](" + c.resolve(href) + ")"
}

// resolve makes a link absolute against the page's address.
func (c converter) resolve(ref string) string {
	if c.base == nil {
		return ref
	}
	u, err := c.base.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ref
	}
	return u.String()
}
