package layout

type OfficeCommentAuthor struct {
	ID         string
	Name       string
	Initials   string
	UserID     string
	ProviderID string
}

// OfficeCommentMention 保存 threaded comment 内一次 @ 提及的人员与字符范围。
type OfficeCommentMention struct {
	PersonID  string `json:"person_id"`
	MentionID string `json:"mention_id"`
	Start     int64  `json:"start"`
	Length    int64  `json:"length"`
}

// OfficeCommentData 是三种 Office 后端共享的批注元数据中间表示。
type OfficeCommentData struct {
	ID         string
	ParentID   string
	Author     OfficeCommentAuthor
	Created    string
	Status     string
	Resolved   *bool
	Cell       string
	Mentions   []OfficeCommentMention
	AssignedTo []string
	StartDate  string
	DueDate    string
	Completion string
	Title      string
}

// WordRevision 保存 Word 修订的审计信息；Kind 使用 insert/delete，Text
// 是修订范围内可见字符，正文 Text 仍表达“接受全部修订”后的当前视图。
type WordRevision struct {
	Kind   string `json:"kind"`             // Kind 是插入或删除。
	ID     string `json:"id,omitempty"`     // ID 是 Word 修订编号。
	Author string `json:"author,omitempty"` // Author 是修订作者。
	Date   string `json:"date,omitempty"`   // Date 是 OOXML 原始时间。
	Text   string `json:"text"`             // Text 是修订范围文本。
}

// PivotFieldMeta 保存数据透视表一个行、列、值或筛选字段。
type PivotFieldMeta struct {
	Data          string   `json:"data"`                     // Data 是源数据字段名。
	Name          string   `json:"name,omitempty"`           // Name 是透视表中的自定义显示名。
	Subtotal      string   `json:"subtotal,omitempty"`       // Subtotal 是值字段的聚合方式。
	SelectedItems []string `json:"selected_items,omitempty"` // SelectedItems 是当前保留的筛选成员。
	ShowValuesAs  int      `json:"show_values_as,omitempty"` // ShowValuesAs 是 excelize 定义的值展示计算类型。
	BaseField     string   `json:"base_field,omitempty"`     // BaseField 是比较或累计计算的基准字段。
	BaseItem      string   `json:"base_item,omitempty"`      // BaseItem 是比较计算的基准项。
}

// PivotTableMeta 保存数据透视表的数据源、布局和字段语义。
type PivotTableMeta struct {
	Name         string           `json:"name"`                // Name 是数据透视表名称。
	DataRange    string           `json:"data_range"`          // DataRange 是源数据区域或命名区域。
	PivotRange   string           `json:"pivot_range"`         // PivotRange 是结果在工作表中的范围。
	Rows         []PivotFieldMeta `json:"rows,omitempty"`      // Rows 是行字段。
	Columns      []PivotFieldMeta `json:"columns,omitempty"`   // Columns 是列字段。
	Data         []PivotFieldMeta `json:"data,omitempty"`      // Data 是聚合值字段。
	Filters      []PivotFieldMeta `json:"filters,omitempty"`   // Filters 是页筛选字段。
	Style        string           `json:"style,omitempty"`     // Style 是内置数据透视表样式名。
	RowTotals    bool             `json:"row_grand_totals"`    // RowTotals 表示是否显示行总计。
	ColumnTotals bool             `json:"column_grand_totals"` // ColumnTotals 表示是否显示列总计。
}
