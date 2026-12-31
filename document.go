package cooldoc

// Document 是各解析器共用的文档布局，Blocks 按阅读顺序排列。
type Document struct {
	// 仅用于本地渲染，JSON 无格式层、代码语言和列表符号字段。
	hints *renderHints
	// Pages 按原文顺序保留空白页。没有固定分页的文档可省略。
	Pages  []Page  `json:"pages,omitempty" desc:"页面列表"`
	Blocks []Block `json:"blocks" desc:"按阅读顺序排列的布局块"`
}

// Page 表示一页原文、一张幻灯片或一张工作表。页码为数组下标加一。
type Page struct {
	Name     string  `json:"name,omitempty" desc:"页面或工作表名称"`
	Hidden   bool    `json:"hidden,omitempty" desc:"隐藏工作表"`
	Width    float64 `json:"width,omitempty" desc:"页面宽度"`
	Height   float64 `json:"height,omitempty" desc:"页面高度"`
	Rotation int     `json:"rotation,omitempty" desc:"页面旋转角度（度）"`
}

// Region 表示布局块在原文中的位置。只知道页码时可省略 Box 和 Range。
type Region struct {
	Page int `json:"page" desc:"页码，从1开始"`
	// Box 以校正后页面的左上角为原点，按左、上、右、下排列，坐标归一化到 [0, 1]。
	Box *[4]float32 `json:"box,omitempty" desc:"归一化边界框"`
	// Range 使用工作表的 A1 地址，例如 A3:F28。
	Range string `json:"range,omitempty" desc:"单元格范围"`
}

// BlockType 表示原文中的布局块类型。
type BlockType string

const (
	BlockTitle      BlockType = "title"       // 文档标题
	BlockHeading    BlockType = "heading"     // 章节标题
	BlockText       BlockType = "text"        // 正文
	BlockList       BlockType = "list"        // 列表项
	BlockTable      BlockType = "table"       // 表格
	BlockImage      BlockType = "image"       // 图片
	BlockChart      BlockType = "chart"       // 统计图表
	BlockCaption    BlockType = "caption"     // 图表说明
	BlockFormula    BlockType = "formula"     // 数学公式
	BlockCode       BlockType = "code"        // 代码
	BlockHeader     BlockType = "header"      // 页眉
	BlockFooter     BlockType = "footer"      // 页脚
	BlockFootnote   BlockType = "footnote"    // 脚注
	BlockPageNumber BlockType = "page_number" // 页码
	BlockNote       BlockType = "note"        // 备注
	BlockSeal       BlockType = "seal"        // 印章
)

// Block 是文档中的一个布局块，同一文档内的 ID 唯一。
type Block struct {
	ID   string    `json:"id" desc:"布局块ID"`
	Type BlockType `json:"type" desc:"布局块类型"`
	// Text 可包含行内 Markdown，独立公式使用 LaTeX。
	Text  string `json:"text,omitempty" desc:"文本内容"`
	Level int    `json:"level,omitempty" desc:"标题或列表层级"`
	URI   string `json:"uri,omitempty" desc:"图片或其他资源地址"`
	Table *Table `json:"table,omitempty" desc:"表格数据"`
	// Regions 可覆盖多页。没有可靠页码时省略。
	Regions []Region `json:"regions,omitempty" desc:"原文位置"`
	// Confidence 为 nil 表示解析器没有提供置信度，0 是有效值。
	Confidence *float32 `json:"confidence,omitempty" desc:"识别置信度"`
	TargetID   string   `json:"target_id,omitempty" desc:"说明或脚注对应的布局块ID"`
	// ContinuedFrom 仅在解析器明确给出续段或续表关系时填写。
	ContinuedFrom string `json:"continued_from,omitempty" desc:"续接的上一布局块ID"`
}

// Table 使用 Rows 保存单元格，无法用行列表示的复杂表格改用 HTML。
type Table struct {
	// Rows 保留单元格显示文本、前导零和重复值。合并区域只在左上角存值。
	Rows       [][]string `json:"rows,omitempty" desc:"单元格内容"`
	HeaderRows int        `json:"header_rows,omitempty" desc:"表头行数"`
	// Merges 每项依次为起始行、起始列、跨行数、跨列数。行列下标从 0 开始。
	Merges [][4]int `json:"merges,omitempty" desc:"合并单元格范围"`
	HTML   string   `json:"html,omitempty" desc:"复杂表格HTML"`
}
