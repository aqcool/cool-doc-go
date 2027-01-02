package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"io"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/markup"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/ooxml"
)

// OOXML 命名空间 URL（按 Space 精确识别的元素才区分归属）。
const (
	// wordNS WordprocessingML 主命名空间。
	wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	// wordMathNS OMML 公式命名空间（m:oMath / m:t）。
	wordMathNS = "http://schemas.openxmlformats.org/officeDocument/2006/math"
	// wordW14NS Word 2010 扩展命名空间（w14:checkbox）。
	wordW14NS = "http://schemas.microsoft.com/office/word/2010/wordml"
)

// ParseDocx 解析 Word 文档，保留表格、图片、批注和脚注。
// 缺少标题样式时，根据段落字号和粗体推断标题。
func (options Options) ParseDocx(data []byte) (*layout.Document, error) {
	return layout.Finish(options.buildDocx(data))
}

func (options Options) buildDocx(data []byte) (*layout.Builder, error) {
	var err error
	data, err = ooxml.NormalizeStrictOOXMLPackage(data, options.MaxPartBytes, options.MaxDecodedBytes)
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 归一化 Strict DOCX 失败: %w", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	documentXML, err := readZipFileBytes(reader, "word/document.xml")
	if err != nil {
		return nil, err
	}
	if documentXML == nil {
		return nil, fmt.Errorf("word/document.xml not found")
	}
	// 辅助部件缺失/畸形不影响主解析，按无样式与无编号定义兜底
	stylesXML, _ := readZipFileBytes(reader, "word/styles.xml")
	numberingXML, _ := readZipFileBytes(reader, "word/numbering.xml")
	// 图片关系映射（rId → media 部件路径）与文档元数据（docProps/core.xml）：
	// 均为增强能力，缺失/畸形不影响主解析
	relsXML, _ := readZipFileBytes(reader, "word/_rels/document.xml.rels")
	imageRels := parseOOXMLRelationships(relsXML, "/image", "word")
	hyperlinkRels := parseDocxRelationshipTargets(relsXML, "/hyperlink", "word")
	chartRels := parseOOXMLRelationships(relsXML, "/chart", "word")
	diagramRels := parseOOXMLRelationships(relsXML, "/diagramData", "word")
	oleRels := parseOOXMLRelationships(relsXML, "/oleObject", "word")

	w := &docxWalker{
		doc:             layout.NewBuilder("docx"),
		styles:          parseWordStyles(stylesXML),
		numbering:       parseWordNumbering(numberingXML),
		parents:         map[int64]layout.NodeRef{},
		paraMetas:       map[int64]docxParaMeta{},
		reader:          reader,
		imageRels:       imageRels,
		hyperlinks:      hyperlinkRels,
		chartRels:       chartRels,
		diagramRels:     diagramRels,
		oleRels:         oleRels,
		maxImageBytes:   options.MaxImageBytes,
		mediaCache:      map[string]*layout.ImageRef{},
		commentTargets:  map[string][]layout.NodeRef{},
		footnoteTargets: map[string][]layout.NodeRef{},
		endnoteTargets:  map[string][]layout.NodeRef{},
	}
	w.doc.Meta = ooxmlCorePropsMeta(reader)
	if err := w.walkDocument(documentXML); err != nil {
		return nil, err
	}
	// 第一遍解析照旧，全文档无标题时对段落中间表示重跑标题判定并重建层级
	w.applyUnstyledHeadingFallback()
	// 脚注、批注与页眉页脚在正文树稳定后追加，避免附属内容参与标题 fallback。
	w.addWordFootnotes(reader)
	w.addWordEndnotes(reader)
	w.addWordComments(reader)
	w.addWordFurniture(documentXML, relsXML)
	return w.doc, nil
}

// readZipFileBytes 读取 zip 内指定条目的字节内容；条目不存在时返回 (nil, nil)。
func readZipFileBytes(reader *zip.Reader, name string) ([]byte, error) {
	for _, f := range reader.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		return content, err
	}
	return nil, nil
}

