package layout

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// ParseMarkdownTable 读取 GFM 表格，缺少表头分隔行时按管道符拆列。
func ParseMarkdownTable(md string) [][]string {
	source := []byte(md)
	parser := goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()
	doc := parser.Parse(text.NewReader(source))
	var rows [][]string
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		if table, ok := node.(*extast.Table); ok {
			rows = append(rows, ExtractMarkdownTableRows(table, source)...)
		}
	}
	if len(rows) == 0 {
		return parseMarkdownTableLoose(md)
	}
	return rows
}

// 非标准表格只收集非空字段，不处理转义。
func parseMarkdownTableLoose(md string) [][]string {
	var rows [][]string
	for line := range strings.SplitSeq(md, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "|") || isTableSeparatorLine(line) {
			continue
		}
		var cells []string
		for part := range strings.SplitSeq(line, "|") {
			if value := strings.TrimSpace(part); value != "" {
				cells = append(cells, value)
			}
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	return rows
}

func isTableSeparatorLine(line string) bool {
	return strings.Trim(line, "|-: \t") == ""
}

// escapeMarkdownTableCell 转义单元格内的管道符并压平换行，
// 保证渲染结果仍是合法的 GFM 表格（单元格内容不允许出现裸管道符与换行）。
func escapeMarkdownTableCell(text string) string {
	text = strings.ReplaceAll(text, "|", `\|`)
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return text
}

// RenderMarkdownTable 只渲染传入的行，不额外添加表头或分隔行。
func RenderMarkdownTable(rows [][]string) string {
	var out strings.Builder
	for _, row := range rows {
		writeMarkdownRow(&out, row)
	}
	return out.String()
}

func writeMarkdownRow(out *strings.Builder, row []string) {
	if out.Len() > 0 {
		out.WriteByte('\n')
	}
	out.WriteByte('|')
	for i, cell := range row {
		if i > 0 {
			out.WriteByte('|')
		}
		out.WriteByte(' ')
		out.WriteString(escapeMarkdownTableCell(strings.TrimSpace(cell)))
		out.WriteByte(' ')
	}
	out.WriteByte('|')
}

// goldmark 已按转义后的管道符划分单元格，取文本时再还原字面量。
func ExtractMarkdownTableRows(table *extast.Table, source []byte) [][]string {
	var rows [][]string
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		switch row.(type) {
		case *extast.TableHeader, *extast.TableRow:
		default:
			continue
		}
		cells := make([]string, 0, row.ChildCount())
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			value := strings.TrimSpace(InlinePlainText(cell, source))
			cells = append(cells, strings.ReplaceAll(value, `\|`, "|"))
		}
		if !isTableSeparatorRow(cells) {
			rows = append(rows, cells)
		}
	}
	return rows
}

func isTableSeparatorRow(cells []string) bool {
	for _, cell := range cells {
		marks := strings.Trim(strings.TrimSpace(cell), ":")
		if marks == "" || strings.Trim(marks, "-") != "" {
			return false
		}
	}
	return true
}

// addMerge 只清空真实合并区域的非锚点值。无效范围不修改原表。
func AddMerge(t *Table, r, c, h, w int) bool {
	if r < 0 || c < 0 || h <= 0 || w <= 0 || r > len(t.Rows)-h {
		return false
	}
	for _, row := range t.Rows[r : r+h] {
		if c > len(row)-w {
			return false
		}
	}
	t.Merges = append(t.Merges, [4]int{r, c, h, w})
	clear(t.Rows[r][c+1 : c+w])
	for _, row := range t.Rows[r+1 : r+h] {
		clear(row[c : c+w])
	}
	return true
}

// InlinePlainText 提取行内节点树的纯文本：保留字面内容，
// 去除加粗/斜体等 Markdown 修饰符号；软换行转空格，硬换行转换行符。
func InlinePlainText(node ast.Node, source []byte) string {
	var sb strings.Builder
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		switch t := n.(type) {
		case *ast.Text:
			sb.Write(t.Segment.Value(source))
			if t.HardLineBreak() {
				sb.WriteString("\n")
			} else if t.SoftLineBreak() {
				sb.WriteString(" ")
			}
		case *ast.String:
			sb.Write(t.Value)
		default:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c)
			}
		}
	}
	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		walk(c)
	}
	return sb.String()
}
