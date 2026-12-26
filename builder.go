package cooldoc

import (
	"fmt"
	"strings"
)

// DocItemLabel 用于 PDF 视觉钩子和解析阶段的分类。
type DocItemLabel string

// DocItemLabel 常用取值。
const (
	LabelTitle              DocItemLabel = "title"
	LabelSectionHeader      DocItemLabel = "section_header"
	LabelText               DocItemLabel = "text"
	LabelParagraph          DocItemLabel = "paragraph"
	LabelListItem           DocItemLabel = "list_item"
	LabelCode               DocItemLabel = "code"
	LabelFormula            DocItemLabel = "formula"
	LabelCaption            DocItemLabel = "caption"
	LabelFootnote           DocItemLabel = "footnote"
	LabelReference          DocItemLabel = "reference"
	LabelCheckboxSelected   DocItemLabel = "checkbox_selected"
	LabelCheckboxUnselected DocItemLabel = "checkbox_unselected"
	LabelTable              DocItemLabel = "table"
	LabelPicture            DocItemLabel = "picture"
	// 版式家具与目录细分类（PDF 后端用于
	// 页眉/页脚跨页指纹与目录点线区域的行级标注）。
	LabelPageHeader    DocItemLabel = "page_header"
	LabelPageFooter    DocItemLabel = "page_footer"
	LabelDocumentIndex DocItemLabel = "document_index"
)

// GroupLabel 分组节点类型。
type GroupLabel string

// GroupLabel 常用取值。
const (
	GroupLabelList           GroupLabel = "list"
	GroupLabelSection        GroupLabel = "section"
	GroupLabelSheet          GroupLabel = "sheet"
	GroupLabelCommentSection GroupLabel = "comment_section"
)

// ContentLayer 内容层：正文/版式家具/不可见/备注。
type ContentLayer string

// ContentLayer 取值。
const (
	LayerBody       ContentLayer = "body"
	LayerFurniture  ContentLayer = "furniture"
	LayerBackground ContentLayer = "background"
	LayerInvisible  ContentLayer = "invisible"
	LayerNotes      ContentLayer = "notes"
)

// CoordOrigin bbox 坐标原点：TOPLEFT（默认）/ BOTTOMLEFT（pptx 等页面坐标系使用）。
type CoordOrigin string

// CoordOrigin 取值。
const (
	CoordOriginTopLeft    CoordOrigin = "TOPLEFT"
	CoordOriginBottomLeft CoordOrigin = "BOTTOMLEFT"
)

type nodeKind string

// 顶层集合名。
const (
	refBody      nodeKind = "body"
	refFurniture nodeKind = "furniture"
	refGroups    nodeKind = "groups"
	refTexts     nodeKind = "texts"
	refTables    nodeKind = "tables"
	refPictures  nodeKind = "pictures"
)

type nodeRef struct {
	Kind nodeKind
	Idx  int64
}

// commentRef 是可选携带字符区间的细粒度引用，用于评论等注释关系。
type commentRef struct {
	nodeRef
	Range *[2]int64
}

// SourceBox 页面/页内坐标边界框；坐标原点由 CoordOrigin 决定（默认 TOPLEFT）。
type SourceBox struct {
	L           float64     `json:"l"`
	T           float64     `json:"t"`
	R           float64     `json:"r"`
	B           float64     `json:"b"`
	CoordOrigin CoordOrigin `json:"coord_origin"`
}

// sourcePosition 元素来源证据：页号 + 页内 bbox + 字符偏移区间（0 起，[start,end)）。
// 一个元素跨行/跨页时可有多段。
type sourcePosition struct {
	PageNo     int64
	BBox       *SourceBox
	Confidence *float32
	CharSpan   [2]int64
}

// ScriptPosition 表示文本相对基线的位置。
type ScriptPosition string

const (
	ScriptBaseline ScriptPosition = "baseline"
	ScriptSub      ScriptPosition = "sub"
	ScriptSuper    ScriptPosition = "super"
)

// Formatting 表示单个文本元素的统一样式。
type Formatting struct {
	Bold          bool
	Italic        bool
	Underline     bool
	Strikethrough bool
	Script        ScriptPosition
}

type wordDetails struct {
	revisions []wordRevision
	fields    []string
}

type textNode struct {
	Parent       *nodeRef
	Children     []nodeRef
	ContentLayer ContentLayer
	Comment      *officeCommentData
	FlatHeading  bool
	word         *wordDetails
	Label        DocItemLabel
	Prov         []sourcePosition
	Comments     []commentRef
	Orig         string
	Text         string
	// —— 以下为按 label 分派的专属字段 ——
	TextLevel    int64       // section_header：标题层级（1 起）
	Enumerated   *bool       // list_item：是否有序
	Marker       string      // list_item：序号标记（"1."/"·"）
	CodeLanguage string      // code：代码语言
	Hyperlink    string      // 行内链接目标
	Formatting   *Formatting // 统一文本样式
	Captions     []nodeRef   // code：标题说明引用
	Footnotes    []nodeRef   // code：脚注引用
	Image        *ImageRef   // code：可选渲染图
}