// parseDocxRelationshipTargets 解析 DOCX 关系目标。外部关系（如超链接）
// 保留原始 URI，内部关系按所属部件目录归一化为 zip 内路径。
func parseDocxRelationshipTargets(xmlBytes []byte, relTypeSuffix, baseDir string) map[string]string {
	targets := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	for {
		token, err := dec.Token()
		if err != nil {
			return targets
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		relType := xmlAttrVal(start.Attr, "Type")
		id := xmlAttrVal(start.Attr, "Id")
		target := xmlAttrVal(start.Attr, "Target")
		if id == "" || target == "" || !strings.HasSuffix(relType, relTypeSuffix) {
			continue
		}
		if !strings.EqualFold(xmlAttrVal(start.Attr, "TargetMode"), "External") {
			if strings.HasPrefix(target, "/") {
				target = strings.TrimPrefix(target, "/")
			} else {
				target = path.Clean(path.Join(baseDir, target))
			}
		}
		targets[id] = target
	}
}

// docxWalker docx 解析状态机：持有文档树、样式/编号表、标题层级树、
// 列表序列状态与 code 合并链状态。
type docxWalker struct {
	doc       *layout.Builder
	styles    map[string]wordStyleDef
	numbering *wordNumbering
	// parents 的第 0 层为文档标题，其余层为章节标题或隐式分组。
	parents map[int64]layout.NodeRef

	// 图片提取状态：zip 读取器（media 部件惰性读取）、
	// rId → media 部件路径映射与已读取部件的 data URI 缓存。
	reader        *zip.Reader
	imageRels     map[string]string
	maxImageBytes int64
	mediaCache    map[string]*layout.ImageRef
	hyperlinks    map[string]string
	chartRels     map[string]string
	diagramRels   map[string]string
	oleRels       map[string]string

	// commentTargets 记录正文段落命中的批注 id，待 body 解析完成后再建立
	// notes 层 comment_section 并回填细粒度引用，确保正文阅读顺序不被打断。
	commentTargets map[string][]layout.NodeRef
	// footnoteTargets 记录正文或表格单元格中的 w:footnoteReference，待正文
	// 树稳定后从 footnotes.xml 建立官方 footnotes 引用。
	footnoteTargets map[string][]layout.NodeRef
	// endnoteTargets 与 footnoteTargets 同构；二者共用 footnote 标签，
	// 但仍保留 Word 尾注正文与引用关系。
	endnoteTargets map[string][]layout.NodeRef

	// 列表序列状态（_manage_list_structure 简化版）：同一 numId 的连续列表项
	// 共享分组栈；任何非列表元素产出后关闭。
	listActive   bool
	listNumID    int64
	listGroups   []layout.NodeRef // 各 ilvl 的 list_group（下标 = ilvl）
	listItems    []layout.NodeRef // 各 ilvl 最近的列表项（子分组挂靠目标）
	listCounters []int64          // 各 ilvl 的有序 marker 计数

	// code 合并链状态（:2196）：仅当上一个产出元素是 code 且未被其他元素
	// 打断时才合并；forceNewCode 在 1x1 表边界阻断跨边界合并。
	lastCode         layout.NodeRef
	lastIsCode       bool
	pendingCodeBlank int
	forceNewCode     bool

	// paraMetas 无样式标题 fallback 的段落中间表示（键为 Texts 下标）：
	// 仅记录普通 text 元素（列表/代码/复选框/公式元素天然不参与重判）。
	paraMetas map[int64]docxParaMeta
}

// wordComment 表示 comments.xml 中一个批注或回复实体。
type wordComment struct {
	id       string
	paraID   string
	parentID string
	author   string
	initials string
	created  string
	resolved *bool
	text     string
}

// wordCommentExtension 保存 commentsExtended.xml 通过末段 paraId 提供的
// 回复父级和解决状态。
type wordCommentExtension struct {
	parentParaID string
	resolved     *bool
}

// parseWordComments 按 XML 顺序读取批注标识、作者、时间和段落文本。
func parseWordComments(xmlBytes []byte, extensions map[string]wordCommentExtension) []wordComment {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var comments []wordComment
	for {
		token, err := dec.Token()
		if err != nil {
			return comments
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "comment" {
			continue
		}
		raw, err := collectSubTree(dec, start)
		if err != nil {
			return comments
		}
		parts := wordParagraphTexts(raw)
		text := strings.TrimSpace(strings.Join(parts, "\n"))
		if id := xmlAttrVal(start.Attr, "id"); id != "" && text != "" {
			paraID := lastWordCommentParaID(raw)
			extension := extensions[paraID]
			comments = append(comments, wordComment{
				id: id, paraID: paraID, author: xmlAttrVal(start.Attr, "author"),
				initials: xmlAttrVal(start.Attr, "initials"), created: xmlAttrVal(start.Attr, "date"),
				resolved: extension.resolved, text: text,
			})
		}
	}
}

// lastWordCommentParaID 返回批注正文最后一个段落的 w14:paraId，用于关联
// commentsExtended.xml 中的回复和解决状态。
func lastWordCommentParaID(raw []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	paraID := ""
	for {
		token, err := dec.Token()
		if err != nil {
			return paraID
		}
		start, ok := token.(xml.StartElement)
		if ok && start.Name.Local == "p" {
			if value := xmlAttrVal(start.Attr, "paraId"); value != "" {
				paraID = value
			}
		}
	}
}

// parseWordCommentExtensions 读取 Office 2013+ commentsExtended.xml；键为
// comments.xml 批注末段 paraId。
func parseWordCommentExtensions(xmlBytes []byte) map[string]wordCommentExtension {
	extensions := map[string]wordCommentExtension{}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	for {
		token, err := dec.Token()
		if err != nil {
			return extensions
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "commentEx" {
			continue
		}
		paraID := xmlAttrVal(start.Attr, "paraId")
		if paraID == "" {
			continue
		}
		extensions[paraID] = wordCommentExtension{
			parentParaID: xmlAttrVal(start.Attr, "paraIdParent"),
			resolved:     officeResolvedStatus(xmlAttrVal(start.Attr, "done")),
		}
	}
}

// wordParagraphTexts 收集任意 WordprocessingML 部件中的段落文本，保持文档顺序。
func wordParagraphTexts(xmlBytes []byte) []string {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var paragraphs []string
	for {
		token, err := dec.Token()
		if err != nil {
			return paragraphs
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "p" {
			continue
		}
		raw, err := collectSubTree(dec, start)
		if err != nil {
			return paragraphs
		}
		info, err := parseWordParagraph(raw)
		if err == nil {
			paragraphs = append(paragraphs, strings.TrimSpace(markup.SanitizeText(info.text)))
		}
		for _, textBox := range extractWordTextBoxes(raw) {
			paragraphs = append(paragraphs, wordParagraphTexts(textBox)...)
		}
	}
}

// wordFootnote 保存 footnotes.xml 中一个用户脚注的编号与正文。
type wordFootnote struct {
	id   string // id 对应 document.xml 的 w:footnoteReference。
	text string // text 是按段落顺序拼接并保留公式 LaTeX 的脚注正文。
}

// parseWordFootnotes 按部件顺序解析用户脚注；OOXML 预留的分隔线和续页
// 分隔线使用非正数 id，不作为文档语义输出。
func parseWordFootnotes(xmlBytes []byte) []wordFootnote {
	return parseWordNoteElements(xmlBytes, "footnote")
}

// parseWordEndnotes 按部件顺序解析用户尾注。
func parseWordEndnotes(xmlBytes []byte) []wordFootnote {
	return parseWordNoteElements(xmlBytes, "endnote")
}

// parseWordNoteElements 解析 footnote/endnote 共用的 WordprocessingML 结构。
func parseWordNoteElements(xmlBytes []byte, elementName string) []wordFootnote {
	decoder := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var footnotes []wordFootnote
	for {
		token, err := decoder.Token()
		if err != nil {
			return footnotes
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != elementName || (start.Name.Space != "" && start.Name.Space != wordNS) {
			continue
		}
		id := xmlAttrVal(start.Attr, "id")
		numericID, parseErr := strconv.ParseInt(id, 10, 64)
		raw, collectErr := collectSubTree(decoder, start)
		if collectErr != nil {
			return footnotes
		}
		if parseErr != nil || numericID <= 0 {
			continue
		}
		paragraphs := wordParagraphTexts(raw)
		filtered := paragraphs[:0]
		for _, paragraph := range paragraphs {
			if text := strings.TrimSpace(paragraph); text != "" {
				filtered = append(filtered, text)
			}
		}
		if text := strings.Join(filtered, "\n"); text != "" {
			footnotes = append(footnotes, wordFootnote{id: id, text: text})
		}
	}
}

// addWordFootnotes 将被正文引用的脚注追加为 target 子节点，并同步填充
// 官方 footnotes 引用；未引用脚注及损坏部件不会影响正文解析。
func (w *docxWalker) addWordFootnotes(reader *zip.Reader) {
	footnotesXML, err := readZipFileBytes(reader, "word/footnotes.xml")
	if err != nil || len(footnotesXML) == 0 {
		return
	}
	for _, footnote := range parseWordFootnotes(footnotesXML) {
		for _, target := range w.footnoteTargets[footnote.id] {
			ref := w.doc.AddText(layout.LabelFootnote, footnote.text, nil, &target)
			w.attachWordFootnote(target, ref)
		}
	}
}

// addWordEndnotes 将 Word 尾注按脚注追加到引用目标。
func (w *docxWalker) addWordEndnotes(reader *zip.Reader) {
	endnotesXML, err := readZipFileBytes(reader, "word/endnotes.xml")
	if err != nil || len(endnotesXML) == 0 {
		return
	}
	for _, endnote := range parseWordEndnotes(endnotesXML) {
		for _, target := range w.endnoteTargets[endnote.id] {
			ref := w.doc.AddText(layout.LabelFootnote, endnote.text, nil, &target)
			w.attachWordFootnote(target, ref)
		}
	}
}

// attachWordFootnote 把脚注引用附加到正文文本、图片或表格。
func (w *docxWalker) attachWordFootnote(target, footnote layout.NodeRef) {
	switch target.Kind {
	case layout.RefTexts:
		if target.Idx >= 0 && target.Idx < int64(len(w.doc.Texts)) {
			w.doc.Texts[target.Idx].Footnotes = append(w.doc.Texts[target.Idx].Footnotes, footnote)
		}
	case layout.RefPictures:
		if target.Idx >= 0 && target.Idx < int64(len(w.doc.Pictures)) {
			w.doc.Pictures[target.Idx].Footnotes = append(w.doc.Pictures[target.Idx].Footnotes, footnote)
		}
	case layout.RefTables:
		if target.Idx >= 0 && target.Idx < int64(len(w.doc.Tables)) {
			w.doc.Tables[target.Idx].Footnotes = append(w.doc.Tables[target.Idx].Footnotes, footnote)
		}
	}
}

// addWordComments 把 DOCX 批注转换为 notes 层 comment_section，并把被批注
// 元素的 Comments 指向该分组。当前字符范围按元素全文记录。
func (w *docxWalker) addWordComments(reader *zip.Reader) {
	commentsXML, err := readZipFileBytes(reader, "word/comments.xml")
	if err != nil || len(commentsXML) == 0 {
		return
	}
	extensionsXML, _ := readZipFileBytes(reader, "word/commentsExtended.xml")
	extensions := parseWordCommentExtensions(extensionsXML)
	comments := parseWordComments(commentsXML, extensions)
	paraToID := make(map[string]string, len(comments))
	for _, comment := range comments {
		if comment.paraID != "" {
			paraToID[comment.paraID] = comment.id
		}
	}
	commentByID := make(map[string]wordComment, len(comments))
	parents := make(map[string]string, len(comments))
	for i := range comments {
		comment := &comments[i]
		comment.parentID = paraToID[extensions[comment.paraID].parentParaID]
		commentByID[comment.id] = *comment
		parents[comment.id] = comment.parentID
	}
	roots := commentRoots(parents)
	groups := map[string]layout.NodeRef{}
	for _, comment := range comments {
		root := roots[comment.id]
		if _, exists := groups[root]; exists {
			continue
		}
		rootComment := commentByID[root]
		meta := &layout.OfficeCommentData{
			ID: rootComment.id, Author: layout.OfficeCommentAuthor{Name: rootComment.author, Initials: rootComment.initials},
			Created: rootComment.created, Resolved: rootComment.resolved,
		}
		groups[root] = w.doc.AddGroup(layout.GroupNode{
			Label: layout.GroupLabelCommentSection, Name: "comment-" + root,
			ContentLayer: layout.LayerNotes, Comment: meta,
		}, nil)
	}
	for _, comment := range comments {
		groupRef := groups[roots[comment.id]]
		noteRef := w.doc.AddText(layout.LabelText, comment.text, nil, &groupRef)
		w.doc.Texts[noteRef.Idx].ContentLayer = layout.LayerNotes
		w.doc.Texts[noteRef.Idx].Comment = &layout.OfficeCommentData{
			ID: comment.id, ParentID: comment.parentID,
			Author:  layout.OfficeCommentAuthor{Name: comment.author, Initials: comment.initials},
			Created: comment.created, Resolved: comment.resolved,
		}
		for _, target := range w.commentTargets[comment.id] {
			w.attachWordComment(target, groupRef)
		}
	}
}

// attachWordComment 把 comment_section 引用附加到正文文本、图片或表格。
func (w *docxWalker) attachWordComment(target, comment layout.NodeRef) {
	fine := layout.CommentRef{NodeRef: comment}
	switch target.Kind {
	case layout.RefTexts:
		if target.Idx < 0 || target.Idx >= int64(len(w.doc.Texts)) {
			return
		}
		span := [2]int64{0, int64(utf8.RuneCountInString(w.doc.Texts[target.Idx].Text))}
		fine.Range = &span
		w.doc.Texts[target.Idx].Comments = append(w.doc.Texts[target.Idx].Comments, fine)
	case layout.RefPictures:
		if target.Idx >= 0 && target.Idx < int64(len(w.doc.Pictures)) {
			w.doc.Pictures[target.Idx].Comments = append(w.doc.Pictures[target.Idx].Comments, fine)
		}
	case layout.RefTables:
		if target.Idx >= 0 && target.Idx < int64(len(w.doc.Tables)) {
			w.doc.Tables[target.Idx].Comments = append(w.doc.Tables[target.Idx].Comments, fine)
		}
	}
}

// wordFurnitureRef 表示 document.xml 中按出现顺序排列的页眉或页脚引用。
type wordFurnitureRef struct {
	relID string
	label layout.DocItemLabel
}

// parseWordFurnitureRefs 读取各节的页眉页脚引用，供关系表定位实际部件。
func parseWordFurnitureRefs(documentXML []byte) []wordFurnitureRef {
	dec := xml.NewDecoder(bytes.NewReader(documentXML))
	var refs []wordFurnitureRef
	for {
		token, err := dec.Token()
		if err != nil {
			return refs
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		label := layout.DocItemLabel("")
		switch start.Name.Local {
		case "headerReference":
			label = layout.LabelPageHeader
		case "footerReference":
			label = layout.LabelPageFooter
		}
		if label == "" {
			continue
		}
		if id := xmlAttrNS(start.Attr, officeRelNS, "id"); id != "" {
			refs = append(refs, wordFurnitureRef{relID: id, label: label})
		}
	}
}

// addWordFurniture 按 section 引用顺序解析页眉页脚部件，并挂到 furniture 根。
// 同一部件被多个节复用时只输出一次，避免重复的检索噪声。
func (w *docxWalker) addWordFurniture(documentXML, documentRelsXML []byte) {
	headerTargets := parseOOXMLRelationships(documentRelsXML, "/header", "word")
	footerTargets := parseOOXMLRelationships(documentRelsXML, "/footer", "word")
	seen := map[string]bool{}
	for _, ref := range parseWordFurnitureRefs(documentXML) {
		target := headerTargets[ref.relID]
		if ref.label == layout.LabelPageFooter {
			target = footerTargets[ref.relID]
		}
		key := string(ref.label) + ":" + target
		if target == "" || seen[key] {
			continue
		}
		seen[key] = true
		partXML, err := readZipFileBytes(w.reader, target)
		if err != nil || len(partXML) == 0 {
			continue
		}
		dir, filename := path.Split(target)
		partRelsXML, _ := readZipFileBytes(w.reader, path.Join(dir, "_rels", filename+".rels"))
		imageTargets := parseOOXMLRelationships(partRelsXML, "/image", path.Clean(dir))
		hyperlinkTargets := parseDocxRelationshipTargets(partRelsXML, "/hyperlink", path.Clean(dir))
		chartTargets := parseOOXMLRelationships(partRelsXML, "/chart", path.Clean(dir))
		w.addWordFurniturePart(partXML, ref.label, imageTargets, hyperlinkTargets, chartTargets)
	}
}

// addWordFurniturePart 抽取一个页眉/页脚部件内的段落、图片、图表和文本框。
func (w *docxWalker) addWordFurniturePart(
	partXML []byte,
	label layout.DocItemLabel,
	imageTargets, hyperlinkTargets, chartTargets map[string]string,
) {
	dec := xml.NewDecoder(bytes.NewReader(partXML))
	furniture := w.doc.FurnitureRef()
	for {
		token, err := dec.Token()
		if err != nil {
			return
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "p" {
			continue
		}
		raw, err := collectSubTree(dec, start)
		if err != nil {
			return
		}
		info, err := parseWordParagraph(raw)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(markup.SanitizeText(info.text))
		if len(info.imageRIDs) > 0 || len(info.chartRIDs) > 0 {
			for index, id := range info.imageRIDs {
				target := imageTargets[id]
				picRef := w.doc.AddPicture(w.mediaImageTarget(target), nil, &furniture)
				picture := &w.doc.Pictures[picRef.Idx]
				picture.ContentLayer = layout.LayerFurniture
				if index == 0 && text != "" {
					picture.Caption = text
				}
			}
			for _, id := range info.chartRIDs {
				if chartRef, ok := addOOXMLChartPictureFromPart(w.doc, w.reader, chartTargets[id], nil, nil, &furniture); ok {
					w.doc.Pictures[chartRef.Idx].ContentLayer = layout.LayerFurniture
				}
			}
		} else if text != "" {
			textRef := w.doc.AddText(label, text, nil, &furniture)
			item := &w.doc.Texts[textRef.Idx]
			item.ContentLayer = layout.LayerFurniture
			if info.formatting != nil {
				formatting := *info.formatting
				item.Formatting = &formatting
			}
			for _, id := range info.hyperlinkIDs {
				if target := hyperlinkTargets[id]; target != "" {
					item.Hyperlink = target
					break
				}
			}
		}
		for _, textBox := range extractWordTextBoxes(raw) {
			w.addWordFurniturePart(textBox, label, imageTargets, hyperlinkTargets, chartTargets)
		}
	}
}

// currentLevel 返回标题栈的第一个空位。
func (w *docxWalker) currentLevel() int64 {
	for k := int64(0); ; k++ {
		if _, ok := w.parents[k]; !ok {
			return k
		}
	}
}

// parentAt 返回指定槽位的元素引用；槽位为空或下标为负时返回 nil（挂 body）。
func (w *docxWalker) parentAt(level int64) *layout.NodeRef {
	if level < 0 {
		return nil
	}
	if ref, ok := w.parents[level]; ok {
		return &ref
	}
	return nil
}

// breakListAndCode 关闭列表序列并打断 code 合并链（任何非列表元素产出后调用）。
func (w *docxWalker) breakListAndCode() {
	w.listActive = false
	w.lastIsCode = false
}

// breakList 关闭列表，保留相邻代码段之间的合并关系。
func (w *docxWalker) breakList() {
	w.listActive = false
}

// walkDocument 遍历 document.xml，进入 w:body 后按 body 顶层元素序列处理。
func (w *docxWalker) walkDocument(xmlBytes []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "body" {
			return w.walkElements(dec, "body")
		}
	}
}

// walkElements 遍历当前位置起的一系列同级元素，直到遇到 parentTag 的结束
// 元素或流结束。body 顶层、w:sdtContent、w:tc（1x1 表降级）共用该遍历口径：
// w:p → 段落处理、w:tbl → 表格处理、w:sdt → 递归其 sdtContent，其余元素
// （sectPr/bookmark/drawing 等）整体跳过。
func (w *docxWalker) walkElements(dec *xml.Decoder, parentTag string) error {
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == parentTag {
				return nil
			}
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				raw, err := collectSubTree(dec, t)
				if err != nil {
					return err
				}
				if err := w.handleParagraph(raw); err != nil {
					return err
				}
			case "tbl":
				raw, err := collectSubTree(dec, t)
				if err != nil {
					return err
				}
				if err := w.handleTable(raw); err != nil {
					return err
				}
			case "sdt":
				raw, err := collectSubTree(dec, t)
				if err != nil {
					return err
				}
				if err := w.walkSDTContent(raw); err != nil {
					return err
				}
			default:
				if err := skipSubTree(dec, t); err != nil {
					return err
				}
			}
		}
	}
}

// walkSDTContent 在 w:sdt 子树中定位 w:sdtContent 并递归遍历其子元素
// （目录等内容控件内的段落/表格照常解析）。
func (w *docxWalker) walkSDTContent(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "sdtContent" {
			return w.walkElements(dec, "sdtContent")
		}
	}
}

// walkTableCellAsBody 把 1x1 表的单元格内容当正文处理（_handle_tables 的
// 1x1 分支）：跳过 tcPr，按 body 元素序列遍历单元格内部。
func (w *docxWalker) walkTableCellAsBody(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "tc" {
			return w.walkElements(dec, "tc")
		}
	}
}

// collectSubTree 捕获当前元素的完整子树并重序列化为等价 XML 字节，
// 供段落/表格的二级解析器重放（调用时 decoder 已消费该元素的开始标签）。
// encoding/xml 的 Encoder 会为命名空间 URL 自动生成前缀声明，
// 重放解码后元素仍按 URL 归属命名空间，语义无损。
func collectSubTree(dec *xml.Decoder, root xml.StartElement) ([]byte, error) {
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	depth := 1
	if err := enc.EncodeToken(root); err != nil {
		return nil, err
	}
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			err = enc.EncodeToken(t)
		case xml.EndElement:
			depth--
			err = enc.EncodeToken(t)
		case xml.CharData:
			err = enc.EncodeToken(t)
		case xml.Comment:
			err = enc.EncodeToken(t)
		case xml.ProcInst:
			// xml 声明只允许出现在文件头，子树内遇到时跳过不编码
			if t.Target != "xml" {
				err = enc.EncodeToken(t)
			}
		case xml.Directive:
			err = enc.EncodeToken(t)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// skipSubTree 消费当前元素的完整子树（调用时 decoder 已消费开始标签）。
func skipSubTree(dec *xml.Decoder, root xml.StartElement) error {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}

// xmlAttrVal 按属性 local 名取属性值，不存在时返回空串。
func xmlAttrVal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// xmlAttrInt 按属性 local 名取整数值，缺失或非法时返回默认值 def。
func xmlAttrInt(attrs []xml.Attr, local string, def int64) int64 {
	v := xmlAttrVal(attrs, local)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

// wordParagraphInfo 段落子树的一次性解析产物：样式、编号、复选框、文本、
// 媒体/链接/批注关系、修订/域以及 run 格式信息。
type wordParagraphInfo struct {
	styleID       string                // w:pStyle 样式 id（缺失为空）
	hasNumPr      bool                  // 是否携带 w:numPr 列表编号属性
	numID         int64                 // w:numId 值（缺失/非法为 -1；0 在分派时视为无列表）
	ilvl          int64                 // w:ilvl 缩进层级（缺失默认 0）
	hasCheckbox   bool                  // 段落内是否含 w14:checkbox
	checked       bool                  // 复选框是否勾选（w14:checked val="1"）
	text          string                // 段落全文（含行内公式文本）
	normText      string                // 仅普通文本（不含公式）
	mathText      string                // 仅公式 LaTeX（m:oMath 内；失败时为可见文本）
	imageRIDs     []string              // 段内图片引用（a:blip 的 r:embed / v:imagedata 的 r:id，按出现顺序）
	chartRIDs     []string              // 段内图表引用（c:chart 的 r:id，按锚点出现顺序）
	officeObjects []officeObjectRecord  // 段内 SmartArt、艺术字、形状与嵌入对象
	hyperlinkIDs  []string              // 段内超链接关系 id，按首次出现顺序
	commentIDs    []string              // 段内批注范围/引用 id，去重后按出现顺序
	footnoteIDs   []string              // 段内脚注引用 id，去重后按出现顺序
	endnoteIDs    []string              // 段内尾注引用 id，去重后按出现顺序
	revisions     []layout.WordRevision // 段内插入、删除与移动修订
	fields        []string              // 段内 fldSimple 或复杂域指令
	formatting    *layout.Formatting    // 段内任一可见 run 的统一格式汇总
	// —— 无样式标题 fallback 判定所需（仅含可见文本的 run 参与）——
	boldChars    int   // 加粗 run 的文本 rune 数（w:b 非 val="0"/"false"；w:bCs 不计）
	nonBoldChars int   // 非加粗 run 的文本 rune 数
	maxFontSize  int64 // 段内含文本 run 的最大 w:sz 半磅值（未指定为 0）
}

// parseWordParagraph 解析段落子树：pStyle/numPr、checkbox、文本流、图片/图表、
// 超链接、批注及 run 格式；txbxContent 留给独立文本框 walker，避免重复文本。
func parseWordParagraph(raw []byte) (wordParagraphInfo, error) {
	var info wordParagraphInfo
	info.numID = -1
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var (
		inPPr            bool                  // 处于 w:pPr 内（制表位定义等属性元素不产文本）
		inNumPr          bool                  // 处于 w:numPr 内
		inCheckbox       bool                  // 处于 w14:checkbox 内
		inText           bool                  // 处于 w:t 内
		inInstruction    bool                  // 处于 w:instrText 域指令内
		inRun            bool                  // 处于 w:r 内（run 级加粗/字号属性仅在 run 内生效）
		runBold          bool                  // 当前 run 是否加粗（w:b 非 val="0"/"false"）
		runItalic        bool                  // 当前 run 是否斜体
		runUnderline     bool                  // 当前 run 是否有下划线
		runStrike        bool                  // 当前 run 是否有删除线
		runScript        layout.ScriptPosition // 当前 run 上下标位置
		runSz            int64                 // 当前 run 字号（w:sz 半磅值）
		runChars         int                   // 当前 run 累计文本 rune 数
		textBoxDepth     int                   // txbxContent 内容由独立 walker 处理，主段落需跳过
		text, norm, math strings.Builder
		fieldInstruction strings.Builder
	)
	formatting := layout.Formatting{Script: layout.ScriptBaseline}
	hasFormatting := false
	var hasObjects, hasRevisions bool
	seenComments := map[string]bool{}
	seenFootnotes := map[string]bool{}
	seenEndnotes := map[string]bool{}
	seenFields := map[string]bool{}
	appendField := func(value string) {
		value = strings.Join(strings.Fields(value), " ")
		if value == "" || seenFields[value] {
			return
		}
		seenFields[value] = true
		info.fields = append(info.fields, value)
	}
	flushField := func() {
		appendField(fieldInstruction.String())
		fieldInstruction.Reset()
	}
	// writeSep 写入普通文本的 tab/br 分隔符；公式子树独立整体转换。
	writeSep := func(sep byte) {
		text.WriteByte(sep)
		norm.WriteByte(sep)
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return info, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "relIds", "OLEObject", "oleObject", "textpath", "wsp":
				hasObjects = true
			case "ins", "del", "moveFrom", "moveTo":
				hasRevisions = true
			case "txbxContent":
				textBoxDepth++
				continue
			}
			if textBoxDepth > 0 {
				continue
			}
			if t.Name.Local == "oMath" && t.Name.Space == wordMathNS {
				// 公式子树单独读取，保留其中的修订和对象扫描。
				hasObjects, hasRevisions = true, true
				rawMath, collectErr := collectSubTree(dec, t)
				if collectErr != nil {
					return info, collectErr
				}
				latex := convertOMMLToLaTeX(rawMath)
				if latex == "" {
					latex = visibleOMMLText(rawMath)
				}
				text.WriteString(latex)
				math.WriteString(latex)
				continue
			}
			switch t.Name.Local {
			case "pPr":
				inPPr = true
			case "fldSimple":
				appendField(xmlAttrVal(t.Attr, "instr"))
			case "fldChar":
				switch strings.ToLower(xmlAttrVal(t.Attr, "fldCharType")) {
				case "begin":
					flushField()
				case "separate", "end":
					flushField()
				}
			case "instrText":
				inInstruction = true
			case "numPr":
				if inPPr {
					inNumPr = true
					info.hasNumPr = true
				}
			case "numId":
				if inNumPr {
					info.numID = xmlAttrInt(t.Attr, "val", -1)
				}
			case "ilvl":
				if inNumPr {
					info.ilvl = xmlAttrInt(t.Attr, "val", 0)
				}
			case "pStyle":
				if inPPr {
					info.styleID = xmlAttrVal(t.Attr, "val")
				}
			case "r":
				// w:r run 开始：重置 run 级加粗/字号跟踪（m:r 数学 run 不算）
				if t.Name.Space == "" || t.Name.Space == wordNS {
					inRun = true
					runBold = false
					runItalic = false
					runUnderline = false
					runStrike = false
					runScript = layout.ScriptBaseline
					runSz = 0
					runChars = 0
				}
			case "b":
				// run 级加粗：w:b 缺省或 val 非 "0"/"false" 均视为加粗，
				// 显式 val="0"/"false" 为不加粗；w:bCs 是另一 local 名不算
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) {
					switch xmlAttrVal(t.Attr, "val") {
					case "0", "false":
					default:
						runBold = true
					}
				}
			case "i":
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) && wordOnOffEnabled(t.Attr) {
					runItalic = true
				}
			case "u":
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) {
					value := strings.ToLower(xmlAttrVal(t.Attr, "val"))
					runUnderline = value != "none" && value != "0" && value != "false"
				}
			case "strike", "dstrike":
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) && wordOnOffEnabled(t.Attr) {
					runStrike = true
				}
			case "vertAlign":
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) {
					switch strings.ToLower(xmlAttrVal(t.Attr, "val")) {
					case "superscript":
						runScript = layout.ScriptSuper
					case "subscript":
						runScript = layout.ScriptSub
					}
				}
			case "sz":
				// run 字号（w:sz 半磅值；w:szCs 复杂文种字号是另一 local 名不算）
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) {
					runSz = xmlAttrInt(t.Attr, "val", 0)
				}
			case "checkbox":
				if t.Name.Space == wordW14NS {
					inCheckbox = true
					info.hasCheckbox = true
				}
			case "checked":
				if inCheckbox {
					info.checked = xmlAttrVal(t.Attr, "val") == "1"
				}
			case "t":
				if t.Name.Space == "" || t.Name.Space == wordNS {
					inText = true
				}
			case "tab":
				if !inPPr {
					writeSep('\t')
				}
			case "br":
				if !inPPr {
					writeSep('\n')
				}
			case "blip":
				// a:blip 图片引用（r:embed 指向 word/media 关系），收集供图片提取
				if rid := xmlAttrNS(t.Attr, officeRelNS, "embed"); rid != "" {
					info.imageRIDs = append(info.imageRIDs, rid)
				}
			case "imagedata":
				// v:imagedata 旧式图片引用（r:id 指向 word/media 关系）
				if rid := xmlAttrNS(t.Attr, officeRelNS, "id"); rid != "" {
					info.imageRIDs = append(info.imageRIDs, rid)
				}
			case "chart":
				// c:chart 图表关系交由共享 OOXML 图表解析器读取 chart*.xml。
				if rid := xmlAttrNS(t.Attr, officeRelNS, "id"); rid != "" {
					info.chartRIDs = append(info.chartRIDs, rid)
				}
			case "hyperlink":
				if rid := xmlAttrNS(t.Attr, officeRelNS, "id"); rid != "" {
					info.hyperlinkIDs = append(info.hyperlinkIDs, rid)
				}
			case "commentRangeStart", "commentRangeEnd", "commentReference":
				if id := xmlAttrVal(t.Attr, "id"); id != "" && !seenComments[id] {
					seenComments[id] = true
					info.commentIDs = append(info.commentIDs, id)
				}
			case "footnoteReference":
				if id := xmlAttrVal(t.Attr, "id"); id != "" && !seenFootnotes[id] {
					seenFootnotes[id] = true
					info.footnoteIDs = append(info.footnoteIDs, id)
				}
			case "endnoteReference":
				if id := xmlAttrVal(t.Attr, "id"); id != "" && !seenEndnotes[id] {
					seenEndnotes[id] = true
					info.endnoteIDs = append(info.endnoteIDs, id)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "txbxContent" && textBoxDepth > 0 {
				textBoxDepth--
				continue
			}
			if textBoxDepth > 0 {
				continue
			}
			switch t.Name.Local {
			case "pPr":
				inPPr = false
			case "numPr":
				inNumPr = false
			case "checkbox":
				inCheckbox = false
			case "r":
				// run 结束：仅含可见文本的 run 参与加粗投票与字号统计
				if inRun && (t.Name.Space == "" || t.Name.Space == wordNS) {
					inRun = false
					if runChars > 0 {
						if runBold {
							info.boldChars += runChars
						} else {
							info.nonBoldChars += runChars
						}
						if runSz > info.maxFontSize {
							info.maxFontSize = runSz
						}
						if runBold || runItalic || runUnderline || runStrike || runScript != layout.ScriptBaseline {
							hasFormatting = true
							formatting.Bold = formatting.Bold || runBold
							formatting.Italic = formatting.Italic || runItalic
							formatting.Underline = formatting.Underline || runUnderline
							formatting.Strikethrough = formatting.Strikethrough || runStrike
							if runScript != layout.ScriptBaseline {
								formatting.Script = runScript
							}
						}
					}
				}
			case "t":
				inText = false
			case "instrText":
				inInstruction = false
			}
		case xml.CharData:
			if textBoxDepth > 0 {
				continue
			}
			if inText {
				text.WriteString(string(t))
				norm.WriteString(string(t))
				if inRun {
					runChars += utf8.RuneCount(t)
				}
			}
			if inInstruction {
				fieldInstruction.Write(t)
			}
		}
	}
	flushField()
	info.text = text.String()
	info.normText = norm.String()
	info.mathText = math.String()
	if hasObjects {
		info.officeObjects = extractWordOfficeObjects(raw)
	}
	if hasRevisions {
		info.revisions = parseWordRevisions(raw)
	}
	if hasFormatting {
		info.formatting = &formatting
	}
	return info, nil
}

