package markup

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// htmlBrSentinel 区分显式换行和源码换行，连续的 <br> 表示分段。
const htmlBrSentinel = "\ue000"

// htmlBlockTags 列出单独生成布局块的标签。
var htmlBlockTags = map[string]bool{
	"address": true, "details": true, "dl": true, "figure": true,
	"footer": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "ol": true, "p": true, "pre": true,
	"summary": true, "table": true, "ul": true,
}

// htmlInlineTags 中的标签将子树文本并入当前段落。
var htmlInlineTags = map[string]bool{
	"a": true, "abbr": true, "b": true, "bdi": true, "bdo": true,
	"cite": true, "code": true, "data": true, "del": true, "dfn": true,
	"em": true, "i": true, "ins": true, "kbd": true, "mark": true,
	"q": true, "s": true, "samp": true, "small": true, "span": true,
	"strong": true, "sub": true, "sup": true, "u": true, "var": true,
}

// htmlDisplayNoneRe 内联样式中 display:none 的匹配（隐藏元素判定之一）。
var htmlDisplayNoneRe = regexp.MustCompile(`(?i)display\s*:\s*none`)

// htmlNewlineSpacesRe 匹配换行及两侧空格。
var htmlNewlineSpacesRe = regexp.MustCompile(` *\n *`)

// htmlLeadingIntRe 提取属性值开头连续数字（colspan/rowspan 解析容错）。
var htmlLeadingIntRe = regexp.MustCompile(`^\d+`)

// ParseHTML 解析正文和表格，保留图片引用，忽略脚本和隐藏元素。
func ParseHTML(data []byte) (*layout.Document, error) { return layout.Finish(buildHTML(data)) }

func buildHTML(data []byte) (*layout.Builder, error) {
	doc := layout.NewBuilder("html")
	if err := appendHTML(doc, data); err != nil {
		return nil, err
	}
	return doc, nil
}

func appendHTML(doc *layout.Builder, data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("cooldoc: 解析 html 失败: %w", err)
	}
	body := htmlFindElement(root, "body")
	if body == nil {
		body = root
	}
	hasBodyHeading := htmlFindAnyHeading(body) != nil
	if title := htmlFindElement(root, "title"); title != nil {
		if value := strings.TrimSpace(htmlElementText(title)); value != "" {
			furniture := doc.FurnitureRef()
			doc.AddTitle(value, nil, &furniture)
		}
	}
	p := &htmlParser{doc: doc, hasDocumentHeading: hasBodyHeading}
	p.walk(body, nil)
	setTreeContentLayer(doc, doc.Furniture.Children, layout.LayerFurniture)
	return nil
}

// htmlParser HTML 遍历状态：标题平铺，首个标题前的块挂 furniture。
type htmlParser struct {
	doc                *layout.Builder
	hasDocumentHeading bool
	seenHeading        bool
}

// htmlInlineBuf 段落行内文本缓冲：收集行内标签与文本节点的纯文本，
// <br> 以哨兵记录；hyperlink 记录段落内首个链接目标。
type htmlInlineBuf struct {
	text strings.Builder
	htmlInlineStyle
}

type htmlInlineStyle struct {
	hyperlink     string
	formatting    layout.Formatting
	hasFormatting bool
}

// addText 在相邻的非空文本片段间补一个空格。
func (b *htmlInlineBuf) addText(s string) {
	if s == "" {
		return
	}
	if b.text.Len() > 0 && !strings.HasSuffix(b.text.String(), " ") && !strings.HasPrefix(s, " ") {
		b.text.WriteByte(' ')
	}
	b.text.WriteString(s)
}

// addBR 追加一个 <br> 哨兵。
func (b *htmlInlineBuf) addBR() {
	b.text.WriteString(htmlBrSentinel)
}

// nearestHeadingParent 在首标题之前返回 furniture，之后标题与正文均平铺到 body。
func (p *htmlParser) nearestHeadingParent() *layout.NodeRef {
	if p.hasDocumentHeading && !p.seenHeading {
		ref := p.doc.FurnitureRef()
		return &ref
	}
	return nil
}

