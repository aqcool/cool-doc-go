package cooldoc

import "github.com/aqcool/cool-doc-go/internal/layout"

const SourceGolight = layout.SourceGolight

// ItemType 区分检索条目的内容类型。
type ItemType = layout.ItemType

const (
	ItemTypeText     = layout.ItemTypeText
	ItemTypeImage    = layout.ItemTypeImage
	ItemTypeTable    = layout.ItemTypeTable
	ItemTypeEquation = layout.ItemTypeEquation
	ItemTypeGeneric  = layout.ItemTypeGeneric
)

// BBox 表示元素在页面内的边界框（left/top/right/bottom）。
type BBox = layout.BBox

// Item 是从文档块生成的检索条目，字段按内容类型填充。
type Item = layout.Item

// ToContentList 仅在显式请求时从布局派生检索条目。
func ToContentList(doc *Document, source string) []Item {
	return layout.ToContentList((*layout.Document)(doc), source)
}

// ItemToText 按说明、正文、脚注的顺序组合检索文本。
func ItemToText(item Item) string { return layout.ItemToText(item) }

// JoinItemTexts 把多个元素文本按阅读顺序拼接，用换行分隔。
func JoinItemTexts(items []Item) string { return layout.JoinItemTexts(items) }

// ItemHeadingPath 把元素的章节路径拼接成字符串（"A > B" 形式）。
func ItemHeadingPath(item Item) string { return layout.ItemHeadingPath(item) }

type DocChunk = layout.DocChunk

// DocChunkMeta 只记录来源 ID 和位置，不复制原始块及其资源。
type DocChunkMeta = layout.DocChunkMeta

// HierarchicalChunks 按阅读顺序维护标题路径，合并连续列表项和表格说明。
func HierarchicalChunks(doc *Document) []DocChunk {
	return layout.HierarchicalChunks((*layout.Document)(doc))
}

const (
	// DefaultContentChunkMaxRunes 是普通检索分块的默认字符上限。
	DefaultContentChunkMaxRunes = layout.DefaultContentChunkMaxRunes
	// DefaultContentTableMaxRows 是单个表格分块允许包含的默认数据行数。
	DefaultContentTableMaxRows = layout.DefaultContentTableMaxRows
)

// ContentChunkOptions 控制 content_list 到知识库分块的兼容策略。
// 零值默认口径：900 rune、表格每段 100 个数据行、过滤
// 页眉/页脚/目录，图片和公式只使用已有的文字信息。
type ContentChunkOptions = layout.ContentChunkOptions

// ContentChunk 是 content_list 的知识库检索分块，字段与历史
// knowledgeChunkSpan 对齐，便于迁移时无损映射来源位置和阅读顺序。
type ContentChunk = layout.ContentChunk

// ChunkDocument 直接按表格行分块，不需要先导出再解析 Markdown。
func ChunkDocument(doc *Document, options ContentChunkOptions) []ContentChunk {
	return layout.ChunkDocument((*layout.Document)(doc), options)
}

// ChunkContentList 将已有的检索条目分块。
// 相邻且章节路径、标题层级、来源及 label 相同的文本先合并；普通内容再按
// rune 数切分，表格按数据行切分并在每段重复标题、表头和脚注。
func ChunkContentList(items []Item, options ContentChunkOptions) []ContentChunk {
	return layout.ChunkContentList(items, options)
}

const (
	// DefaultHybridMaxTokens 是 HybridChunks 未显式配置时的 token 上限。
	DefaultHybridMaxTokens = layout.DefaultHybridMaxTokens
)

// HybridChunkOptions 控制 token 感知分块。
type HybridChunkOptions = layout.HybridChunkOptions

// HybridChunks 先调用 HierarchicalChunks 生成文档语义块，再按用户
// tokenizer 切分超限块，最后尽量合并具有相同标题的相邻小块。
func HybridChunks(doc *Document, options HybridChunkOptions) []DocChunk {
	return layout.HybridChunks((*layout.Document)(doc), options)
}

// ContextualizeDocChunk 把标题路径与正文组合为 embedding 模型应消费的文本。
func ContextualizeDocChunk(chunk DocChunk) string { return layout.ContextualizeDocChunk(chunk) }