// groupNode groups[] 分组节点：标题隐式 section、列表 group、sheet/slide 组等。
type groupNode struct {
	Parent       *nodeRef
	Children     []nodeRef
	ContentLayer ContentLayer
	Comment      *officeCommentData
	Label        GroupLabel
	Name         string
}

// TableCell 表格单元格；行列偏移 start 闭 end 开（end=普通单元格 start+1）。
type TableCell struct {
	BBox              *SourceBox `json:"bbox,omitempty"`
	RowSpan           int64      `json:"row_span"`
	ColSpan           int64      `json:"col_span"`
	StartRowOffsetIdx int64      `json:"start_row_offset_idx"`
	EndRowOffsetIdx   int64      `json:"end_row_offset_idx"`
	StartColOffsetIdx int64      `json:"start_col_offset_idx"`
	EndColOffsetIdx   int64      `json:"end_col_offset_idx"`
	Text              string     `json:"text"`
	ColumnHeader      bool       `json:"column_header"`
	RowHeader         bool       `json:"row_header"`
	RowSection        bool       `json:"row_section"`
	Fillable          bool       `json:"fillable"`
	ref               *nodeRef
}

// TableOrientation 表示表格在页面中的逆时针旋转角度。
type TableOrientation string

const (
	TableOrientation0   TableOrientation = "rot_0"
	TableOrientation90  TableOrientation = "rot_90"
	TableOrientation180 TableOrientation = "rot_180"
	TableOrientation270 TableOrientation = "rot_270"
)

// TableData 描述解析阶段和 PDF 视觉钩子使用的稀疏单元格。
type TableData struct {
	TableCells  []TableCell      `json:"table_cells"`
	NumRows     int64            `json:"num_rows"`
	NumCols     int64            `json:"num_cols"`
	Orientation TableOrientation `json:"orientation"`
}

// tableNode tables[] 表格元素。
type tableNode struct {
	Table        *Table
	Parent       *nodeRef
	Children     []nodeRef
	ContentLayer ContentLayer
	Pivot        *xlsxPivotTableMeta
	word         *wordDetails
	Label        DocItemLabel
	Prov         []sourcePosition
	Comments     []commentRef
	Captions     []nodeRef
	Footnotes    []nodeRef
	Image        *ImageRef
	Caption      string
	Data         *TableData
}

// ImageSize 图片像素尺寸。
type ImageSize struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ImageRef 图片资产引用：内嵌为 base64 data URI，也可为 http(s)/路径引用。
type ImageRef struct {
	Mimetype string
	Dpi      int64
	Size     *ImageSize
	URI      string
}

// PredictionMeta 是带可选置信度和来源的预测元数据基类。
type PredictionMeta struct {
	Confidence *float64 `json:"confidence,omitempty"`
	CreatedBy  string   `json:"created_by,omitempty"`
}

// PictureClassificationPrediction 表示图片分类的一项预测。
type PictureClassificationPrediction struct {
	PredictionMeta
	ClassName string `json:"class_name"`
}

// PictureClassificationMetaField 保存图片分类预测列表。
type PictureClassificationMetaField struct {
	Predictions []PictureClassificationPrediction `json:"predictions"`
}

// TabularChartMetaField 保存图表标题和表格化数据。
type TabularChartMetaField struct {
	PredictionMeta
	Title     string     `json:"title,omitempty"`
	ChartData *TableData `json:"chart_data"`
}

// PictureMeta 保存渲染和提取图表所需的属性。
type PictureMeta struct {
	Classification *PictureClassificationMetaField
	TabularChart   *TabularChartMetaField

	SeriesTypes  []string
	ObjectTarget string
}

// pictureNode 表示图片、图表或嵌入对象。
type pictureNode struct {
	Parent       *nodeRef
	Children     []nodeRef
	ContentLayer ContentLayer
	Meta         *PictureMeta
	word         *wordDetails
	Label        DocItemLabel
	Prov         []sourcePosition
	Comments     []commentRef
	Captions     []nodeRef
	Footnotes    []nodeRef
	Caption      string
	Image        *ImageRef
}

// sourceMeta 文档级元数据：各解析器尽力填充（OOXML docProps/core.xml、
// PDF 页数、EML 邮件头等），只供解析器使用。
type sourceMeta struct {
	Title     string // 文档标题（dc:title / 邮件 Subject）
	Author    string // 作者（dc:creator / 邮件 From 显示名）
	Subject   string // 主题（dc:subject / 邮件 Subject）
	Language  string // 语言（dc:language）
	PageCount int    // 页数（PDF 页数 / pptx slide 数 / xlsx 可见 sheet 数）
	CreatedAt string // 创建时间（dcterms:created / 邮件 Date，RFC3339 UTC）
}

