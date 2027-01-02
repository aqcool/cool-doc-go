package layout

import (
	"fmt"
	"strings"
)

// DocItemLabel 用于解析阶段的分类。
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
	// 页眉、页脚和目录。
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

type NodeKind string

// 顶层集合名。
const (
	RefBody      NodeKind = "body"
	RefFurniture NodeKind = "furniture"
	RefGroups    NodeKind = "groups"
	RefTexts     NodeKind = "texts"
	RefTables    NodeKind = "tables"
	RefPictures  NodeKind = "pictures"
)

type NodeRef struct {
	Kind NodeKind
	Idx  int64
}

// CommentRef 是可选携带字符区间的细粒度引用，用于评论等注释关系。
type CommentRef struct {
	NodeRef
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

// SourcePosition 元素来源证据：页号 + 页内 bbox + 字符偏移区间（0 起，[start,end)）。
// 一个元素跨行/跨页时可有多段。
type SourcePosition struct {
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

type WordDetails struct {
	Revisions []WordRevision
	Fields    []string
}

type TextNode struct {
	Parent       *NodeRef
	Children     []NodeRef
	ContentLayer ContentLayer
	Comment      *OfficeCommentData
	FlatHeading  bool
	Word         *WordDetails
	Label        DocItemLabel
	Prov         []SourcePosition
	Comments     []CommentRef
	Orig         string
	Text         string
	// —— 以下为按 label 分派的专属字段 ——
	TextLevel    int64       // section_header：标题层级（1 起）
	Enumerated   *bool       // list_item：是否有序
	Marker       string      // list_item：序号标记（"1."/"·"）
	CodeLanguage string      // code：代码语言
	Hyperlink    string      // 行内链接目标
	Formatting   *Formatting // 统一文本样式
	Captions     []NodeRef   // code：标题说明引用
	Footnotes    []NodeRef   // code：脚注引用
	Image        *ImageRef   // code：可选渲染图
}

// GroupNode groups[] 分组节点：标题隐式 section、列表 group、sheet/slide 组等。
type GroupNode struct {
	Parent       *NodeRef
	Children     []NodeRef
	ContentLayer ContentLayer
	Comment      *OfficeCommentData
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
	ref               *NodeRef
}

// TableOrientation 表示表格在页面中的逆时针旋转角度。
type TableOrientation string

const (
	TableOrientation0   TableOrientation = "rot_0"
	TableOrientation90  TableOrientation = "rot_90"
	TableOrientation180 TableOrientation = "rot_180"
	TableOrientation270 TableOrientation = "rot_270"
)

// TableData 描述解析阶段使用的稀疏单元格。
type TableData struct {
	TableCells  []TableCell      `json:"table_cells"`
	NumRows     int64            `json:"num_rows"`
	NumCols     int64            `json:"num_cols"`
	Orientation TableOrientation `json:"orientation"`
}

// TableNode tables[] 表格元素。
type TableNode struct {
	Table        *Table
	Parent       *NodeRef
	Children     []NodeRef
	ContentLayer ContentLayer
	Pivot        *PivotTableMeta
	Word         *WordDetails
	Label        DocItemLabel
	Prov         []SourcePosition
	Comments     []CommentRef
	Captions     []NodeRef
	Footnotes    []NodeRef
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
	Parent       *NodeRef
	Children     []NodeRef
	ContentLayer ContentLayer
	Meta         *PictureMeta
	Word         *WordDetails
	Label        DocItemLabel
	Prov         []SourcePosition
	Comments     []CommentRef
	Captions     []NodeRef
	Footnotes    []NodeRef
	Caption      string
	Image        *ImageRef
}

// SourceMeta 文档级元数据：各解析器尽力填充（OOXML docProps/core.xml、
// EML 邮件头等），只供解析器使用。
type SourceMeta struct {
	Title     string // 文档标题（dc:title / 邮件 Subject）
	Author    string // 作者（dc:creator / 邮件 From 显示名）
	Subject   string // 主题（dc:subject / 邮件 Subject）
	Language  string // 语言（dc:language）
	PageCount int    // 页数（pptx slide 数 / xlsx 可见 sheet 数）
	CreatedAt string // 创建时间（dcterms:created / 邮件 Date，RFC3339 UTC）
}

// 复杂格式的临时解析状态。分组、样式和原始坐标不参与文档序列化。
type Builder struct {
	Name            string
	Meta            *SourceMeta
	Body, Furniture *GroupNode
	Groups          []GroupNode
	Texts           []TextNode
	Pictures        []pictureNode
	Tables          []TableNode
	Pages           []Page
}

func NewBuilder(name string) *Builder {
	return &Builder{Name: name, Body: &GroupNode{ContentLayer: LayerBody}, Furniture: &GroupNode{ContentLayer: LayerFurniture}}
}

func (r NodeRef) String() string { return fmt.Sprintf("%s-%d", r.Kind, r.Idx+1) }

// bodyRef 返回指向 body 的引用。
func (d *Builder) bodyRef() NodeRef { return NodeRef{Kind: RefBody} }

// FurnitureRef 返回指向 furniture 根节点的引用。
func (d *Builder) FurnitureRef() NodeRef { return NodeRef{Kind: RefFurniture} }

func (d *Builder) AddPage(pageNo int64, width, height float64) {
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
func (d *Builder) AddText(label DocItemLabel, text string, prov []SourcePosition, parent *NodeRef) NodeRef {
	parent = d.ParentOrBody(parent)
	ref := d.StoreText(TextNode{
		Parent: parent, ContentLayer: LayerBody, Label: label,
		Prov: prov, Text: text,
	})
	d.AppendChild(parent, ref)
	return ref
}

// 表格内文字和图表说明由所属节点引用，不单独挂到正文。
func (d *Builder) StoreText(item TextNode) NodeRef {
	ref := NodeRef{Kind: RefTexts, Idx: int64(len(d.Texts))}
	item.Orig = item.Text
	d.Texts = append(d.Texts, item)
	return ref
}

func (d *Builder) AddCaption(parent NodeRef, text string, prov []SourcePosition) {
	if text == "" {
		return
	}
	item := TextNode{Parent: &parent, Label: LabelCaption, Text: text, Prov: prov}
	switch parent.Kind {
	case RefPictures:
		p := &d.Pictures[parent.Idx]
		item.ContentLayer = p.ContentLayer
		p.Captions = append(p.Captions, d.StoreText(item))
	case RefTables:
		t := &d.Tables[parent.Idx]
		item.ContentLayer = t.ContentLayer
		t.Captions = append(t.Captions, d.StoreText(item))
	}
}

// AddTitle 追加文档主标题（label=title）。
func (d *Builder) AddTitle(text string, prov []SourcePosition, parent *NodeRef) NodeRef {
	return d.AddText(LabelTitle, text, prov, parent)
}

// AddHeading 追加章节标题（label=section_header，level 从 1 起）。
func (d *Builder) AddHeading(level int64, text string, prov []SourcePosition, parent *NodeRef) NodeRef {
	ref := d.AddText(LabelSectionHeader, text, prov, parent)
	d.Texts[ref.Idx].TextLevel = level
	return ref
}

// AddCode 追加代码块（label=code，可携带语言标记）。
func (d *Builder) AddCode(text, language string, prov []SourcePosition, parent *NodeRef) NodeRef {
	ref := d.AddText(LabelCode, text, prov, parent)
	d.Texts[ref.Idx].CodeLanguage = language
	return ref
}

// AddFormula 追加公式（label=formula，text 存 LaTeX 源码）。
func (d *Builder) AddFormula(text string, prov []SourcePosition, parent *NodeRef) NodeRef {
	return d.AddText(LabelFormula, text, prov, parent)
}

// AddCheckbox 追加复选框（选中/未选中），并清除文本中的 ☐☑☒ 前缀符号。
func (d *Builder) AddCheckbox(checked bool, text string, prov []SourcePosition, parent *NodeRef) NodeRef {
	label := LabelCheckboxUnselected
	if checked {
		label = LabelCheckboxSelected
	}
	text = strings.TrimLeft(text, "☐☑☒ \t")
	return d.AddText(label, text, prov, parent)
}

// AddListGroup 追加列表分组（label=list），返回分组引用。
func (d *Builder) AddListGroup(name string, parent *NodeRef) NodeRef {
	return d.AddGroup(GroupNode{Label: GroupLabelList, Name: name, ContentLayer: LayerBody}, parent)
}

func (d *Builder) AddSectionGroup(name string, parent *NodeRef) NodeRef {
	return d.AddGroup(GroupNode{Label: GroupLabelSection, Name: name, ContentLayer: LayerBody}, parent)
}

func (d *Builder) AddGroup(group GroupNode, parent *NodeRef) NodeRef {
	group.Parent = d.ParentOrBody(parent)
	ref := NodeRef{Kind: RefGroups, Idx: int64(len(d.Groups))}
	d.Groups = append(d.Groups, group)
	d.AppendChild(group.Parent, ref)
	return ref
}

// AddListItem 向列表分组追加列表项（label=list_item）。
func (d *Builder) AddListItem(group NodeRef, text string, enumerated bool, marker string, prov []SourcePosition) NodeRef {
	ref := d.AddText(LabelListItem, text, prov, &group)
	d.Texts[ref.Idx].Enumerated = &enumerated
	d.Texts[ref.Idx].Marker = marker
	return ref
}

func (d *Builder) AddRowTable(t *Table, prov []SourcePosition, parent *NodeRef) NodeRef {
	return d.addTable(TableNode{Table: t, Prov: prov}, parent)
}

// AddTable 追加稀疏表格，单元格的行列范围左闭右开。
func (d *Builder) AddTable(cells []TableCell, numRows, numCols int64, prov []SourcePosition, parent *NodeRef) NodeRef {
	data := &TableData{TableCells: cells, NumRows: numRows, NumCols: numCols}
	return d.addTable(TableNode{Data: data, Prov: prov}, parent)
}

func (d *Builder) addTable(table TableNode, parent *NodeRef) NodeRef {
	table.Parent = d.ParentOrBody(parent)
	table.ContentLayer = LayerBody
	table.Label = LabelTable
	ref := NodeRef{Kind: RefTables, Idx: int64(len(d.Tables))}
	d.Tables = append(d.Tables, table)
	d.AppendChild(table.Parent, ref)
	return ref
}

// AddPicture 追加图片元素。
func (d *Builder) AddPicture(img *ImageRef, prov []SourcePosition, parent *NodeRef) NodeRef {
	ref := NodeRef{Kind: RefPictures, Idx: int64(len(d.Pictures))}
	parent = d.ParentOrBody(parent)
	d.Pictures = append(d.Pictures, pictureNode{
		Parent: parent, ContentLayer: LayerBody, Label: LabelPicture,
		Prov: prov, Image: img,
	})
	d.AppendChild(parent, ref)
	return ref
}

// ParentOrBody parent 为空时回退到 body 引用。
func (d *Builder) ParentOrBody(parent *NodeRef) *NodeRef {
	if parent == nil {
		r := d.bodyRef()
		return &r
	}
	p := *parent
	return &p
}

func (d *Builder) AppendChild(target *NodeRef, child NodeRef) {
	switch target.Kind {
	case RefBody:
		d.Body.Children = append(d.Body.Children, child)
	case RefFurniture:
		d.Furniture.Children = append(d.Furniture.Children, child)
	case RefGroups:
		if target.Idx >= 0 && target.Idx < int64(len(d.Groups)) {
			d.Groups[target.Idx].Children = append(d.Groups[target.Idx].Children, child)
		}
	case RefTexts:
		if target.Idx >= 0 && target.Idx < int64(len(d.Texts)) {
			d.Texts[target.Idx].Children = append(d.Texts[target.Idx].Children, child)
		}
	case RefTables:
		if target.Idx >= 0 && target.Idx < int64(len(d.Tables)) {
			d.Tables[target.Idx].Children = append(d.Tables[target.Idx].Children, child)
		}
	case RefPictures:
		if target.Idx >= 0 && target.Idx < int64(len(d.Pictures)) {
			d.Pictures[target.Idx].Children = append(d.Pictures[target.Idx].Children, child)
		}
	}
}

func CellRef(cell *TableCell) *NodeRef         { return cell.ref }
func SetCellRef(cell *TableCell, ref *NodeRef) { cell.ref = ref }

// ReparentBodyChild 把 body 顶层元素改挂到新 parent：更新元素自身 Parent 并
// 追加到新 parent 的 children（旧 parent 必为 body，其 children 由调用方重建）。
func (d *Builder) ReparentBodyChild(child NodeRef, newParent *NodeRef) {
	newParent = d.ParentOrBody(newParent)
	switch child.Kind {
	case RefTexts:
		d.Texts[child.Idx].Parent = newParent
	case RefGroups:
		d.Groups[child.Idx].Parent = newParent
	case RefTables:
		d.Tables[child.Idx].Parent = newParent
	case RefPictures:
		d.Pictures[child.Idx].Parent = newParent
	}
	d.AppendChild(newParent, child)
}
