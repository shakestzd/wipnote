package webcache

import (
	"strings"

	"golang.org/x/net/html"
)

// walk calls fn for n and every node under it.
func walk(n *html.Node, fn func(*html.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walk(child, fn)
	}
}

// findFunc is the first node under n, in document order, that match accepts.
func findFunc(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findFunc(child, match); found != nil {
			return found
		}
	}
	return nil
}

// find is the first element named tag under n.
func find(n *html.Node, tag string) *html.Node {
	return findFunc(n, func(n *html.Node) bool { return n.Data == tag })
}

// attr is the value of n's attribute key, or empty.
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// textOf is the text under n exactly as written, with no Markdown marks.
func textOf(n *html.Node) string {
	var out strings.Builder
	walk(n, func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
		}
	})
	return out.String()
}

// fence renders a <pre> as a fenced code block, with the language its class names.
func fence(n *html.Node) string {
	lang := ""
	walk(n, func(n *html.Node) {
		if n.Type != html.ElementNode || lang != "" {
			return
		}
		for _, class := range strings.Fields(attr(n, "class")) {
			if rest, ok := strings.CutPrefix(class, "language-"); ok {
				lang = rest
			}
		}
	})
	body := strings.Trim(textOf(n), "\n")
	mark := "```"
	for strings.Contains(body, mark) {
		mark += "`"
	}
	return mark + lang + "\n" + body + "\n" + mark
}

// wrap puts mark on both sides of text, keeping the spaces around it outside the marks.
func wrap(text, mark string) string {
	core := strings.TrimSpace(text)
	if core == "" {
		return text
	}
	lead := text[:len(text)-len(strings.TrimLeft(text, " \n"))]
	tail := text[len(strings.TrimRight(text, " \n")):]
	return lead + mark + core + mark + tail
}

// prefix puts first before the first line of text and rest before every other non-blank line.
func prefix(text, first, rest string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		switch {
		case i == 0:
			lines[i] = first + line
		case line != "" || strings.TrimSpace(rest) != "":
			lines[i] = strings.TrimRight(rest+line, " ")
		}
	}
	return strings.Join(lines, "\n")
}