// walk 累积行内文本，遇到块级标签时先输出前面的文本。
func (p *htmlParser) walk(n *html.Node, parent *layout.NodeRef) {
	buf := &htmlInlineBuf{}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			buf.addText(htmlCollapseSpaces(c.Data))
		case c.Type != html.ElementNode:
			// 注释等非元素节点不产出内容
		case htmlIsSuppressed(c):
			// script/style/隐藏子树整体忽略
		case c.Data == "br":
			buf.addBR()
		case c.Data == "img":
			p.flushInline(buf, parent)
			p.emitImageAlt(c, parent)
		case htmlBlockTags[c.Data]:
			p.flushInline(buf, parent)
			p.handleBlock(c, parent)
		case htmlInlineTags[c.Data]:
			// 行内标签极少见地包裹了块级内容时退化为递归遍历，避免块结构丢失
			if htmlContainsBlock(c) {
				p.flushInline(buf, parent)
				p.walk(c, parent)
			} else {
				p.collectInline(c, buf)
			}
		default:
			// div/section 等通用容器：含块级后代时递归遍历，否则按行内文本并入段落
			if htmlContainsBlock(c) {
				p.flushInline(buf, parent)
				p.walk(c, parent)
			} else {
				p.collectInline(c, buf)
			}
		}
	}
	p.flushInline(buf, parent)
}

// collectInline 把元素子树的文本并入行内缓冲（保留 <br> 哨兵与首个链接目标）。
func (p *htmlParser) collectInline(n *html.Node, buf *htmlInlineBuf) {
	switch {
	case n.Type == html.TextNode:
		buf.addText(htmlCollapseSpaces(n.Data))
	case n.Type != html.ElementNode:
		// 注释等非元素节点不产出内容
	case htmlIsSuppressed(n):
		// 隐藏/脚本子树整体忽略
	case n.Data == "br":
		buf.addBR()
	case n.Data == "a":
		if buf.hyperlink == "" {
			if href := strings.TrimSpace(htmlAttr(n, "href")); href != "" {
				buf.hyperlink = href
			}
		}
		p.collectChildrenInline(n, buf)
	case n.Data == "strong" || n.Data == "b":
		buf.hasFormatting = true
		buf.formatting.Bold = true
		p.collectChildrenInline(n, buf)
	case n.Data == "em" || n.Data == "i":
		buf.hasFormatting = true
		buf.formatting.Italic = true
		p.collectChildrenInline(n, buf)
	case n.Data == "u" || n.Data == "ins":
		buf.hasFormatting = true
		buf.formatting.Underline = true
		p.collectChildrenInline(n, buf)
	case n.Data == "s" || n.Data == "del":
		buf.hasFormatting = true
		buf.formatting.Strikethrough = true
		p.collectChildrenInline(n, buf)
	default:
		p.collectChildrenInline(n, buf)
	}
}

// collectChildrenInline 递归收集元素全部子节点进行内缓冲。
func (p *htmlParser) collectChildrenInline(n *html.Node, buf *htmlInlineBuf) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		p.collectInline(c, buf)
	}
}

// flushInline 把行内缓冲按 <br> 规则切分产出 text 元素：单个哨兵为段内换行，
// 连续两个以上为分段；段落整体的首个链接目标写入 Hyperlink。
// parent 为 nil 时挂最近的标题父节点（对齐 markdown.go 的标题父挂接模式）。
func (p *htmlParser) flushInline(buf *htmlInlineBuf, parent *layout.NodeRef) {
	if parent == nil {
		parent = p.nearestHeadingParent()
	}
	text, hyperlink := buf.text.String(), buf.hyperlink
	formatting, hasFormatting := buf.formatting, buf.hasFormatting
	*buf = htmlInlineBuf{}
	for _, seg := range splitByHtmlBR(text) {
		ref := p.doc.AddText(layout.LabelText, seg, nil, parent)
		if hyperlink != "" {
			p.doc.Texts[ref.Idx].Hyperlink = hyperlink
		}
		if hasFormatting {
			p.doc.Texts[ref.Idx].Formatting = &formatting
		}
	}
}

