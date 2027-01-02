package layout

import (
	"fmt"
	"html"
	"strings"
)

// ToHTML 将正文导出为完整的 HTML 文档。
func (d *Document) ToHTML() string { return ExportHTML(d) }

// ToHTMLWithOptions 将指定内容层导出为 HTML。
func (d *Document) ToHTMLWithOptions(o ExportOptions) string { return ExportHTMLWithOptions(d, o) }

// ExportHTML 将正文导出为完整的 HTML 文档。
func ExportHTML(d *Document) string { return ExportHTMLWithOptions(d, ExportOptions{}) }

// ExportHTMLWithOptions 将指定内容层导出为 HTML。
func ExportHTMLWithOptions(d *Document, o ExportOptions) string {
	var out strings.Builder
	title := ""
	if d == nil {
		d = NewDocument()
	}
	if d.hints != nil {
		title = d.hints.title
	}
	for _, b := range d.Blocks {
		if b.Type == BlockTitle {
			title = b.Text
			break
		}
	}
	fmt.Fprintf(&out, "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>%s</title>\n</head>\n<body>\n", html.EscapeString(title))
	caps := d.captions()
	sheets := d.isWorkbook()
	page := 0
	var tags []string
	closeList := func(level int) {
		for len(tags) > level {
			out.WriteString("</li>\n</" + tags[len(tags)-1] + ">\n")
			tags = tags[:len(tags)-1]
		}
	}
	for _, b := range d.Blocks {
		s := d.style(b)
		if !o.allows(s.Layer) || b.isLinkedCaption() {
			continue
		}
		if b.Type != BlockList {
			closeList(0)
		}
		if sheets && PageNumber(b) > page && PageNumber(b) <= len(d.Pages) {
			page = PageNumber(b)
			fmt.Fprintf(&out, "<h2>%s</h2>\n", html.EscapeString(d.Pages[page-1].Name))
		}
		text := html.EscapeString(b.Text)
		cap := html.EscapeString(captionText(caps[b.ID]))
		switch b.Type {
		case BlockTitle, BlockHeading:
			level := min(6, max(1, b.Level))
			fmt.Fprintf(&out, "<h%d>%s</h%d>\n", level, text, level)
		case BlockList:
			depth := max(1, min(b.Level, len(tags)+1))
			tag := "ul"
			if s.Marker != "" {
				tag = "ol"
			}
			closeList(depth)
			if len(tags) == depth && tags[depth-1] != tag {
				closeList(depth - 1)
			}
			if len(tags) < depth {
				tags = append(tags, tag)
				out.WriteString("<" + tag + ">\n")
			} else {
				out.WriteString("</li>\n")
			}
			out.WriteString("<li>" + text)
		case BlockCode:
			attr := ""
			if s.Lang != "" {
				attr = " data-lang=\"" + html.EscapeString(s.Lang) + "\""
			}
			fmt.Fprintf(&out, "<pre><code%s>%s</code></pre>\n", attr, text)
		case BlockFormula:
			fmt.Fprintf(&out, "<p><span class=\"formula\">%s</span></p>\n", text)
		case BlockImage, BlockChart, BlockSeal:
			if cap == "" {
				cap = text
			}
			out.WriteString("<figure>\n")
			if b.URI != "" {
				fmt.Fprintf(&out, "<img src=\"%s\" alt=\"%s\">\n", html.EscapeString(b.URI), cap)
			} else {
				out.WriteString("<div class=\"image-placeholder\">[图片]</div>\n")
			}
			if cap != "" {
				out.WriteString("<figcaption>" + cap + "</figcaption>\n")
			}
			out.WriteString("</figure>\n")
			writeHTMLTable(&out, b.Table)
		case BlockTable:
			if cap != "" {
				out.WriteString("<p>" + cap + "</p>\n")
			}
			writeHTMLTable(&out, b.Table)
		default:
			out.WriteString("<p>" + text + "</p>\n")
		}
	}
	closeList(0)
	out.WriteString("</body>\n</html>\n")
	return out.String()
}

func writeHTMLTable(out *strings.Builder, t *Table) {
	if t == nil {
		return
	}
	if len(t.Rows) == 0 {
		out.WriteString(html.EscapeString(t.HTML))
		return
	}
	spans := map[[2]int][2]int{}
	for _, m := range t.Merges {
		for r := m[0]; r >= 0 && r < len(t.Rows) && r-m[0] < m[2]; r++ {
			for c := m[1]; c >= 0 && c < len(t.Rows[r]) && c-m[1] < m[3]; c++ {
				spans[[2]int{r, c}] = [2]int{}
			}
		}
		spans[[2]int{m[0], m[1]}] = [2]int{m[2], m[3]}
	}
	out.WriteString("<table>\n")
	section := ""
	for r, row := range t.Rows {
		tag, next := "td", "tbody"
		if r < t.HeaderRows {
			tag, next = "th", "thead"
		}
		if next != section {
			if section != "" {
				out.WriteString("</" + section + ">\n")
			}
			out.WriteString("<" + next + ">\n")
			section = next
		}
		out.WriteString("<tr>")
		for c, text := range row {
			span, ok := spans[[2]int{r, c}]
			if ok && span[0] == 0 {
				continue
			}
			out.WriteString("<" + tag)
			if span[0] > 1 {
				fmt.Fprintf(out, " rowspan=\"%d\"", span[0])
			}
			if span[1] > 1 {
				fmt.Fprintf(out, " colspan=\"%d\"", span[1])
			}
			out.WriteString(">" + html.EscapeString(text) + "</" + tag + ">")
		}
		out.WriteString("</tr>\n")
	}
	out.WriteString("</" + section + ">\n</table>\n")
}
