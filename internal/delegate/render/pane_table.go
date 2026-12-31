package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Split only unescaped pipes outside matching backtick runs.
func tableCells(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(s); {
		switch s[i] {
		case '\\':
			if i+1 < len(s) {
				if s[i+1] != '|' {
					cell.WriteByte('\\')
				}
				cell.WriteByte(s[i+1])
				i += 2
				continue
			}
		case '`':
			n := runLen(s, i)
			end := i + n
			if j := codeEnd(s, end, n); j >= 0 {
				end = j + n
			}
			cell.WriteString(s[i:end])
			i = end
			continue
		case '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
			i++
			continue
		}
		cell.WriteByte(s[i])
		i++
	}
	if cell.Len() > 0 {
		cells = append(cells, strings.TrimSpace(cell.String()))
	}
	return cells
}

func (v *viewer) markdown(text string, sty *lineStyle) string {
	lines := strings.Split(text, "\n")
	var out []string
	for i := 0; i < len(lines); {
		if sty.fence == nil && i+2 < len(lines) && strings.Contains(lines[i+1], "|") && sepRe.MatchString(lines[i+1]) {
			head := tableCells(lines[i])
			if len(head) > 1 && len(head) == len(tableCells(lines[i+1])) {
				rows := [][]string{head}
				for j := i + 2; j < len(lines); j++ {
					cells := tableCells(lines[j])
					if len(cells) != len(head) {
						break
					}
					rows = append(rows, cells)
				}
				if len(rows) > 1 {
					out = append(out, v.table(rows))
					i += len(rows) + 1
					continue
				}
			}
		}
		if v.colour {
			out = append(out, sty.style(lines[i], v.cols, true))
		} else {
			sty.fenced(lines[i])
			out = append(out, v.wrap(lines[i]))
		}
		i++
	}
	return strings.Join(out, "\n")
}

func (v *viewer) cell(text string, bold bool) string {
	if !v.colour {
		return text
	}
	if bold {
		return styleInline(text, styles.bold, 0)
	}
	return styleInline(text, styles.plain, 0)
}

func (v *viewer) table(rows [][]string) string {
	widths := make([]int, len(rows[0]))
	total := 2 * (len(widths) - 1)
	for _, row := range rows {
		for j, text := range row {
			width := ansi.StringWidth(v.cell(text, false))
			if width > widths[j] {
				total += width - widths[j]
				widths[j] = width
			}
		}
	}
	var lines []string
	if v.cols > 0 && total > v.cols {
		for _, row := range rows[1:] {
			lines = append(lines, v.tableBlock(rows[0], row))
		}
		return strings.Join(lines, "\n\n")
	}
	for i, row := range rows {
		var line strings.Builder
		for j, text := range row {
			s := v.cell(text, i == 0)
			line.WriteString(s)
			if j+1 < len(row) {
				line.WriteString(strings.Repeat(" ", widths[j]-ansi.StringWidth(s)+2))
			}
		}
		lines = append(lines, line.String())
	}
	return strings.Join(lines, "\n")
}

func (v *viewer) tableBlock(head, row []string) string {
	lines := []string{ansi.Wrap(v.cell(row[0], true), v.cols, "")}
	for j := 1; j < len(head); j++ {
		label := "  " + v.cell(head[j], false) + ": "
		indent := ansi.StringWidth(label)
		if indent >= v.cols {
			lines = append(lines, ansi.Wrap(strings.TrimSpace(label), v.cols, ""))
			label = strings.Repeat(" ", min(2, v.cols-1))
			indent = len(label)
		}
		value := ansi.Wrap(v.cell(row[j], false), v.cols-indent, "")
		lines = append(lines, label+strings.ReplaceAll(value, "\n", "\n"+strings.Repeat(" ", indent)))
	}
	return strings.Join(lines, "\n")
}