// parseWordRevisions 提取插入、删除和移动修订。主文本解析天然保留 w:ins
// 中的 w:t、忽略 w:delText；本函数额外保存作者、时间和被删除内容。
func parseWordRevisions(raw []byte) []layout.WordRevision {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var revisions []layout.WordRevision
	var current *layout.WordRevision
	inText := false
	for {
		token, err := decoder.Token()
		if err != nil {
			return revisions
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "ins", "moveTo":
				revision := layout.WordRevision{Kind: "insert", ID: xmlAttrVal(value.Attr, "id"), Author: xmlAttrVal(value.Attr, "author"), Date: xmlAttrVal(value.Attr, "date")}
				current = &revision
			case "del", "moveFrom":
				revision := layout.WordRevision{Kind: "delete", ID: xmlAttrVal(value.Attr, "id"), Author: xmlAttrVal(value.Attr, "author"), Date: xmlAttrVal(value.Attr, "date")}
				current = &revision
			case "t":
				inText = current != nil && current.Kind == "insert"
			case "delText":
				inText = current != nil && current.Kind == "delete"
			case "tab":
				if current != nil {
					current.Text += "\t"
				}
			case "br":
				if current != nil {
					current.Text += "\n"
				}
			}
		case xml.CharData:
			if current != nil && inText {
				current.Text += string(value)
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t", "delText":
				inText = false
			case "ins", "del", "moveTo", "moveFrom":
				if current != nil {
					current.Text = strings.TrimSpace(markup.SanitizeText(current.Text))
					if current.Text != "" {
						revisions = append(revisions, *current)
					}
					current = nil
				}
			}
		}
	}
}

