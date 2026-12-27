package cooldoc

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// ParseMarkdown 解析 GFM Markdown。一级标题作为文档标题，其他标题按层级生成章节。
func ParseMarkdown(data []byte) (*Document, error) { return finishLayout(buildMarkdown(data)) }

func buildMarkdown(source []byte) (*layoutBuilder, error) {
	doc := newLayout("markdown")
	parser := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	astDoc := parser.Parse(text.NewReader(source))

	for node := astDoc.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Heading:
			title := strings.TrimSpace(extractInlinePlainText(n, source))
			if title == "" {
				continue
			}
			if n.Level == 1 {
				ref := doc.AddTitle(title, nil, nil)
				markFlatHeading(doc, ref)
			} else {
				ref := doc.AddHeading(int64(n.Level-1), title, nil, nil)
				markFlatHeading(doc, ref)
			}
		case *extast.Table:
			rows := extractMarkdownTableRows(n, source)
			if len(rows) == 0 {
				continue
			}
			doc.addRowTable(&Table{Rows: rows, HeaderRows: 1}, nil, nil)
		case *ast.FencedCodeBlock:
			code := fencedCodeText(n, source)
			if strings.TrimSpace(code) == "" {
				continue
			}
			doc.AddCode(code, string(n.Language(source)), nil, nil)
		case *ast.CodeBlock:
			code := strings.TrimSpace(collectCodeBlockLines(n, source))
			if code == "" {
				continue
			}
			doc.AddCode(code, "", nil, nil)
		case *ast.List:
			group := doc.AddListGroup("", nil)
			appendMarkdownList(doc, group, n, source)
		case *ast.HTMLBlock:
			// 内嵌 HTML 只并入正文，忽略片段自身的页眉等内容。
			furniture := doc.Furniture.Children
			if err := appendHTML(doc, []byte(renderMarkdownBlockText(n, source))); err != nil {
				return nil, err
			}
			doc.Furniture.Children = furniture
		case *ast.ThematicBreak:
			// 分隔线没有可检索语义。
		default:
			var imageText strings.Builder
			for _, image := range markdownImages(n) {
				alt := strings.TrimSpace(extractInlinePlainText(image, source))
				imageText.WriteString(alt)
				caption := cmp.Or(strings.TrimSpace(string(image.Title)), alt)
				addPicturePlaceholder(doc, string(image.Destination), caption, nil)
			}
			// 纯图片段落的替代文本已作为说明处理。
			blockText := strings.TrimSpace(extractInlinePlainText(n, source))
			if blockText == "" || blockText == strings.TrimSpace(imageText.String()) {
				continue
			}
			ref := doc.AddText(LabelText, blockText, nil, nil)
			paragraph := &doc.Texts[ref.Idx]
			paragraph.Formatting, paragraph.Hyperlink = markdownInlineMeta(n)
		}
	}
	return doc, nil
}

func markFlatHeading(doc *layoutBuilder, ref nodeRef) {
	doc.Texts[ref.Idx].FlatHeading = true
}

// extractInlinePlainText 提取行内节点树的纯文本：保留字面内容，
// 去除加粗/斜体等 Markdown 修饰符号；软换行转空格，硬换行转换行符。
func extractInlinePlainText(node ast.Node, source []byte) string {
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

// markdownImages 收集块中的图片节点，保持源码出现顺序。
func markdownImages(node ast.Node) []*ast.Image {
	var images []*ast.Image
	_ = ast.Walk(node, func(current ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if image, ok := current.(*ast.Image); ok {
				images = append(images, image)
			}
		}
		return ast.WalkContinue, nil
	})
	return images
}

// markdownInlineMeta 合并块内样式，保留第一个链接。
func markdownInlineMeta(node ast.Node) (*Formatting, string) {
	var formatting Formatting
	hyperlink := ""
	_ = ast.Walk(node, func(current ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch inline := current.(type) {
		case *ast.Emphasis:
			if inline.Level >= 2 {
				formatting.Bold = true
			} else {
				formatting.Italic = true
			}
		case *extast.Strikethrough:
			formatting.Strikethrough = true
		case *ast.Link:
			if hyperlink == "" {
				hyperlink = string(inline.Destination)
			}
		}
		return ast.WalkContinue, nil
	})
	if formatting == (Formatting{}) {
		return nil, hyperlink
	}
	return &formatting, hyperlink
}