// splitByHtmlBR 将连续两个换行标记视为段落边界，忽略空段。
func splitByHtmlBR(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, htmlBrSentinel+htmlBrSentinel)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.ReplaceAll(part, htmlBrSentinel, "\n")
		part = htmlNewlineSpacesRe.ReplaceAllString(part, "\n")
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// handleBlock 按标签处理块级元素。
// parent 为 nil 时取最近的标题父节点：顶层块的挂接跟随当前标题栈。
func (p *htmlParser) handleBlock(n *html.Node, parent *layout.NodeRef) {
	if parent == nil {
		parent = p.nearestHeadingParent()
	}
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		p.handleHeading(n, parent)
	case "p", "address", "summary":
		p.handleParagraph(n, parent)
	case "ul", "ol":
		p.handleList(n, parent)
	case "dl":
		p.handleDescList(n, parent)
	case "pre":
		p.handlePre(n, parent)
	case "table":
		p.handleTable(n, parent)
	case "figure":
		p.handleFigure(n, parent)
	case "details", "footer":
		group := p.doc.AddSectionGroup(n.Data, parent)
		p.walk(n, &group)
	}
}

// handleHeading 处理 h1-h6：h1 产出 title 并清空层级栈（开启新文档级章节），
// h2-h6 产出 section_header（TextLevel 保持原始级别）；标题作为后续内容父节点。
func (p *htmlParser) handleHeading(n *html.Node, _ *layout.NodeRef) {
	buf := &htmlInlineBuf{}
	p.collectInline(n, buf)
	// 标题为单行语义：哨兵换行折叠为空格
	title := strings.Join(strings.Fields(strings.ReplaceAll(buf.text.String(), htmlBrSentinel, " ")), " ")
	if title == "" {
		return
	}
	level := int(n.Data[1] - '0')
	p.seenHeading = true
	if level == 1 {
		ref := p.doc.AddTitle(title, nil, nil)
		markFlatHeading(p.doc, ref)
	} else {
		ref := p.doc.AddHeading(int64(level-1), title, nil, nil)
		markFlatHeading(p.doc, ref)
	}
}

// handleParagraph 处理 p/address/summary：行内文本按 <br> 规则切分产出
// text 元素，段内嵌套 img 的 alt 兜底产出 caption 文本。
func (p *htmlParser) handleParagraph(n *html.Node, parent *layout.NodeRef) {
	buf := &htmlInlineBuf{}
	p.collectInline(n, buf)
	p.flushInline(buf, parent)
	p.emitNestedImages(n, parent)
}

// emitNestedImages 产出块元素子树内 img 的 alt 文本（跳过嵌套表格/图片容器，
// 避免与其各自分支重复产出）。
func (p *htmlParser) emitNestedImages(n *html.Node, parent *layout.NodeRef) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || htmlIsSuppressed(c) {
			continue
		}
		switch c.Data {
		case "img":
			p.emitImageAlt(c, parent)
		case "table", "figure":
			// 表格/图片容器内的图片由各自分支处理
		default:
			p.emitNestedImages(c, parent)
		}
	}
}

// emitImageAlt 为 img 产出 pictureNode 占位，alt 作为 captions 引用。
func (p *htmlParser) emitImageAlt(n *html.Node, parent *layout.NodeRef) {
	alt := strings.TrimSpace(htmlAttr(n, "alt"))
	if parent == nil {
		parent = p.nearestHeadingParent()
	}
	addPicturePlaceholder(p.doc, htmlAttr(n, "src"), alt, parent)
}