// wordDeletedRevisionText 拼接段落中当前接受视图不可见的删除内容。
func wordDeletedRevisionText(revisions []layout.WordRevision) string {
	var parts []string
	for _, revision := range revisions {
		if revision.Kind == "delete" && strings.TrimSpace(revision.Text) != "" {
			parts = append(parts, strings.TrimSpace(revision.Text))
		}
	}
	return strings.Join(parts, "\n")
}

// wordOnOffEnabled 解析 OOXML on/off 属性；缺省值表示开启，0/false/off
// 表示关闭。
func wordOnOffEnabled(attrs []xml.Attr) bool {
	switch strings.ToLower(xmlAttrVal(attrs, "val")) {
	case "0", "false", "off", "none":
		return false
	default:
		return true
	}
}

// handleParagraph 先处理正文，再按出现顺序展开段落中的文本框。
func (w *docxWalker) handleParagraph(raw []byte) error {
	info, err := parseWordParagraph(raw)
	if err != nil {
		return err
	}
	if err := w.handleParagraphInfo(info); err != nil {
		return err
	}
	for _, textBox := range extractWordTextBoxes(raw) {
		if err := w.walkTextBoxContent(textBox); err != nil {
			return err
		}
	}
	return nil
}

// handleParagraphInfo 把已解析段落转换为布局节点。文本框内容已从 info
// 排除，由 handleParagraph 在锚点段落之后按出现顺序递归处理。
func (w *docxWalker) handleParagraphInfo(info wordParagraphInfo) error {
	kind, level := w.classifyParagraphStyle(info.styleID)

	fullText := strings.TrimSpace(markup.SanitizeText(info.text))
	normText := strings.TrimSpace(markup.SanitizeText(info.normText))
	mathText := strings.TrimSpace(markup.SanitizeText(info.mathText))

	// 图片段落：产出 picture 元素（URI 内嵌 data URI），段落文本作 caption
	// 图片段落不参与列表和代码块合并。
	if len(info.imageRIDs) > 0 || len(info.chartRIDs) > 0 || len(info.officeObjects) > 0 {
		parent := w.parentAt(w.currentLevel() - 1)
		imageRIDs := info.imageRIDs
		refs := make([]layout.NodeRef, 0, len(imageRIDs)+len(info.chartRIDs)+len(info.officeObjects))
		// OLE 常把预览图与对象放在同一锚点；首张图片作为对象预览，避免
		// content_list 同时出现一张无语义图片和一个无预览对象。
		if len(info.officeObjects) > 0 && len(imageRIDs) > 0 {
			info.officeObjects[0].preview = w.mediaImage(imageRIDs[0])
			imageRIDs = imageRIDs[1:]
		}
		if len(info.officeObjects) > 0 && fullText != "" {
			objectText := strings.TrimSpace(info.officeObjects[0].text)
			if objectText == "" {
				info.officeObjects[0].text = fullText
			} else if !strings.Contains(objectText, fullText) {
				info.officeObjects[0].text = fullText + "\n" + objectText
			}
		}
		refs = append(refs, w.addWordPictures(imageRIDs, fullText, parent)...)
		refs = append(refs, w.addWordCharts(info.chartRIDs, w.parentAt(w.currentLevel()-1))...)
		refs = append(refs, w.addWordOfficeObjects(info.officeObjects, parent)...)
		for _, ref := range refs {
			w.attachParagraphMetadata(ref, info)
		}
		w.breakListAndCode()
		return nil
	}

	// 列表：携带有效 numId（0 视为无列表）且样式非 Title/Heading/Code
	if info.hasNumPr && info.numID > 0 &&
		kind != wordStyleTitle && kind != wordStyleHeading && kind != wordStyleCode {
		ordered := w.numbering.hasVisibleNumberingFormat(info.numID, info.ilvl)
		ref := w.addWordListItem(info.numID, info.ilvl, ordered, fullText)
		w.attachParagraphMetadata(ref, info)
		return nil
	}
	if kind == wordStyleTitle && fullText != "" {
		ref := w.addWordTitle(fullText)
		w.attachParagraphMetadata(ref, info)
		return nil
	}
	if kind == wordStyleHeading && fullText != "" {
		ref := w.addWordHeading(level, fullText)
		w.attachParagraphMetadata(ref, info)
		return nil
	}
	if normText == "" && mathText != "" {
		// 独立公式段落：整段仅由 m:oMath 构成，text 保存转换后的 LaTeX。
		ref := w.doc.AddFormula(mathText, nil, w.parentAt(w.currentLevel()-1))
		w.attachParagraphMetadata(ref, info)
		w.breakListAndCode()
		return nil
	}
	if kind == wordStyleCode && !info.hasCheckbox {
		// Code 样式段落（复选框段落让位给 checkbox 分支）：
		// 保留前导缩进，连续段合并为同一 code 元素
		codeText := strings.TrimRightFunc(markup.SanitizeText(info.text), unicode.IsSpace)
		if w.lastIsCode && !w.forceNewCode {
			if strings.TrimSpace(codeText) == "" {
				// 空 Code 段缓冲：仅当后续还有代码时才落成换行
				w.pendingCodeBlank++
			} else {
				joiner := strings.Repeat("\n", w.pendingCodeBlank+1)
				item := &w.doc.Texts[w.lastCode.Idx]
				item.Text += joiner + codeText
				item.Orig += joiner + codeText
				w.attachParagraphMetadata(w.lastCode, info)
				w.pendingCodeBlank = 0
			}
		} else if strings.TrimSpace(codeText) != "" {
			ref := w.doc.AddCode(codeText, "", nil, w.parentAt(w.currentLevel()-1))
			w.attachParagraphMetadata(ref, info)
			w.lastCode = ref
			w.lastIsCode = true
			w.pendingCodeBlank = 0
			w.forceNewCode = false
		}
		// code 段落关闭列表但不打断自身合并链
		w.breakList()
		return nil
	}
	if fullText == "" {
		// “接受全部修订”视图中的纯删除段落没有正文；把删除内容放入 notes
		// 层并保留审计 meta，既不污染默认正文导出，也不让历史内容丢失。
		if deleted := wordDeletedRevisionText(info.revisions); deleted != "" {
			ref := w.doc.AddText(layout.LabelText, deleted, nil, w.parentAt(w.currentLevel()-1))
			w.doc.Texts[ref.Idx].ContentLayer = layout.LayerNotes
			w.attachParagraphMetadata(ref, info)
			w.breakListAndCode()
		}
		return nil
	}
	parent := w.parentAt(w.currentLevel() - 1)
	if info.hasCheckbox {
		ref := w.doc.AddCheckbox(info.checked, fullText, nil, parent)
		w.attachParagraphMetadata(ref, info)
	} else {
		ref := w.doc.AddText(layout.LabelText, fullText, nil, parent)
		w.attachParagraphMetadata(ref, info)
		// 记录段落中间表示，供无样式标题 fallback 重判（仅普通 text 元素参与）
		w.paraMetas[ref.Idx] = docxParaMeta{
			text:  fullText,
			bold:  info.boldChars > 0 && info.boldChars > info.nonBoldChars,
			maxSz: info.maxFontSize,
		}
	}
	w.breakListAndCode()
	return nil
}

