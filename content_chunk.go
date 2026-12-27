package cooldoc

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultContentChunkMaxRunes 是普通检索分块的默认字符上限。
	DefaultContentChunkMaxRunes = 900
	// DefaultContentTableMaxRows 是单个表格分块允许包含的默认数据行数。
	DefaultContentTableMaxRows = 100
)

// ContentChunkOptions 控制 content_list 到知识库分块的兼容策略。
// 零值默认口径：900 rune、表格每段 100 个数据行、过滤
// 页眉/页脚/目录，图片和公式只使用已有的文字信息。
type ContentChunkOptions struct {
	// MaxRunes 指定普通分块字符上限；小于等于零时使用 900。
	MaxRunes int
	// TableMaxRows 指定表格每段的数据行上限；小于等于零时使用 100。
	TableMaxRows int
	// NoiseLabels 指定不进入检索的 label；nil 使用页眉、页脚和目录默认值，
	// 非 nil 空切片可显式关闭噪声过滤。
	NoiseLabels []string
}

// ContentChunk 是 content_list 的知识库检索分块，字段与历史
// knowledgeChunkSpan 对齐，便于迁移时无损映射来源位置和阅读顺序。
type ContentChunk struct {
	// Content 是进入向量检索的纯文本内容。
	Content string `json:"content"`
	// ChunkIndex 保留历史序号字段；content_list 路径保持零值。
	ChunkIndex int64 `json:"chunk_index,omitempty"`
	// CharStart 保留历史字符起点字段；content_list 路径保持零值。
	CharStart int64 `json:"char_start,omitempty"`
	// CharEnd 保留历史字符终点字段；content_list 路径保持零值。
	CharEnd int64 `json:"char_end,omitempty"`
	// TokenEstimate 保留历史 token 估算字段；由上层需要时填充。
	TokenEstimate int64 `json:"token_estimate,omitempty"`
	// HeadingPath 是用“ > ”连接的章节路径。
	HeadingPath string `json:"heading_path,omitempty"`
	// PageIdx 是分块首个元素的页码。
	PageIdx int64 `json:"page_idx,omitempty"`
	// OrderIndex 是分块首个元素的阅读顺序。
	OrderIndex int64 `json:"order_index,omitempty"`
	// BBox 是同组元素边界框的并集。
	BBox *BBox `json:"bbox,omitempty"`
}

// ChunkDocument 直接按表格行分块，不需要先导出再解析 Markdown。
func ChunkDocument(doc *Document, options ContentChunkOptions) []ContentChunk {
	options = normalizeContentChunkOptions(options)
	return chunkItems(contentItems(doc, "", options.TableMaxRows), options, true)
}

// ChunkContentList 将已有的检索条目分块。
// 相邻且章节路径、标题层级、来源及 label 相同的文本先合并；普通内容再按
// rune 数切分，表格按数据行切分并在每段重复标题、表头和脚注。
func ChunkContentList(items []Item, options ContentChunkOptions) []ContentChunk {
	return chunkItems(items, normalizeContentChunkOptions(options), false)
}

func chunkItems(items []Item, options ContentChunkOptions, tablesSplit bool) []ContentChunk {
	if len(items) == 0 {
		return nil
	}
	noiseLabels := contentChunkNoiseLabels(options.NoiseLabels)
	chunks := make([]ContentChunk, 0)
	for len(items) > 0 {
		item, count := nextContentGroup(items, options.MaxRunes)
		items = items[count:]
		if noiseLabels[item.Label] {
			continue
		}
		var parts []string
		switch {
		case item.Type != ItemTypeTable:
			parts = splitContentChunkText(ItemToText(item), options.MaxRunes)
		case tablesSplit:
			parts = []string{ItemToText(item)}
		default:
			parts = splitTableMarkdown(item.TableBody, options.TableMaxRows)
			for i, body := range parts {
				item.TableBody = body
				parts[i] = ItemToText(item)
			}
		}
		for _, part := range parts {
			if strings.TrimSpace(part) == "" {
				continue
			}
			chunks = append(chunks, newContentChunk(item, part))
		}
	}
	return chunks
}

// normalizeContentChunkOptions 填充零值选项对应的生产默认值。
func normalizeContentChunkOptions(options ContentChunkOptions) ContentChunkOptions {
	if options.MaxRunes <= 0 {
		options.MaxRunes = DefaultContentChunkMaxRunes
	}
	if options.TableMaxRows <= 0 {
		options.TableMaxRows = DefaultContentTableMaxRows
	}
	return options
}

// contentChunkNoiseLabels 构造本次分块使用的噪声标签集合。
func contentChunkNoiseLabels(labels []string) map[string]bool {
	if labels == nil {
		labels = []string{"page_header", "page_footer", "document_index"}
	}
	result := make(map[string]bool, len(labels))
	for _, label := range labels {
		if label = strings.TrimSpace(label); label != "" {
			result[label] = true
		}
	}
	return result
}

