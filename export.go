package cooldoc

import (
	"fmt"
	"strings"
)

type ExportOptions struct{ Layers []ContentLayer }

type renderHints struct {
	title  string
	sheets bool
	styles map[string]blockStyle
}
type blockStyle struct {
	listGroup    int
	layer        ContentLayer
	lang, marker string
	index, flat  bool
}

func (d *Document) setStyle(id string, s blockStyle) {
	if s.layer == LayerBody {
		s.layer = ""
	}
	if s == (blockStyle{}) {
		return
	}
	if d.hints == nil {
		d.hints = &renderHints{}
	}
	if d.hints.styles == nil {
		d.hints.styles = make(map[string]blockStyle)
	}
	d.hints.styles[id] = s
}
func (d *Document) style(b Block) blockStyle {
	var s blockStyle
	if d.hints != nil {
		s = d.hints.styles[b.ID]
	}
	if s.layer == "" {
		switch b.Type {
		case BlockHeader, BlockFooter, BlockPageNumber:
			s.layer = LayerFurniture
		case BlockNote:
			s.layer = LayerNotes
		default:
			s.layer = LayerBody
		}
	}
	return s
}
func (o ExportOptions) allows(layer ContentLayer) bool {
	if len(o.Layers) == 0 {
		return layer == LayerBody
	}
	for _, l := range o.Layers {
		if layer == l {
			return true
		}
	}
	return false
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

func (d *Document) captions() map[string][]Block {
	out := map[string][]Block{}
	for _, b := range d.Blocks {
		if b.Type == BlockCaption && b.TargetID != "" {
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

func (d *Document) ToMarkdown() string { return ExportMarkdown(d) }
func (d *Document) ToMarkdownWithOptions(o ExportOptions) string {
	return ExportMarkdownWithOptions(d, o)
}
func ExportMarkdown(doc *Document) string { return ExportMarkdownWithOptions(doc, ExportOptions{}) }

func codeFence(text, lang string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + text + "\n" + fence
}
func listLine(b Block, s blockStyle) string {
	marker := s.marker
	if marker == "" {
		marker = "-"
	}
	return strings.Repeat("  ", max(0, min(max(1, b.Level)-1, 64))) + marker + " " + b.Text
}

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
			if name := doc.Pages[page].Name; name != "" {
				fmt.Fprintf(&out, "\n## %s\n\n", name)
			}
			page++
		}
	}
	lastList, lastGroup := 0, 0
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if !o.allows(s.layer) || (b.Type == BlockCaption && b.TargetID != "") {
			continue
		}
		writeSheets(b.page())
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
			text = codeFence(text, s.lang)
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
	if t == nil {
		return ""
	}
	if len(t.Rows) == 0 {
		return t.HTML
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
		for i := m[0]; i >= 0 && i < len(keepRow) && i-m[0] < m[2]; i++ {
			keepRow[i] = true
		}
		for j := m[1]; j >= 0 && j < width && j-m[1] < m[3]; j++ {
			keepCol[j] = true
		}
	}
	rows := make([][]string, 0, len(t.Rows))
	cols := 0
	for _, keep := range keepCol {
		if keep {
			cols++
		}
	}
	for i, row := range t.Rows {
		if !keepRow[i] {
			continue
		}
		if cols == width && len(row) == width {
			rows = append(rows, row)
			continue
		}
		filtered := make([]string, 0, cols)
		for j, keep := range keepCol {
			if keep {
				val := ""
				if j < len(row) {
					val = row[j]
				}
				filtered = append(filtered, val)
			}
		}
		rows = append(rows, filtered)
	}
	return RenderMarkdownTable(normalizeTableSeparator(rows))
}