// attachParagraphMetadata 把段落级格式、首个可解析超链接与批注 id 关联到
// 已产出的文本/图片元素。批注实体在正文完成后统一创建。
func (w *docxWalker) attachParagraphMetadata(ref layout.NodeRef, info wordParagraphInfo) {
	if ref.Kind == "" {
		return
	}
	if ref.Kind == layout.RefTexts && ref.Idx >= 0 && ref.Idx < int64(len(w.doc.Texts)) {
		if info.formatting != nil {
			formatting := *info.formatting
			w.doc.Texts[ref.Idx].Formatting = &formatting
		}
		for _, id := range info.hyperlinkIDs {
			if target := w.hyperlinks[id]; target != "" {
				w.doc.Texts[ref.Idx].Hyperlink = target
				break
			}
		}
	}
	w.attachWordRevisionAndFieldMeta(ref, info.revisions, info.fields)
	for _, id := range info.commentIDs {
		w.commentTargets[id] = append(w.commentTargets[id], ref)
	}
	for _, id := range info.footnoteIDs {
		w.footnoteTargets[id] = append(w.footnoteTargets[id], ref)
	}
	for _, id := range info.endnoteIDs {
		w.endnoteTargets[id] = append(w.endnoteTargets[id], ref)
	}
}

func (w *docxWalker) attachWordRevisionAndFieldMeta(ref layout.NodeRef, revisions []layout.WordRevision, fields []string) {
	if len(revisions)+len(fields) == 0 {
		return
	}
	details := &layout.WordDetails{Revisions: revisions, Fields: fields}
	switch ref.Kind {
	case layout.RefTexts:
		w.doc.Texts[ref.Idx].Word = details
	case layout.RefTables:
		w.doc.Tables[ref.Idx].Word = details
	case layout.RefPictures:
		w.doc.Pictures[ref.Idx].Word = details
	}
}