// handlePre 处理 pre 代码块：保留换行提取文本，语言从 class 的
// language-xxx / lang-xxx 前缀提取。
func (p *htmlParser) handlePre(n *html.Node, parent *layout.NodeRef) {
	code := strings.TrimSpace(htmlPreText(n))
	if code == "" {
		return
	}
	p.doc.AddCode(code, htmlCodeLanguage(n), nil, parent)
}

// htmlPreText 保留换行提取 pre 子树文本：文本节点原样保留，<br> 转换行，
// script/style 等隐藏子树跳过。
func htmlPreText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			return
		}
		if x.Type != html.ElementNode || htmlIsSuppressed(x) {
			return
		}
		if x.Data == "br" {
			b.WriteString("\n")
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

// htmlCodeLanguage 从 pre 及其内 code 元素的 class 中提取
// language-xxx / lang-xxx 形式的语言提示。
func htmlCodeLanguage(pre *html.Node) string {
	var classes []string
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		if x.Type != html.ElementNode {
			return
		}
		classes = append(classes, htmlClassList(x)...)
		// 仅深入 pre 自身与 code 子元素
		if x != pre && x.Data != "code" {
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(pre)
	for _, cl := range classes {
		for _, prefix := range []string{"language-", "lang-"} {
			if strings.HasPrefix(cl, prefix) {
				return strings.TrimPrefix(cl, prefix)
			}
		}
	}
	return ""
}

// handleList 将嵌套列表挂到所属列表项下，有序列表从 start 指定的编号开始。
func (p *htmlParser) handleList(n *html.Node, parent *layout.NodeRef) {
	ordered := n.Data == "ol"
	name := "list"
	start := 1
	if ordered {
		name = "ordered list"
		if s, err := strconv.Atoi(strings.TrimSpace(htmlAttr(n, "start"))); err == nil && s >= 0 {
			start = s
		}
	}
	group := p.doc.AddListGroup(name, parent)
	counter := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || htmlIsSuppressed(c) {
			continue
		}
		switch c.Data {
		case "li":
			text := htmlListItemText(c)
			marker, enumerated := "", false
			if ordered {
				counter++
				enumerated = true
				marker = fmt.Sprintf("%d.", start+counter-1)
			}
			if text == "" {
				// 空列表项不产出，其嵌套列表回退挂到列表分组
				for _, sub := range htmlNestedLists(c) {
					p.handleBlock(sub, &group)
				}
				continue
			}
			itemRef := p.doc.AddListItem(group, text, enumerated, marker, nil)
			for _, sub := range htmlNestedLists(c) {
				p.handleBlock(sub, &itemRef)
			}
		case "ul", "ol", "dl":
			// 兼容缺少外层 li 的嵌套列表。
			p.handleBlock(c, &group)
		}
	}
}

// htmlNestedLists 找列表项子树中的顶层嵌套列表（穿透 div 等容器，
// 不深入已找到的列表内部，避免重复展开）。
func htmlNestedLists(li *html.Node) []*html.Node {
	var out []*html.Node
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || htmlIsSuppressed(c) {
				continue
			}
			switch c.Data {
			case "ul", "ol", "dl":
				out = append(out, c)
			case "table", "figure":
				// 表格/图片容器内的列表由各自分支处理
			default:
				rec(c)
			}
		}
	}
	rec(li)
	return out
}

// htmlListItemText 提取列表项纯文本：排除嵌套列表/表格子树，
// 将列表项内连续空白折叠为单个空格。
func htmlListItemText(li *html.Node) string {
	var parts []string
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		switch {
		case x.Type == html.TextNode:
			if s := htmlCollapseSpaces(x.Data); s != "" {
				parts = append(parts, s)
			}
			return
		case x.Type != html.ElementNode:
			return
		case htmlIsSuppressed(x):
			return
		}
		switch x.Data {
		case "ul", "ol", "dl", "table", "figure":
			return // 嵌套列表/表格由独立分支处理
		case "br":
			return // 列表项为单行语义，显式换行并入空格
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(li)
	return strings.Join(parts, " ")
}

// handleDescList 将术语和解释放入同一列表，嵌套列表挂到对应项。
func (p *htmlParser) handleDescList(n *html.Node, parent *layout.NodeRef) {
	group := p.doc.AddListGroup("description list", parent)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || htmlIsSuppressed(c) {
			continue
		}
		switch c.Data {
		case "dt", "dd":
			text := htmlListItemText(c)
			if text == "" {
				continue
			}
			ref := p.doc.AddText(layout.LabelText, text, nil, &group)
			for _, sub := range htmlNestedLists(c) {
				p.handleBlock(sub, &ref)
			}
		case "ul", "ol", "dl":
			p.handleBlock(c, &group)
		}
	}
}