// nextContentGroup 合并同一章节的连续正文，返回合并结果和已消费的条目数。
func nextContentGroup(items []Item, maxRunes int) (Item, int) {
	first := items[0]
	if first.Type != ItemTypeText {
		return first, 1
	}
	plain := first.TextLevel == 0 && len(first.SectionPath) == 0
	var text strings.Builder
	size, count := 0, 1
	for _, next := range items[1:] {
		if next.Type != ItemTypeText || next.Label != first.Label || next.Source != first.Source ||
			next.TextLevel != first.TextLevel || !slices.Equal(next.SectionPath, first.SectionPath) {
			break
		}
		if count == 1 {
			text.WriteString(first.Text)
			size = utf8.RuneCountInString(first.Text)
		}
		// 纯文本没有章节边界，提前按长度断开，避免拼出整篇文章。
		if plain {
			n := utf8.RuneCountInString(next.Text)
			if size+1+n > maxRunes {
				break
			}
			size += n
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
			size++
		}
		text.WriteString(next.Text)
		first.BBox = unionContentChunkBBox(first.BBox, next.BBox)
		count++
	}
	if count > 1 {
		first.Text = text.String()
	}
	return first, count
}

// splitContentChunkText 按 rune 数切分普通内容，避免按字节截断中文或其他
// 多字节字符；空白片段由调用方过滤。
func splitContentChunkText(text string, maxRunes int) []string {
	if !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	var parts []string
	start, count := 0, 0
	for pos := range text {
		if count == maxRunes {
			parts = append(parts, text[start:pos])
			start, count = pos, 0
		}
		count++
	}
	return append(parts, text[start:])
}

const tableInlineMarks = "<[*`\\_&"

// 特殊行内标记（例如 <br>、链接和代码）会影响 GFM 提取的文本。
// 只有需要拆分且可能改变内容的表格才沿用 Markdown 解析。
func contentTableBodies(t *Table, maxRows int) []string {
	if maxRows <= 0 || t == nil {
		return tableMarkdownParts(t, 0)
	}
	if len(t.Rows) == 0 {
		return splitTableMarkdown(t.HTML, maxRows)
	}
	if len(t.Rows)-1 <= maxRows {
		return tableMarkdownParts(t, 0)
	}
	for _, row := range t.Rows {
		if isTableSeparatorRow(row) {
			return splitTableMarkdown(tableMarkdown(t), maxRows)
		}
		for _, cell := range row {
			if strings.ContainsAny(cell, tableInlineMarks) {
				return splitTableMarkdown(tableMarkdown(t), maxRows)
			}
		}
	}
	return tableMarkdownParts(t, maxRows)
}

func splitTableMarkdown(md string, maxRows int) []string {
	if strings.Count(md, "\n") <= maxRows {
		return []string{md}
	}
	if lines := plainTableLines(md); lines != nil {
		if len(lines)-2 <= maxRows {
			return []string{md}
		}
		var parts []string
		for batch := range slices.Chunk(lines[2:], maxRows) {
			parts = append(parts, lines[0]+"\n"+strings.Join(batch, "\n"))
		}
		return parts
	}
	rows := ParseMarkdownTable(md)
	if len(rows)-1 <= maxRows {
		return []string{md}
	}
	var parts []string
	for batch := range slices.Chunk(rows[1:], maxRows) {
		segment := append([][]string{rows[0]}, batch...)
		parts = append(parts, RenderMarkdownTable(segment))
	}
	return parts
}

// 只复用本库格式的普通表格行。遇到转义、行内语法、缺列或非标准空白时交给 GFM。
func plainTableLines(md string) []string {
	if !strings.HasPrefix(md, "| ") || strings.ContainsAny(md, tableInlineMarks+"\r") {
		return nil
	}
	lines := strings.Split(md, "\n")
	width := strings.Count(lines[0], "|") - 1
	if width < 1 || len(lines) < 3 || len(lines[1]) != 1+6*width || lines[1] != "|"+strings.Repeat(" --- |", width) {
		return nil
	}
	for i, line := range lines {
		if i == 1 {
			continue
		}
		if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") || len(line) < 4 || isTableSeparatorLine(line) {
			return nil
		}
		count := 0
		for field := range strings.SplitSeq(line[1:len(line)-1], "|") {
			if len(field) < 2 || field[0] != ' ' || field[len(field)-1] != ' ' || strings.TrimSpace(field) != field[1:len(field)-1] {
				return nil
			}
			count++
		}
		if count != width {
			return nil
		}
	}
	return lines
}

// newContentChunk 从来源 Item 复制检索内容与溯源元数据。
func newContentChunk(item Item, content string) ContentChunk {
	return ContentChunk{
		Content:     content,
		HeadingPath: ItemHeadingPath(item),
		PageIdx:     item.PageIdx,
		OrderIndex:  item.OrderIndex,
		BBox:        cloneContentChunkBBox(item.BBox),
	}
}

// unionContentChunkBBox 返回两个边界框的并集，并始终返回独立副本。
func unionContentChunkBBox(a, b *BBox) *BBox {
	if a == nil {
		return cloneContentChunkBBox(b)
	}
	if b == nil {
		return cloneContentChunkBBox(a)
	}
	return &BBox{
		Left:   min(a.Left, b.Left),
		Top:    min(a.Top, b.Top),
		Right:  max(a.Right, b.Right),
		Bottom: max(a.Bottom, b.Bottom),
	}
}

// cloneContentChunkBBox 复制边界框，防止调用方修改输出时污染历史 Item。
func cloneContentChunkBBox(bbox *BBox) *BBox {
	if bbox == nil {
		return nil
	}
	copy := *bbox
	return &copy
}