// extractWordOfficeObjects 从段落锚点中提取 SmartArt、艺术字、DrawingML
// 形状与 OLE 嵌入对象。普通图片和图表由既有关系分支处理，不重复建项。
func extractWordOfficeObjects(raw []byte) []officeObjectRecord {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var records []officeObjectRecord
	var shape *officeObjectRecord
	var inShape, inShapeText, shapeHasTextBox bool
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "relIds":
				if id := xmlAttrNS(value.Attr, officeRelNS, "dm"); id != "" {
					records = append(records, officeObjectRecord{kind: "smartart", relationship: id})
				}
			case "OLEObject", "oleObject":
				id := xmlAttrNS(value.Attr, officeRelNS, "id")
				if id == "" {
					id = xmlAttrVal(value.Attr, "id")
				}
				records = append(records, officeObjectRecord{
					kind: "ole", relationship: id, program: xmlAttrVal(value.Attr, "ProgID"),
					name: xmlAttrVal(value.Attr, "ObjectID"),
				})
			case "textpath":
				text := xmlAttrVal(value.Attr, "string")
				if text != "" {
					records = append(records, officeObjectRecord{kind: "wordart", text: text})
				}
			case "wsp":
				inShape = true
				shapeHasTextBox = false
				shape = &officeObjectRecord{kind: "shape"}
			case "txbxContent":
				if inShape {
					shapeHasTextBox = true
				}
			case "prstGeom":
				if inShape && shape != nil {
					shape.geometry = xmlAttrVal(value.Attr, "prst")
				}
			case "prstTxWarp":
				if inShape && shape != nil {
					shape.kind = "wordart"
					shape.geometry = xmlAttrVal(value.Attr, "prst")
				}
			case "t":
				if inShape && value.Name.Space == "http://schemas.openxmlformats.org/drawingml/2006/main" {
					inShapeText = true
				}
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "wsp":
				if shape != nil && !shapeHasTextBox {
					shape.text = strings.TrimSpace(shape.text)
					records = append(records, *shape)
				}
				shape = nil
				inShape = false
			case "t":
				inShapeText = false
			}
		case xml.CharData:
			if inShapeText && shape != nil {
				shape.text += string(value)
			}
		}
	}
	// 同一兼容性回退块可能同时出现 DrawingML 与 VML 描述，按稳定语义去重。
	seen := map[string]bool{}
	unique := make([]officeObjectRecord, 0, len(records))
	for _, record := range records {
		key := officeObjectClassName(record.kind) + "\x00" + record.relationship + "\x00" + record.text
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, record)
	}
	return unique
}

// addWordOfficeObjects 解析对象关系部件并按段落位置追加 pictureNode。
func (w *docxWalker) addWordOfficeObjects(records []officeObjectRecord, parent *layout.NodeRef) []layout.NodeRef {
	refs := make([]layout.NodeRef, 0, len(records))
	for _, record := range records {
		switch officeObjectClassName(record.kind) {
		case "smartart":
			record.target = w.diagramRels[record.relationship]
			if data, err := readZipFileBytes(w.reader, record.target); err == nil && len(data) > 0 {
				record.text = collectDrawingMLText(data)
			}
		case "embedded_object":
			record.target = w.oleRels[record.relationship]
		}
		refs = append(refs, addOfficeObjectPicture(w.doc, record, nil, parent, layout.LayerBody))
	}
	return refs
}