// addPicturePlaceholder 追加无法直接读取像素数据的外部图片占位，并把标题
// 说明保存为图片说明。
func addPicturePlaceholder(doc *layoutBuilder, uri, caption string, parent *nodeRef) nodeRef {
	uri = strings.TrimSpace(uri)
	path, _, _ := strings.Cut(uri, "?")
	path, _, _ = strings.Cut(path, "#")
	ext := strings.ToLower(filepath.Ext(path))
	mimeType := documentMIMEForExt(ext)
	if strings.HasPrefix(uri, "data:") {
		if end := strings.IndexAny(uri, ";,"); end > len("data:") {
			mimeType = uri[len("data:"):end]
		}
	}
	ref := doc.AddPicture(&ImageRef{Mimetype: mimeType, Dpi: defaultImageDPI, Size: &ImageSize{}, URI: uri}, nil, parent)
	doc.addCaption(ref, strings.TrimSpace(caption), nil)
	return ref
}

// appendMarkdownList 把 goldmark 列表转为 list_group + 逐项 list_item；
// 嵌套列表作为子分组挂到所属列表项下。
func appendMarkdownList(doc *layoutBuilder, group nodeRef, list *ast.List, source []byte) {
	ordered := list.IsOrdered()
	start := 1
	if list.Start > 0 {
		start = list.Start
	}
	for li, idx := list.FirstChild(), 0; li != nil; li = li.NextSibling() {
		marker := ""
		enumerated := false
		if ordered {
			idx++
			enumerated = true
			marker = fmt.Sprintf("%d.", start+idx-1)
		}
		ref := doc.AddListItem(group, markdownListItemText(li, source), enumerated, marker, nil)
		formatting, hyperlink := markdownInlineMeta(li)
		doc.Texts[ref.Idx].Formatting = formatting
		doc.Texts[ref.Idx].Hyperlink = hyperlink
		for child := li.FirstChild(); child != nil; child = child.NextSibling() {
			if sub, ok := child.(*ast.List); ok {
				subGroup := doc.AddListGroup("", &ref)
				appendMarkdownList(doc, subGroup, sub, source)
			}
		}
	}
}

// markdownListItemText 取列表项内除嵌套列表外的内容文本（保留源码行标记）。
func markdownListItemText(li ast.Node, source []byte) string {
	var lines []string
	for child := li.FirstChild(); child != nil; child = child.NextSibling() {
		if _, ok := child.(*ast.List); ok {
			continue // 嵌套列表由 appendMarkdownList 单独处理
		}
		collectMarkdownBlockLines(child, source, &lines)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// fencedCodeText 取围栏代码块的代码内容（不含围栏行与语言标记），
// 围栏表达由简化器统一补齐。
func fencedCodeText(node *ast.FencedCodeBlock, source []byte) string {
	var b strings.Builder
	if segs := node.Lines(); segs != nil {
		for i := 0; i < segs.Len(); i++ {
			seg := segs.At(i)
			b.Write(seg.Value(source))
		}
	}
	return strings.TrimRight(b.String(), "\r\n")
}

// collectCodeBlockLines 收集缩进代码块的代码行。
func collectCodeBlockLines(node ast.Node, source []byte) string {
	var lines []string
	if segs := node.Lines(); segs != nil {
		for i := 0; i < segs.Len(); i++ {
			seg := segs.At(i)
			line := strings.TrimRight(string(seg.Value(source)), "\r\n")
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// renderMarkdownBlockText 把块级节点还原为保留原始 Markdown 语法的文本：
// 叶子块按源码区间切取原文（保留列表标记、引用前缀等），容器块（列表/引用）
// 递归子块后按行拼接。
func renderMarkdownBlockText(node ast.Node, source []byte) string {
	lines := make([]string, 0, 8)
	collectMarkdownBlockLines(node, source, &lines)
	return strings.Join(lines, "\n")
}

// collectMarkdownBlockLines 递归收集块级节点的源码文本行。
// 引用与列表的源码区间保留原始标记（列表/引用/代码块统一文本化）。
func collectMarkdownBlockLines(node ast.Node, source []byte, lines *[]string) {
	if segs := node.Lines(); segs != nil && segs.Len() > 0 {
		for i := 0; i < segs.Len(); i++ {
			seg := segs.At(i)
			line := strings.TrimRight(string(seg.Value(source)), "\r\n")
			if strings.TrimSpace(line) != "" {
				*lines = append(*lines, line)
			}
		}
		return
	}
	// 容器块（列表/引用等）无自身文本行，递归处理子块
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		collectMarkdownBlockLines(child, source, lines)
	}
}
