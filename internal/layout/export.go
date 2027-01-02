package layout

import (
	"fmt"
	"slices"
	"strings"
)

// ExportOptions 指定导出的内容层。Layers 为空时只导出正文。
type ExportOptions struct{ Layers []ContentLayer }

type renderHints struct {
	title  string
	sheets bool
	styles map[string]BlockStyle
}

type BlockStyle struct {
	listGroup    int
	Layer        ContentLayer
	Lang, Marker string
	index, flat  bool
}

func SetStyle(d *Document, id string, s BlockStyle) {
	if s.Layer == LayerBody {
		s.Layer = ""
	}
	if s == (BlockStyle{}) {
		return
	}
	if d.hints == nil {
		d.hints = &renderHints{}
	}
	if d.hints.styles == nil {
		d.hints.styles = make(map[string]BlockStyle)
	}
	d.hints.styles[id] = s
}

func (d *Document) style(b Block) BlockStyle {
	var s BlockStyle
	if d.hints != nil {
		s = d.hints.styles[b.ID]
	}
	if page := PageNumber(b); page > 0 && page <= len(d.Pages) && d.Pages[page-1].Hidden {
		s.Layer = LayerInvisible
	}
	if s.Layer == "" {
		switch b.Type {
		case BlockHeader, BlockFooter, BlockPageNumber:
			s.Layer = LayerFurniture
		case BlockNote:
			s.Layer = LayerNotes
		default:
			s.Layer = LayerBody
		}
	}
	return s
}

func (o ExportOptions) allows(layer ContentLayer) bool {
	if len(o.Layers) == 0 {
		return layer == LayerBody
	}
	return slices.Contains(o.Layers, layer)
}

func (d *Document) isWorkbook() bool {
	if d.hints != nil && d.hints.sheets {
		return true
	}
	for _, b := range d.Blocks {
		for _, r := range b.Regions {
			if r.Range != "" {
				return true
			}
		}
	}
	return false
}

// 有目标的说明随目标块一起输出，避免重复。
func (b Block) isLinkedCaption() bool {
	return b.Type == BlockCaption && b.TargetID != ""
}

func (d *Document) captions() map[string][]Block {
	out := map[string][]Block{}
	for _, b := range d.Blocks {
		if b.isLinkedCaption() {
			out[b.TargetID] = append(out[b.TargetID], b)
		}
	}
	return out
}

func captionText(captions []Block) string {
	var parts []string
	for _, c := range captions {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n")
}

// ToMarkdown 将正文导出为 Markdown。
func (d *Document) ToMarkdown() string { return ExportMarkdown(d) }

// ToMarkdownWithOptions 将指定内容层导出为 Markdown。
func (d *Document) ToMarkdownWithOptions(o ExportOptions) string {
	return ExportMarkdownWithOptions(d, o)
}

// ExportMarkdown 将正文导出为 Markdown。
func ExportMarkdown(doc *Document) string { return ExportMarkdownWithOptions(doc, ExportOptions{}) }

func codeFence(text, lang string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + text + "\n" + fence
}

func listLine(b Block, s BlockStyle) string {
	marker := s.Marker
	if marker == "" {
		marker = "-"
	}
	return strings.Repeat("  ", min(max(1, b.Level)-1, 64)) + marker + " " + b.Text
}

// ExportMarkdownWithOptions 将指定内容层导出为 Markdown。
func ExportMarkdownWithOptions(doc *Document, o ExportOptions) string {
	if doc == nil {
		return ""
	}
	var out strings.Builder
	caps := doc.captions()
	sheets := doc.isWorkbook()
	page := 0
	writeSheets := func(n int) {
		if !sheets {
			return
		}
		for page < min(n, len(doc.Pages)) {
			sheet := doc.Pages[page]
			if sheet.Name != "" && (!sheet.Hidden || o.allows(LayerInvisible)) {
				fmt.Fprintf(&out, "\n## %s\n\n", sheet.Name)
			}
			page++
		}
	}
	lastList, lastGroup := 0, 0
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if !o.allows(s.Layer) || b.isLinkedCaption() {
			continue
		}
		writeSheets(PageNumber(b))
		if lastList > 0 {
			lines := lastList
			if b.Type == BlockList {
				lines = max(0, lastList-min(64, max(1, b.Level)))
				if lastList == b.Level && s.listGroup != lastGroup {
					lines = 1
				}
			}
			out.WriteString(strings.Repeat("\n", lines))
		}
		lastList = 0
		text := b.Text
		switch b.Type {
		case BlockTitle:
			text = "# " + text
		case BlockHeading:
			text = strings.Repeat("#", min(6, max(1, b.Level))) + " " + text
		case BlockList:
			out.WriteString(listLine(b, s) + "\n")
			lastList, lastGroup = max(1, min(64, b.Level)), s.listGroup
			continue
		case BlockCode:
			text = codeFence(text, s.Lang)
		case BlockFormula:
			text = "$$" + text + "$$"
		case BlockImage, BlockChart, BlockSeal:
			caption := captionText(caps[b.ID])
			if caption == "" && b.Type != BlockChart {
				caption = b.Text
			}
			if b.URI != "" {
				fmt.Fprintf(&out, "![%s](%s)\n\n", caption, b.URI)
			} else if caption != "" {
				fmt.Fprintf(&out, "[%s]\n\n", caption)
			}
			text = tableMarkdown(b.Table)
			if text == "" && b.URI == "" && caption == "" {
				text = b.Text
			}
		case BlockTable:
			if caption := captionText(caps[b.ID]); caption != "" {
				out.WriteString(caption + "\n\n")
			}
			text = tableMarkdown(b.Table)
		}
		if strings.TrimSpace(text) != "" {
			out.WriteString(text + "\n\n")
		}
	}
	writeSheets(len(doc.Pages))
	return strings.TrimRight(out.String(), "\n") + "\n"
}