// extractWordTextBoxes 返回段落内所有 w:txbxContent 子树，保持锚点出现顺序。
func extractWordTextBoxes(raw []byte) [][]byte {
	if !bytes.Contains(raw, []byte("txbxContent")) {
		return nil
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var boxes [][]byte
	for {
		token, err := dec.Token()
		if err != nil {
			return boxes
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "txbxContent" {
			continue
		}
		box, err := collectSubTree(dec, start)
		if err != nil {
			return boxes
		}
		boxes = append(boxes, box)
	}
}

// walkTextBoxContent 按正文块规则解析文本框中的段落、表格与内容控件。
func (w *docxWalker) walkTextBoxContent(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	if err := consumeRootElement(dec); err != nil {
		return err
	}
	return w.walkElements(dec, "txbxContent")
}

// mediaImage 返回关系 id 对应图片部件的完整 ImageRef（惰性读取并缓存）。
// 关系缺失或读取失败时仍返回空图片引用；超限媒体只留 MIME/DPI/尺寸信息。
func (w *docxWalker) mediaImage(relID string) *layout.ImageRef {
	target, ok := w.imageRels[relID]
	if !ok {
		return &layout.ImageRef{Size: &layout.ImageSize{}}
	}
	return w.mediaImageTarget(target)
}

// mediaImageTarget 读取指定 zip 图片部件并补齐 MIME、DPI、尺寸与可选 data URI。
func (w *docxWalker) mediaImageTarget(target string) *layout.ImageRef {
	if target == "" {
		return &layout.ImageRef{Size: &layout.ImageSize{}}
	}
	if cached, exists := w.mediaCache[target]; exists {
		copyImage := *cached
		if cached.Size != nil {
			size := *cached.Size
			copyImage.Size = &size
		}
		return &copyImage
	}
	imageRef := &layout.ImageRef{Mimetype: media.MIME(filepath.Ext(target)), Dpi: 72, Size: &layout.ImageSize{}}
	if raw, err := readZipFileBytes(w.reader, target); err == nil {
		imageRef.URI = media.DataURI(imageRef.Mimetype, raw, w.maxImageBytes)
		if config, _, decodeErr := image.DecodeConfig(bytes.NewReader(raw)); decodeErr == nil {
			imageRef.Size = &layout.ImageSize{Width: float64(config.Width), Height: float64(config.Height)}
		}
	}
	w.mediaCache[target] = imageRef
	return w.mediaImageTarget(target)
}

// addWordPictures 把段落内的图片引用逐个产出为 picture 元素：URI 取
// media 关系的 data URI（超限/缺失时留空），首个元素附带段落文本作
// caption，挂 parent 指定的节点（nil 时挂 body）。
// 参数 relIDs 为段内图片引用 id 序列，caption 为段落文本。
func (w *docxWalker) addWordPictures(relIDs []string, caption string, parent *layout.NodeRef) []layout.NodeRef {
	refs := make([]layout.NodeRef, 0, len(relIDs))
	for i, relID := range relIDs {
		ref := w.doc.AddPicture(w.mediaImage(relID), nil, parent)
		if i == 0 && caption != "" {
			w.doc.Pictures[ref.Idx].Caption = caption
		}
		refs = append(refs, ref)
	}
	return refs
}

// addWordCharts 根据段落锚点中的关系 id 读取 chart*.xml，并委托共享 OOXML
// 图表解析器生成图片节点。缺失或不支持的图表部件被安全跳过。
func (w *docxWalker) addWordCharts(relIDs []string, parent *layout.NodeRef) []layout.NodeRef {
	refs := make([]layout.NodeRef, 0, len(relIDs))
	for _, relID := range relIDs {
		target := w.chartRels[relID]
		if target == "" {
			continue
		}
		if ref, ok := addOOXMLChartPictureFromPart(w.doc, w.reader, target, nil, nil, parent); ok {
			refs = append(refs, ref)
		}
	}
	return refs
}

// addWordTitle 处理 Title 样式段落（:2127）：清空层级树，title 挂 body 顶层，
// 后续内容的父槽位（parents[0]）指向该 title。
func (w *docxWalker) addWordTitle(text string) layout.NodeRef {
	w.parents = map[int64]layout.NodeRef{}
	ref := w.doc.AddTitle(text, nil, nil)
	w.parents[0] = ref
	w.breakListAndCode()
	return ref
}

// addWordHeading 处理标题段落：
//   - 层级变深时逐级补隐式 section 分组（name="header-i"，挂 parents[i-1]）；
//   - 层级变浅时截断尾部槽位；
//   - 标题挂 parents[level-1]，并占住 parents[level] 槽位。
//
// 参数 level 为标题层级（1 起），text 为标题文本。
func (w *docxWalker) addWordHeading(level int64, text string) layout.NodeRef {
	cur := w.currentLevel()
	if level > cur {
		for i := cur; i < level; i++ {
			gr := w.doc.AddSectionGroup(fmt.Sprintf("header-%d", i), w.parentAt(i-1))
			w.parents[i] = gr
		}
	} else if level < cur {
		for k := range w.parents {
			if k >= level {
				delete(w.parents, k)
			}
		}
	}
	if level < 1 {
		level = 1
	}
	ref := w.doc.AddHeading(level, text, nil, w.parentAt(level-1))
	w.parents[level] = ref
	w.breakListAndCode()
	return ref
}

// addWordListItem 追加列表项（_manage_list_structure 简化版）：
//   - numId 切换或列表刚被关闭时重置分组栈，新建序列；
//   - ilvl 加深时逐级新建子分组，挂上一级最近的列表项（嵌套组织）；
//   - ilvl 变浅时截断分组栈；
//   - 有序 marker 组内自增（"1."/"2."），无序 marker 为空串。
//
// 参数 numID 为编号 id、ilvl 为缩进层级、ordered 为是否有序、text 为项文本。
func (w *docxWalker) addWordListItem(numID, ilvl int64, ordered bool, text string) layout.NodeRef {
	if text == "" {
		return layout.NodeRef{}
	}
	if !w.listActive || w.listNumID != numID {
		w.listActive = true
		w.listNumID = numID
		w.listGroups = nil
		w.listItems = nil
		w.listCounters = nil
	}
	// ilvl 加深：逐级补子分组，子分组挂上一级最近的列表项下
	for int64(len(w.listGroups)) <= ilvl {
		lv := int64(len(w.listGroups))
		var parent *layout.NodeRef
		if lv == 0 {
			parent = w.parentAt(w.currentLevel() - 1)
		} else {
			p := w.listItems[lv-1]
			parent = &p
		}
		w.listGroups = append(w.listGroups, w.doc.AddListGroup("list", parent))
		w.listItems = append(w.listItems, layout.NodeRef{})
		w.listCounters = append(w.listCounters, 0)
	}
	// ilvl 变浅：截断更深层级（计数随栈一并丢弃，符合重新编号语义）
	if int64(len(w.listGroups)) > ilvl+1 {
		w.listGroups = w.listGroups[:ilvl+1]
		w.listItems = w.listItems[:ilvl+1]
		w.listCounters = w.listCounters[:ilvl+1]
	}
	marker := ""
	if ordered {
		w.listCounters[ilvl]++
		marker = fmt.Sprintf("%d.", w.listCounters[ilvl])
	}
	w.listItems[ilvl] = w.doc.AddListItem(w.listGroups[ilvl], text, ordered, marker, nil)
	w.lastIsCode = false
	return w.listItems[ilvl]
}

// docxParaMeta 无样式标题 fallback 的段落中间表示：保留最终文本与 run 级
// 加粗/字号信息，仅在 fallback 标题重判中使用。
type docxParaMeta struct {
	text  string // 段落最终文本（sanitize+trim，与产出元素 Text 一致）
	bold  bool   // 段落主要 run 加粗（加粗 run 文本多于非加粗 run 文本）
	maxSz int64  // 段内含文本 run 的最大字号（w:sz 半磅值，未指定为 0）
}

// 无样式标题 fallback 的判定阈值。
const (
	// docxFallbackHeadingMaxRunes fallback 标题允许的最大文本长度（rune 数）。
	docxFallbackHeadingMaxRunes = 50
	// docxFallbackHeadingFontStep 字号显著大于正文众数的最小差值
	// （w:sz 半磅值口径，2 半磅 = 1pt）。
	docxFallbackHeadingFontStep = 2
)

// docxHasHeading 判断文档是否已含标题类元素（section_header/title）。
func docxHasHeading(doc *layout.Builder) bool {
	for i := range doc.Texts {
		if doc.Texts[i].Label == layout.LabelSectionHeader || doc.Texts[i].Label == layout.LabelTitle {
			return true
		}
	}
	return false
}

// docxIsHeadingShapedText 预筛标题形文本：非空、长度不超上限、无句末标点
// （。？！；.?!）且不以冒号结尾（冒号常引出正文，判定为非标题）。
func docxIsHeadingShapedText(text string) bool {
	if text == "" || utf8.RuneCountInString(text) > docxFallbackHeadingMaxRunes {
		return false
	}
	if strings.ContainsAny(text, "。？！；.?!") {
		return false
	}
	return !strings.HasSuffix(text, "：") && !strings.HasSuffix(text, ":")
}

// docxModeValue 取出现次数最多的值（众数）；并列取较大值（判定更保守），
// 空映射返回 0。
func docxModeValue(counts map[int64]int64) int64 {
	mode, best := int64(0), int64(-1)
	for v, c := range counts {
		if c > best || (c == best && v > mode) {
			mode, best = v, c
		}
	}
	return mode
}

// applyUnstyledHeadingFallback 仅在文档没有显式标题时，根据段落样式推断标题。
// 候选段落须同时满足以下条件。
//  1. 段落主要 run 加粗（w:b 非 val="0"/"false"，w:bCs 不计），或字号显著
//     大于正文字号众数（w:sz 半磅值差 ≥ docxFallbackHeadingFontStep 即 +1pt；
//     众数排除标题候选自身，避免全大字文档互判；文档全等大时退化为仅加粗）；
//  2. 文本 ≤ docxFallbackHeadingMaxRunes 个 rune；
//  3. 无句末标点（。？！；.?!）且不以冒号结尾；
//  4. 非列表项/code/复选框/公式（paraMetas 只记录普通 text 元素来保证）；
//  5. 非空文本。
//
// 命中段落改标 section_header（保守 1 级）并线性重挂：每个 fallback 标题成为
// 后续内容（含平级标题）的最近祖先，首个标题之前的内容仍挂 body；
// 元素顺序与文本内容不变。
func (w *docxWalker) applyUnstyledHeadingFallback() {
	if len(w.paraMetas) == 0 || docxHasHeading(w.doc) {
		return
	}
	// 预筛标题候选：先按不依赖加粗/字号的文本条件过滤
	candidate := map[int64]bool{}
	for _, child := range w.doc.Body.Children {
		if child.Kind != layout.RefTexts {
			continue
		}
		if meta, ok := w.paraMetas[child.Idx]; ok && docxIsHeadingShapedText(meta.text) {
			candidate[child.Idx] = true
		}
	}
	// 正文字号众数：排除标题候选自身，避免全大字文档互判
	sizeCounts := map[int64]int64{}
	for _, child := range w.doc.Body.Children {
		if child.Kind != layout.RefTexts || candidate[child.Idx] {
			continue
		}
		if meta, ok := w.paraMetas[child.Idx]; ok && meta.maxSz > 0 {
			sizeCounts[meta.maxSz]++
		}
	}
	bodyMode := docxModeValue(sizeCounts)
	// 按序重挂：命中的候选改标标题并成为后续内容的最近祖先
	var prevHeading *layout.NodeRef
	newChildren := make([]layout.NodeRef, 0, len(w.doc.Body.Children))
	for _, child := range w.doc.Body.Children {
		if child.Kind == layout.RefTexts && candidate[child.Idx] {
			meta := w.paraMetas[child.Idx]
			if meta.bold || (bodyMode > 0 && meta.maxSz >= bodyMode+docxFallbackHeadingFontStep) {
				item := &w.doc.Texts[child.Idx]
				item.Label = layout.LabelSectionHeader
				item.TextLevel = 1
				// 首个 fallback 标题留 body 顶层作挂接链根，后续标题挂前一标题下
				if prevHeading == nil {
					newChildren = append(newChildren, child)
				}
				w.doc.ReparentBodyChild(child, prevHeading)
				heading := child
				prevHeading = &heading
				continue
			}
		}
		if prevHeading != nil {
			w.doc.ReparentBodyChild(child, prevHeading)
		} else {
			newChildren = append(newChildren, child)
		}
	}
	w.doc.Body.Children = newChildren
}

// wordTableCell 表格单元格解析产物：跨列/跨行属性、纯文本与子树原始字节。
type wordTableCell struct {
	gridSpan       int64                 // w:gridSpan 跨列数（缺省 1）
	vMergeContinue bool                  // w:vMerge 存在且非 restart（继续合并）
	text           string                // 单元格文本（多段落 "\n" 连接）
	raw            []byte                // tc 子树原始字节（1x1 表降级时重放用）
	formatting     *layout.Formatting    // 单元格内可见 run 的统一格式汇总
	hyperlinkIDs   []string              // 单元格内超链接关系 id
	commentIDs     []string              // 单元格内批注 id
	footnoteIDs    []string              // 单元格内脚注引用 id
	endnoteIDs     []string              // 单元格内尾注引用 id
	revisions      []layout.WordRevision // 单元格内修订审计信息
	fields         []string              // 单元格内 Word 域指令
}

// wordTableRow 表格行解析产物：行首列偏移与单元格序列。
type wordTableRow struct {
	gridBefore int64           // w:gridBefore 行首列偏移
	cells      []wordTableCell // 行内单元格
}

// consumeRootElement 消费子树根元素的开始标签：collectSubTree 的产物以根
// 开始标签开头，二级解析器（表格/行/单元格）遍历子元素前先跳过它。
func consumeRootElement(dec *xml.Decoder) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if _, ok := tok.(xml.StartElement); ok {
			return nil
		}
	}
}