// handleFigure 处理 figure：img 产出图片占位，figcaption 优先、alt 兜底。
func (p *htmlParser) handleFigure(n *html.Node, parent *layout.NodeRef) {
	caption := ""
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "figcaption" && !htmlIsSuppressed(c) {
			buf := &htmlInlineBuf{}
			p.collectInline(c, buf)
			caption = strings.Join(strings.Fields(strings.ReplaceAll(buf.text.String(), htmlBrSentinel, " ")), " ")
			break
		}
	}
	img := htmlFindElement(n, "img")
	if img == nil {
		if strings.TrimSpace(caption) != "" {
			p.doc.AddText(layout.LabelCaption, strings.TrimSpace(caption), nil, parent)
		}
		return
	}
	if caption == "" {
		caption = strings.TrimSpace(htmlAttr(img, "alt"))
	}
	addPicturePlaceholder(p.doc, htmlAttr(img, "src"), strings.TrimSpace(caption), parent)
}

// handleTable 读取表头和表体，跳过嵌套表及已被合并区域占用的格子。
func (p *htmlParser) handleTable(n *html.Node, parent *layout.NodeRef) {
	rows := htmlTableRows(n)
	// 先算行列规模：row_header 行（全 th 且跨多行）不计入行数，colspan 计入列数
	numRows, numCols := 0, 0
	for _, row := range rows {
		colCount, rowHeader := 0, true
		for _, cell := range htmlRowCells(row) {
			colSpan, rowSpan := htmlCellSpans(cell)
			colCount += colSpan
			if cell.Data == "td" || rowSpan == 1 {
				rowHeader = false
			}
		}
		if colCount > numCols {
			numCols = colCount
		}
		if !rowHeader {
			numRows++
		}
	}
	if numRows == 0 || numCols == 0 {
		return
	}
	occupied := make([][]bool, numRows)
	for i := range occupied {
		occupied[i] = make([]bool, numCols)
	}
	cells := make([]layout.TableCell, 0, numRows*numCols)
	richCells := make([]htmlInlineStyle, 0, numRows*numCols)
	rowIdx, startRowSpan := -1, 0
	for _, row := range rows {
		colHeader, rowHeader := true, true
		for _, cell := range htmlRowCells(row) {
			_, rowSpan := htmlCellSpans(cell)
			if cell.Data == "td" {
				colHeader, rowHeader = false, false
			} else if rowSpan == 1 {
				rowHeader = false
			}
		}
		if !rowHeader {
			rowIdx++
			startRowSpan = 0
		} else {
			// row_header 行不占用数据行号，其后单元格行号顺延偏移
			startRowSpan++
		}
		colIdx := 0
		for _, cell := range htmlRowCells(row) {
			text := htmlCellText(cell)
			var rich htmlInlineBuf
			p.collectInline(cell, &rich)
			colSpan, rowSpan := htmlCellSpans(cell)
			if rowHeader {
				rowSpan--
			}
			// 跳过已被前方 rowspan 单元格占用的列
			for colIdx < numCols && rowIdx+startRowSpan < numRows && occupied[rowIdx+startRowSpan][colIdx] {
				colIdx++
			}
			for r := startRowSpan; r < startRowSpan+rowSpan; r++ {
				for c := 0; c < colSpan; c++ {
					if rowIdx+r < numRows && colIdx+c < numCols {
						occupied[rowIdx+r][colIdx+c] = true
					}
				}
			}
			cells = append(cells, layout.TableCell{
				Text:              text,
				RowSpan:           int64(rowSpan),
				ColSpan:           int64(colSpan),
				StartRowOffsetIdx: int64(rowIdx + startRowSpan),
				EndRowOffsetIdx:   int64(rowIdx + startRowSpan + rowSpan),
				StartColOffsetIdx: int64(colIdx),
				EndColOffsetIdx:   int64(colIdx + colSpan),
				ColumnHeader:      colHeader,
				RowHeader:         !colHeader && cell.Data == "th",
			})
			richCells = append(richCells, rich.htmlInlineStyle)
		}
	}
	tableRef := p.doc.AddTable(cells, int64(numRows), int64(numCols), nil, parent)
	for index, rich := range richCells {
		if !rich.hasFormatting && rich.hyperlink == "" {
			continue
		}
		cell := &cells[index]
		item := layout.TextNode{
			Parent: &tableRef, ContentLayer: layout.LayerBody, Label: layout.LabelText,
			Text: cell.Text, Hyperlink: rich.hyperlink,
		}
		if rich.hasFormatting {
			item.Formatting = &rich.formatting
		}
		ref := p.doc.StoreText(item)
		layout.SetCellRef(cell, &ref)
	}
}