// tableMarkdown 不修改源表。合并区域即使没有独立文字也保留其占用的行列。
func tableMarkdown(t *Table) string {
	return tableMarkdownParts(t, 0)[0]
}

// maxRows 为 0 时导出完整表格。分块时按可见数据行计数，每段复用表头。
func tableMarkdownParts(t *Table, maxRows int) []string {
	if t == nil {
		return []string{""}
	}
	if len(t.Rows) == 0 {
		return []string{t.HTML}
	}
	width := 0
	for _, row := range t.Rows {
		width = max(width, len(row))
	}
	keepRow, keepCol := make([]bool, len(t.Rows)), make([]bool, width)
	for i, row := range t.Rows {
		for j, text := range row {
			if strings.TrimSpace(text) != "" {
				keepRow[i], keepCol[j] = true, true
			}
		}
	}
	for _, m := range t.Merges {
		markSpan(keepRow, m[0], m[2])
		markSpan(keepCol, m[1], m[3])
	}
	visible := 0
	for _, keep := range keepRow {
		if keep {
			visible++
		}
	}
	split := maxRows > 0 && visible-1 > maxRows
	var columns []int
	for col, keep := range keepCol {
		if keep {
			columns = append(columns, col)
		}
	}
	// 复用一行缓冲，避免为删除空列后的表格再建一份二维数组。
	var out strings.Builder
	var parts []string
	var header string
	count := 0
	cells := make([]string, len(columns))
	for i, row := range t.Rows {
		if !keepRow[i] {
			continue
		}
		for j, col := range columns {
			cells[j] = ""
			if col < len(row) {
				cells[j] = row[col]
			}
		}
		if count == 0 {
			writeMarkdownRow(&out, cells)
			if split {
				header = out.String()
			} else {
				for j := range cells {
					cells[j] = "---"
				}
				writeMarkdownRow(&out, cells)
			}
		} else {
			if split && count > maxRows {
				parts = append(parts, out.String())
				out.Reset()
				out.WriteString(header)
				count = 1
			}
			writeMarkdownRow(&out, cells)
		}
		count++
	}
	return append(parts, out.String())
}

// 按剩余长度裁剪，避免外部传入的跨度与起点相加溢出。
func markSpan(keep []bool, start, count int) {
	if start < 0 || start >= len(keep) {
		return
	}
	for i := range min(count, len(keep)-start) {
		keep[start+i] = true
	}
}

func MarkWorkbook(d *Document) { d.hints = &renderHints{sheets: true} }