// 复杂格式的临时解析状态。分组、样式和原始坐标不参与文档序列化。
type layoutBuilder struct {
	Name            string
	Meta            *sourceMeta
	Body, Furniture *groupNode
	Groups          []groupNode
	Texts           []textNode
	Pictures        []pictureNode
	Tables          []tableNode
	Pages           []Page
}

func newLayout(name string) *layoutBuilder {
	return &layoutBuilder{Name: name, Body: &groupNode{ContentLayer: LayerBody}, Furniture: &groupNode{ContentLayer: LayerFurniture}}
}

func (r nodeRef) String() string { return fmt.Sprintf("%s-%d", r.Kind, r.Idx+1) }

// bodyRef 返回指向 body 的引用。
func (d *layoutBuilder) bodyRef() nodeRef { return nodeRef{Kind: refBody} }

// furnitureRef 返回指向 furniture 根节点的引用。
func (d *layoutBuilder) furnitureRef() nodeRef { return nodeRef{Kind: refFurniture} }

func (d *layoutBuilder) AddPage(pageNo int64, width, height float64) {
	if pageNo < 1 {
		return
	}
	for int64(len(d.Pages)) < pageNo {
		d.Pages = append(d.Pages, Page{})
	}
	d.Pages[pageNo-1].Width = width
	d.Pages[pageNo-1].Height = height
}

// AddText 追加文本元素并挂到 parent（nil 则挂 body），返回元素自身引用。
func (d *layoutBuilder) AddText(label DocItemLabel, text string, prov []sourcePosition, parent *nodeRef) nodeRef {
	item := textNode{
		Parent:       d.parentOrBody(parent),
		Children:     []nodeRef{},
		ContentLayer: LayerBody,
		Label:        label,
		Prov:         nonNilProvenance(prov),
		Orig:         text,
		Text:         text,
	}
	d.Texts = append(d.Texts, item)
	ref := nodeRef{Kind: refTexts, Idx: int64(len(d.Texts) - 1)}
	d.appendChild(parent, ref)
	return ref
}

// AddTitle 追加文档主标题（label=title）。
func (d *layoutBuilder) AddTitle(text string, prov []sourcePosition, parent *nodeRef) nodeRef {
	return d.AddText(LabelTitle, text, prov, parent)
}

// AddHeading 追加章节标题（label=section_header，level 从 1 起）。
func (d *layoutBuilder) AddHeading(level int64, text string, prov []sourcePosition, parent *nodeRef) nodeRef {
	ref := d.AddText(LabelSectionHeader, text, prov, parent)
	d.Texts[ref.Idx].TextLevel = level
	return ref
}

// AddCode 追加代码块（label=code，可携带语言标记）。
func (d *layoutBuilder) AddCode(text, language string, prov []sourcePosition, parent *nodeRef) nodeRef {
	ref := d.AddText(LabelCode, text, prov, parent)
	d.Texts[ref.Idx].CodeLanguage = language
	return ref
}

// AddFormula 追加公式（label=formula，text 存 LaTeX 源码）。
func (d *layoutBuilder) AddFormula(text string, prov []sourcePosition, parent *nodeRef) nodeRef {
	return d.AddText(LabelFormula, text, prov, parent)
}

// AddCheckbox 追加复选框（选中/未选中），并清除文本中的 ☐☑☒ 前缀符号。
func (d *layoutBuilder) AddCheckbox(checked bool, text string, prov []sourcePosition, parent *nodeRef) nodeRef {
	label := LabelCheckboxUnselected
	if checked {
		label = LabelCheckboxSelected
	}
	text = strings.TrimLeft(text, "☐☑☒ \t")
	return d.AddText(label, text, prov, parent)
}

// AddListGroup 追加列表分组（label=list），返回分组引用。
func (d *layoutBuilder) AddListGroup(name string, parent *nodeRef) nodeRef {
	item := groupNode{
		Parent:       d.parentOrBody(parent),
		Children:     []nodeRef{},
		ContentLayer: LayerBody,
		Label:        GroupLabelList,
		Name:         name,
	}
	d.Groups = append(d.Groups, item)
	ref := nodeRef{Kind: refGroups, Idx: int64(len(d.Groups) - 1)}
	d.appendChild(parent, ref)
	return ref
}

// AddListItem 向列表分组追加列表项（label=list_item）。
func (d *layoutBuilder) AddListItem(group nodeRef, text string, enumerated bool, marker string, prov []sourcePosition) nodeRef {
	enumeratedFlag := enumerated
	ref := d.AddText(LabelListItem, text, prov, &group)
	d.Texts[ref.Idx].Enumerated = &enumeratedFlag
	d.Texts[ref.Idx].Marker = marker
	return ref
}