// htmlTableRows 收集 table、thead 和 tbody 的直接子行。
func htmlTableRows(table *html.Node) []*html.Node {
	var rows []*html.Node
	for c := table.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		switch c.Data {
		case "tr":
			rows = append(rows, c)
		case "thead", "tbody":
			for cc := c.FirstChild; cc != nil; cc = cc.NextSibling {
				if cc.Type == html.ElementNode && cc.Data == "tr" {
					rows = append(rows, cc)
				}
			}
		}
	}
	return rows
}

// htmlRowCells 取表格行直接子级的 td/th 单元格（不递归，天然不支持嵌套表）。
func htmlRowCells(row *html.Node) []*html.Node {
	var cells []*html.Node
	for c := row.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
			cells = append(cells, c)
		}
	}
	return cells
}

// htmlCellSpans 取单元格 colspan/rowspan（缺省或非法时为 1）。
func htmlCellSpans(cell *html.Node) (int, int) {
	return htmlAttrInt(cell, "colspan"), htmlAttrInt(cell, "rowspan")
}

// htmlAttrInt 解析整型属性值：取开头连续数字，缺省/非法返回 1，超大值钳制
// 到 4096，避免异常跨度导致长循环。
func htmlAttrInt(n *html.Node, name string) int {
	if m := htmlLeadingIntRe.FindString(strings.TrimSpace(htmlAttr(n, name))); m != "" {
		if num, err := strconv.Atoi(m); err == nil {
			if num > 4096 {
				return 4096
			}
			return num
		}
	}
	return 1
}

// htmlCellText 保留 br 换行，在段落、列表项和嵌套单元格之间补空格。
func htmlCellText(cell *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		switch {
		case x.Type == html.TextNode:
			b.WriteString(strings.ReplaceAll(x.Data, htmlBrSentinel, "\n"))
			return
		case x.Type != html.ElementNode:
			return
		case htmlIsSuppressed(x):
			return
		}
		if x.Data == "br" {
			b.WriteString("\n")
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
		if x.Data == "p" || x.Data == "li" || x.Data == "th" || x.Data == "td" {
			b.WriteString(" ")
		}
	}
	rec(cell)
	return strings.TrimSpace(b.String())
}

// htmlAttr 取元素属性值（不存在返回空串）。
func htmlAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// htmlHasAttr 判断元素是否存在指定属性（无值属性如 hidden 也算存在）。
func htmlHasAttr(n *html.Node, name string) bool {
	for _, a := range n.Attr {
		if a.Key == name {
			return true
		}
	}
	return false
}