// handleTable 处理 w:tbl：
//  1. 统计 w:tblGrid 网格列数与各行（gridBefore + 单元格跨列/跨行属性）；
//  2. 1x1 表视为版式容器：单元格内容当正文递归处理，不产出 table；
//  3. 否则按网格列游标铺单元格：gridSpan → ColSpan，vMerge continue 扩展
//     锚单元格的 EndRowOffsetIdx 与 RowSpan，首行 column_header=true。
//
// 参数 raw 为 tbl 子树的 XML 字节；返回解析错误。
func (w *docxWalker) handleTable(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	if err := consumeRootElement(dec); err != nil {
		return err
	}
	var rows []wordTableRow
	gridCols := int64(0)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "tblGrid":
			// 统计网格列定义数。
			depth := 1
			for depth > 0 {
				t, err := dec.Token()
				if err != nil {
					return err
				}
				switch tt := t.(type) {
				case xml.StartElement:
					if depth == 1 && tt.Name.Local == "gridCol" {
						gridCols++
					}
					depth++
				case xml.EndElement:
					depth--
				}
			}
		case "tr":
			trRaw, err := collectSubTree(dec, start)
			if err != nil {
				return err
			}
			row, err := parseWordTableRow(trRaw)
			if err != nil {
				return err
			}
			rows = append(rows, row)
		default:
			if err := skipSubTree(dec, start); err != nil {
				return err
			}
		}
	}
	numRows := int64(len(rows))
	if numRows == 0 {
		return nil
	}
	numCols := gridCols
	if numCols <= 0 {
		// 畸形表兜底：无 tblGrid 时取各行累计跨列数的最大值
		for _, row := range rows {
			total := int64(0)
			for _, c := range row.cells {
				total += c.gridSpan
			}
			if total > numCols {
				numCols = total
			}
		}
	}
	if numCols <= 0 {
		return nil
	}
	// 1x1 表：仅剩一个格子的表格视为版式容器，内容按正文继续走
	if numRows == 1 && numCols == 1 && len(rows[0].cells) == 1 {
		// 仍构成代码块边界：边界外的 code 不得与 cell 内 code 合并
		w.forceNewCode = true
		err := w.walkTableCellAsBody(rows[0].cells[0].raw)
		w.forceNewCode = true
		return err
	}
	ref := w.doc.AddTable(nil, numRows, numCols, nil, w.parentAt(w.currentLevel()-1))
	w.doc.Tables[ref.Idx].Data.TableCells = w.tableCells(ref, rows, numCols)
	w.lastIsCode = false
	return nil
}

// tableCells 从每行的 gridBefore 开始排布。纵向续格只扩展上方锚点。
func (w *docxWalker) tableCells(table layout.NodeRef, rows []wordTableRow, numCols int64) []layout.TableCell {
	var cells []layout.TableCell
	anchors := make(map[int64]int)
	for r, row := range rows {
		col := row.gridBefore
		for _, tc := range row.cells {
			if col >= numCols {
				break
			}
			span := max(tc.gridSpan, 1)
			if i, ok := anchors[col]; tc.vMergeContinue && ok {
				anchor := &cells[i]
				anchor.EndRowOffsetIdx = int64(r) + 1
				anchor.RowSpan = anchor.EndRowOffsetIdx - anchor.StartRowOffsetIdx
				col += span
				continue
			}
			anchors[col] = len(cells)
			cell := layout.TableCell{
				Text: tc.text, RowSpan: 1, ColSpan: span,
				StartRowOffsetIdx: int64(r), EndRowOffsetIdx: int64(r) + 1,
				StartColOffsetIdx: col, EndColOffsetIdx: col + span,
				ColumnHeader: r == 0,
			}
			layout.SetCellRef(&cell, w.cellText(table, &tc))
			cells = append(cells, cell)
			col += span
		}
	}
	return cells
}

// 普通单元格只保存显示值，有样式或关联信息时才创建文字节点。
func (w *docxWalker) cellText(table layout.NodeRef, cell *wordTableCell) *layout.NodeRef {
	if cell.formatting == nil && len(cell.hyperlinkIDs) == 0 && len(cell.commentIDs) == 0 &&
		len(cell.footnoteIDs) == 0 && len(cell.endnoteIDs) == 0 &&
		len(cell.revisions) == 0 && len(cell.fields) == 0 {
		return nil
	}
	item := layout.TextNode{
		Parent: &table, ContentLayer: layout.LayerBody, Label: layout.LabelText,
		Text: cell.text, Formatting: cell.formatting,
		Word: &layout.WordDetails{Revisions: cell.revisions, Fields: cell.fields},
	}
	for _, id := range cell.hyperlinkIDs {
		if target := w.hyperlinks[id]; target != "" {
			item.Hyperlink = target
			break
		}
	}
	ref := w.doc.StoreText(item)
	for _, id := range cell.commentIDs {
		w.commentTargets[id] = append(w.commentTargets[id], ref)
	}
	for _, id := range cell.footnoteIDs {
		w.footnoteTargets[id] = append(w.footnoteTargets[id], ref)
	}
	for _, id := range cell.endnoteIDs {
		w.endnoteTargets[id] = append(w.endnoteTargets[id], ref)
	}
	return &ref
}

// parseWordTableRow 解析表格行子树：w:trPr 的 gridBefore 与直接子 w:tc 序列；
// 行内其他元素（trPr 定义等）跳过。
func parseWordTableRow(raw []byte) (wordTableRow, error) {
	var row wordTableRow
	dec := xml.NewDecoder(bytes.NewReader(raw))
	if err := consumeRootElement(dec); err != nil {
		return row, err
	}
	inTrPr := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return row, nil
		}
		if err != nil {
			return row, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			switch start.Name.Local {
			case "trPr":
				inTrPr = true
			case "gridBefore":
				if inTrPr {
					row.gridBefore = xmlAttrInt(start.Attr, "val", 0)
				}
			case "tc":
				tcRaw, err := collectSubTree(dec, start)
				if err != nil {
					return row, err
				}
				cell, err := parseWordTableCell(tcRaw)
				if err != nil {
					return row, err
				}
				cell.raw = tcRaw
				row.cells = append(row.cells, cell)
			default:
				if err := skipSubTree(dec, start); err != nil {
					return row, err
				}
			}
		} else if end, ok := tok.(xml.EndElement); ok && end.Name.Local == "trPr" {
			inTrPr = false
		}
	}
}

// parseWordTableCell 解析单元格子树：w:tcPr 的 gridSpan/vMerge 属性、直接
// 子 w:p 文本及格式/链接/批注；嵌套表格不计入。参数 raw 为 tc 子树 XML。
func parseWordTableCell(raw []byte) (wordTableCell, error) {
	cell := wordTableCell{gridSpan: 1}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	if err := consumeRootElement(dec); err != nil {
		return cell, err
	}
	inTcPr := false
	var paragraphs []string
	formatting := layout.Formatting{Script: layout.ScriptBaseline}
	hasFormatting := false
	seenHyperlinks := map[string]bool{}
	seenComments := map[string]bool{}
	seenFootnotes := map[string]bool{}
	seenEndnotes := map[string]bool{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return cell, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			switch start.Name.Local {
			case "tcPr":
				inTcPr = true
			case "gridSpan":
				if inTcPr {
					cell.gridSpan = xmlAttrInt(start.Attr, "val", 1)
				}
			case "vMerge":
				// vMerge 缺省 val 为 continue（OOXML 规范），restart 才是重新开格
				if inTcPr {
					cell.vMergeContinue = xmlAttrVal(start.Attr, "val") != "restart"
				}
			case "p":
				paragraphRaw, err := collectSubTree(dec, start)
				if err != nil {
					return cell, err
				}
				info, err := parseWordParagraph(paragraphRaw)
				if err != nil {
					return cell, err
				}
				paragraphs = append(paragraphs, markup.SanitizeText(info.text))
				for _, textBox := range extractWordTextBoxes(paragraphRaw) {
					paragraphs = append(paragraphs, wordParagraphTexts(textBox)...)
				}
				if info.formatting != nil {
					hasFormatting = true
					formatting.Bold = formatting.Bold || info.formatting.Bold
					formatting.Italic = formatting.Italic || info.formatting.Italic
					formatting.Underline = formatting.Underline || info.formatting.Underline
					formatting.Strikethrough = formatting.Strikethrough || info.formatting.Strikethrough
					if info.formatting.Script != "" && info.formatting.Script != layout.ScriptBaseline {
						formatting.Script = info.formatting.Script
					}
				}
				for _, id := range info.hyperlinkIDs {
					if !seenHyperlinks[id] {
						seenHyperlinks[id] = true
						cell.hyperlinkIDs = append(cell.hyperlinkIDs, id)
					}
				}
				for _, id := range info.commentIDs {
					if !seenComments[id] {
						seenComments[id] = true
						cell.commentIDs = append(cell.commentIDs, id)
					}
				}
				for _, id := range info.footnoteIDs {
					if !seenFootnotes[id] {
						seenFootnotes[id] = true
						cell.footnoteIDs = append(cell.footnoteIDs, id)
					}
				}
				for _, id := range info.endnoteIDs {
					if !seenEndnotes[id] {
						seenEndnotes[id] = true
						cell.endnoteIDs = append(cell.endnoteIDs, id)
					}
				}
				cell.revisions = append(cell.revisions, info.revisions...)
				cell.fields = append(cell.fields, info.fields...)
			case "tbl", "sdt":
				// 嵌套块整体消费，文本不计入本单元格
				if err := skipSubTree(dec, start); err != nil {
					return cell, err
				}
			default:
				if err := skipSubTree(dec, start); err != nil {
					return cell, err
				}
			}
		} else if end, ok := tok.(xml.EndElement); ok && end.Name.Local == "tcPr" {
			inTcPr = false
		}
	}
	cell.text = strings.Join(paragraphs, "\n")
	if hasFormatting {
		cell.formatting = &formatting
	}
	return cell, nil
}
