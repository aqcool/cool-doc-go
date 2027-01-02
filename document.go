package cooldoc

import "github.com/aqcool/cool-doc-go/internal/layout"

// Document 是各解析器共用的文档布局，Blocks 按阅读顺序排列。
type Document layout.Document

// 各解析器共用同一份布局，转换指针不复制页面、表格或图片。
func fromLayout(d *layout.Document, err error) (*Document, error) { return (*Document)(d), err }

// Text 按阅读顺序拼接可检索的文字。
func (d *Document) Text() string { return (*layout.Document)(d).Text() }

// UnmarshalJSON 校验布局块和关联关系，失败时保留原文档。
func (d *Document) UnmarshalJSON(data []byte) error { return (*layout.Document)(d).UnmarshalJSON(data) }

// Page 表示一页原文、一张幻灯片或一张工作表。页码为数组下标加一。
type Page = layout.Page

// Region 表示布局块在原文中的位置。只知道页码时可省略 Box 和 Range。
type Region = layout.Region

// BlockType 表示原文中的布局块类型。
type BlockType = layout.BlockType

const (
	BlockTitle      = layout.BlockTitle
	BlockHeading    = layout.BlockHeading
	BlockText       = layout.BlockText
	BlockList       = layout.BlockList
	BlockTable      = layout.BlockTable
	BlockImage      = layout.BlockImage
	BlockChart      = layout.BlockChart
	BlockCaption    = layout.BlockCaption
	BlockFormula    = layout.BlockFormula
	BlockCode       = layout.BlockCode
	BlockHeader     = layout.BlockHeader
	BlockFooter     = layout.BlockFooter
	BlockFootnote   = layout.BlockFootnote
	BlockPageNumber = layout.BlockPageNumber
	BlockNote       = layout.BlockNote
	BlockSeal       = layout.BlockSeal
)

// Block 是文档中的一个布局块，同一文档内的 ID 唯一。
type Block = layout.Block

// Table 使用 Rows 保存单元格，无法用行列表示的复杂表格改用 HTML。
type Table = layout.Table

// NewDocument 返回可直接写入布局块的空文档。
func NewDocument() *Document { return (*Document)(layout.NewDocument()) }

// ParseDocument 只读统一布局，拒绝把其他 JSON 静默读成空文档。
func ParseDocument(data []byte) (*Document, error) { return fromLayout(layout.ParseDocument(data)) }

// DocItemLabel 用于解析阶段的分类。
type DocItemLabel = layout.DocItemLabel

// DocItemLabel 常用取值。
const (
	LabelTitle              = layout.LabelTitle
	LabelSectionHeader      = layout.LabelSectionHeader
	LabelText               = layout.LabelText
	LabelParagraph          = layout.LabelParagraph
	LabelListItem           = layout.LabelListItem
	LabelCode               = layout.LabelCode
	LabelFormula            = layout.LabelFormula
	LabelCaption            = layout.LabelCaption
	LabelFootnote           = layout.LabelFootnote
	LabelReference          = layout.LabelReference
	LabelCheckboxSelected   = layout.LabelCheckboxSelected
	LabelCheckboxUnselected = layout.LabelCheckboxUnselected
	LabelTable              = layout.LabelTable
	LabelPicture            = layout.LabelPicture
	// 页眉、页脚和目录。
	LabelPageHeader    = layout.LabelPageHeader
	LabelPageFooter    = layout.LabelPageFooter
	LabelDocumentIndex = layout.LabelDocumentIndex
)

// GroupLabel 分组节点类型。
type GroupLabel = layout.GroupLabel

// GroupLabel 常用取值。
const (
	GroupLabelList           = layout.GroupLabelList
	GroupLabelSection        = layout.GroupLabelSection
	GroupLabelSheet          = layout.GroupLabelSheet
	GroupLabelCommentSection = layout.GroupLabelCommentSection
)

// ContentLayer 内容层：正文/版式家具/不可见/备注。
type ContentLayer = layout.ContentLayer

// ContentLayer 取值。
const (
	LayerBody       = layout.LayerBody
	LayerFurniture  = layout.LayerFurniture
	LayerBackground = layout.LayerBackground
	LayerInvisible  = layout.LayerInvisible
	LayerNotes      = layout.LayerNotes
)

// CoordOrigin bbox 坐标原点：TOPLEFT（默认）/ BOTTOMLEFT（pptx 等页面坐标系使用）。
type CoordOrigin = layout.CoordOrigin

// CoordOrigin 取值。
const (
	CoordOriginTopLeft    = layout.CoordOriginTopLeft
	CoordOriginBottomLeft = layout.CoordOriginBottomLeft
)

// SourceBox 页面/页内坐标边界框；坐标原点由 CoordOrigin 决定（默认 TOPLEFT）。
type SourceBox = layout.SourceBox

// ScriptPosition 表示文本相对基线的位置。
type ScriptPosition = layout.ScriptPosition

const (
	ScriptBaseline = layout.ScriptBaseline
	ScriptSub      = layout.ScriptSub
	ScriptSuper    = layout.ScriptSuper
)

// Formatting 表示单个文本元素的统一样式。
type Formatting = layout.Formatting

// TableCell 表格单元格；行列偏移 start 闭 end 开（end=普通单元格 start+1）。
type TableCell = layout.TableCell

// TableOrientation 表示表格在页面中的逆时针旋转角度。
type TableOrientation = layout.TableOrientation

const (
	TableOrientation0   = layout.TableOrientation0
	TableOrientation90  = layout.TableOrientation90
	TableOrientation180 = layout.TableOrientation180
	TableOrientation270 = layout.TableOrientation270
)

// TableData 描述解析阶段使用的稀疏单元格。
type TableData = layout.TableData

// ImageSize 图片像素尺寸。
type ImageSize = layout.ImageSize

// ImageRef 图片资产引用：内嵌为 base64 data URI，也可为 http(s)/路径引用。
type ImageRef = layout.ImageRef

// PredictionMeta 是带可选置信度和来源的预测元数据基类。
type PredictionMeta = layout.PredictionMeta

// PictureClassificationPrediction 表示图片分类的一项预测。
type PictureClassificationPrediction = layout.PictureClassificationPrediction

// PictureClassificationMetaField 保存图片分类预测列表。
type PictureClassificationMetaField = layout.PictureClassificationMetaField

// TabularChartMetaField 保存图表标题和表格化数据。
type TabularChartMetaField = layout.TabularChartMetaField

// PictureMeta 保存渲染和提取图表所需的属性。
type PictureMeta = layout.PictureMeta