// htmlFindElement 深度优先查找第一个指定名称的元素（含起点自身）。
func htmlFindElement(n *html.Node, name string) *html.Node {
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, name) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := htmlFindElement(c, name); found != nil {
			return found
		}
	}
	return nil
}

// htmlFindAnyHeading 深度优先查找正文中的首个 h1-h6。
func htmlFindAnyHeading(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := htmlFindAnyHeading(child); found != nil {
			return found
		}
	}
	return nil
}

// htmlElementText 提取元素的可见纯文本并折叠空白。
func htmlElementText(n *html.Node) string {
	var parts []string
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.TextNode {
			if text := htmlCollapseSpaces(current.Data); text != "" {
				parts = append(parts, text)
			}
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return strings.Join(parts, " ")
}

// setTreeContentLayer 把指定根引用的完整子树设置为同一内容层。用于 HTML
// 首标题前内容：节点在构建时已挂 furniture，此处统一修正节点层与说明引用。
func setTreeContentLayer(doc *layout.Builder, refs []layout.NodeRef, layer layout.ContentLayer) {
	for _, ref := range refs {
		switch ref.Kind {
		case layout.RefTexts:
			if ref.Idx >= 0 && ref.Idx < int64(len(doc.Texts)) {
				doc.Texts[ref.Idx].ContentLayer = layer
				setTreeContentLayer(doc, doc.Texts[ref.Idx].Children, layer)
			}
		case layout.RefTables:
			if ref.Idx >= 0 && ref.Idx < int64(len(doc.Tables)) {
				doc.Tables[ref.Idx].ContentLayer = layer
				setTreeContentLayer(doc, doc.Tables[ref.Idx].Captions, layer)
				if doc.Tables[ref.Idx].Data != nil {
					for _, cell := range doc.Tables[ref.Idx].Data.TableCells {
						if ref := layout.CellRef(&cell); ref != nil {
							setTreeContentLayer(doc, []layout.NodeRef{*ref}, layer)
						}
					}
				}
				setTreeContentLayer(doc, doc.Tables[ref.Idx].Children, layer)
			}
		case layout.RefPictures:
			if ref.Idx >= 0 && ref.Idx < int64(len(doc.Pictures)) {
				doc.Pictures[ref.Idx].ContentLayer = layer
				setTreeContentLayer(doc, doc.Pictures[ref.Idx].Captions, layer)
				setTreeContentLayer(doc, doc.Pictures[ref.Idx].Children, layer)
			}
		case layout.RefGroups:
			if ref.Idx >= 0 && ref.Idx < int64(len(doc.Groups)) {
				doc.Groups[ref.Idx].ContentLayer = layer
				setTreeContentLayer(doc, doc.Groups[ref.Idx].Children, layer)
			}
		}
	}
}

// htmlIsSuppressed 判断是否跳过脚本、样式或隐藏元素的整个子树。
func htmlIsSuppressed(n *html.Node) bool {
	switch n.Data {
	case "script", "noscript", "style", "template", "head", "title":
		return true
	}
	if htmlHasAttr(n, "hidden") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(htmlAttr(n, "aria-hidden"))) {
	case "true", "1", "yes":
		return true
	}
	return htmlDisplayNoneRe.MatchString(htmlAttr(n, "style"))
}

// htmlContainsBlock 判断子树中是否包含块级标签或 img（决定通用容器
// 走递归遍历还是行内并入）。
func htmlContainsBlock(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || htmlIsSuppressed(c) {
			continue
		}
		if htmlBlockTags[c.Data] || c.Data == "img" || htmlContainsBlock(c) {
			return true
		}
	}
	return false
}

// htmlClassList 取元素 class 属性按空白切分的列表。
func htmlClassList(n *html.Node) []string {
	return strings.Fields(htmlAttr(n, "class"))
}

// htmlCollapseSpaces 将连续空白折叠为单个空格。
func htmlCollapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