func (d *layoutBuilder) addRowTable(t *Table, prov []sourcePosition, parent *nodeRef) nodeRef {
	ref := nodeRef{Kind: refTables, Idx: int64(len(d.Tables))}
	d.Tables = append(d.Tables, tableNode{Parent: d.parentOrBody(parent), ContentLayer: LayerBody, Label: LabelTable, Prov: prov, Table: t})
	d.appendChild(parent, ref)
	return ref
}

// AddTable 追加表格元素（cells 的行列偏移须 start 闭 end 开）。
func (d *layoutBuilder) AddTable(cells []TableCell, numRows, numCols int64, prov []sourcePosition, parent *nodeRef) nodeRef {
	if cells == nil {
		cells = []TableCell{}
	}
	item := tableNode{
		Parent:       d.parentOrBody(parent),
		Children:     []nodeRef{},
		ContentLayer: LayerBody,
		Label:        LabelTable,
		Prov:         nonNilProvenance(prov),
		Captions:     []nodeRef{},

		Footnotes: []nodeRef{},
		Data:      &TableData{TableCells: cells, NumRows: numRows, NumCols: numCols},
	}
	d.Tables = append(d.Tables, item)
	ref := nodeRef{Kind: refTables, Idx: int64(len(d.Tables) - 1)}
	d.appendChild(parent, ref)
	return ref
}

// AddPicture 追加图片元素。
func (d *layoutBuilder) AddPicture(img *ImageRef, prov []sourcePosition, parent *nodeRef) nodeRef {
	item := pictureNode{
		Parent:       d.parentOrBody(parent),
		Children:     []nodeRef{},
		ContentLayer: LayerBody,
		Label:        LabelPicture,
		Prov:         nonNilProvenance(prov),
		Captions:     []nodeRef{},

		Footnotes: []nodeRef{},
		Image:     img,
	}
	d.Pictures = append(d.Pictures, item)
	ref := nodeRef{Kind: refPictures, Idx: int64(len(d.Pictures) - 1)}
	d.appendChild(parent, ref)
	return ref
}

// nonNilProvenance 保证空列表稳定输出为 [] 而不是 null。
func nonNilProvenance(prov []sourcePosition) []sourcePosition {
	if prov == nil {
		return []sourcePosition{}
	}
	return prov
}

// AddSectionGroup 追加隐式 section 分组（标题层级树中用于跳级补位，
// 对齐 msword_backend 的 SECTION group 与 html_backend 的跳级行为）。
func (d *layoutBuilder) AddSectionGroup(name string, parent *nodeRef) nodeRef {
	item := groupNode{
		Parent:       d.parentOrBody(parent),
		Children:     []nodeRef{},
		ContentLayer: LayerBody,
		Label:        GroupLabelSection,
		Name:         name,
	}
	d.Groups = append(d.Groups, item)
	ref := nodeRef{Kind: refGroups, Idx: int64(len(d.Groups) - 1)}
	d.appendChild(parent, ref)
	return ref
}

// addGroupNode 内部通用分组追加（AddListGroup/AddSectionGroup 共用）。

// parentOrBody parent 为空时回退到 body 引用。
func (d *layoutBuilder) parentOrBody(parent *nodeRef) *nodeRef {
	if parent == nil {
		r := d.bodyRef()
		return &r
	}
	p := *parent
	return &p
}

// appendChild 把子引用挂到 parent 节点的 children（nil 则挂 body）。
func (d *layoutBuilder) appendChild(parent *nodeRef, child nodeRef) {
	target := d.parentOrBody(parent)
	switch target.Kind {
	case refBody:
		d.Body.Children = append(d.Body.Children, child)
	case refFurniture:
		if d.Furniture != nil {
			d.Furniture.Children = append(d.Furniture.Children, child)
		}
	case refGroups:
		if target.Idx >= 0 && target.Idx < int64(len(d.Groups)) {
			d.Groups[target.Idx].Children = append(d.Groups[target.Idx].Children, child)
		}
	case refTexts:
		if target.Idx >= 0 && target.Idx < int64(len(d.Texts)) {
			d.Texts[target.Idx].Children = append(d.Texts[target.Idx].Children, child)
		}
	case refTables:
		if target.Idx >= 0 && target.Idx < int64(len(d.Tables)) {
			d.Tables[target.Idx].Children = append(d.Tables[target.Idx].Children, child)
		}
	case refPictures:
		if target.Idx >= 0 && target.Idx < int64(len(d.Pictures)) {
			d.Pictures[target.Idx].Children = append(d.Pictures[target.Idx].Children, child)
		}
	}
}
