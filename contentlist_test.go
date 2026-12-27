package cooldoc

import (
	"encoding/json"
	"strings"
	"testing"
)

// 构造带章节层级与各模态元素的示例文档。
func buildSampleLayout() *layoutBuilder {
	doc := newLayout("sample")
	doc.AddPage(1, 100, 100)
	doc.AddPage(2, 100, 100)
	h1 := doc.AddHeading(1, "1 引言", nil, nil)
	doc.AddText(LabelText, "引言正文", []sourcePosition{{
		PageNo: 1, BBox: &SourceBox{L: 1, T: 2, R: 3, B: 4}, CharSpan: [2]int64{0, 4},
	}}, &h1)
	doc.AddFormula("E=mc^2", nil, &h1)
	doc.AddCode("print(1)", "python", nil, &h1)
	h2 := doc.AddHeading(2, "1.1 背景", nil, &h1)
	doc.AddText(LabelText, "背景正文", nil, &h2)
	cells := []TableCell{
		{StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 0, EndColOffsetIdx: 1, Text: "列A", ColumnHeader: true},
		{StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 1, EndColOffsetIdx: 2, Text: "列B", ColumnHeader: true},
		{StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 0, EndColOffsetIdx: 1, Text: "a"},
		{StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 1, EndColOffsetIdx: 2, Text: "b|c"},
	}
	doc.AddTable(cells, 2, 2, []sourcePosition{{PageNo: 2}}, &h2)
	return doc
}

func TestToContentListBasics(t *testing.T) {
	doc := buildSampleLayout()
	items := ToContentList(doc.document(), SourceGolight)
	if len(items) != 7 {
		t.Fatalf("元素数应 7（2标题+2正文+公式+代码+表格），实际 %d: %+v", len(items), items)
	}
	// 顺序与类型（树先序：h1标题/引言正文/公式/代码/h2标题/背景正文/表格）
	expectTypes := []ItemType{ItemTypeText, ItemTypeText, ItemTypeEquation, ItemTypeText, ItemTypeText, ItemTypeText, ItemTypeTable}
	for i, et := range expectTypes {
		if items[i].Type != et {
			t.Errorf("items[%d].Type = %s, 期望 %s", i, items[i].Type, et)
		}
	}
	// 标题路径包含自身，正文沿用最近的标题路径。
	if strings.Join(items[0].SectionPath, ">") != "1 引言" {
		t.Errorf("一级标题 SectionPath 应含自身: %v", items[0].SectionPath)
	}
	if items[1].Text != "引言正文" || strings.Join(items[1].SectionPath, ">") != "1 引言" {
		t.Errorf("引言正文路径错误: %q / %v", items[1].Text, items[1].SectionPath)
	}
	if items[5].Text != "背景正文" || strings.Join(items[5].SectionPath, ">") != "1 引言>1.1 背景" {
		t.Errorf("背景正文路径错误: %q / %v", items[5].Text, items[5].SectionPath)
	}
	if strings.Join(items[4].SectionPath, ">") != "1 引言>1.1 背景" {
		t.Errorf("二级标题 SectionPath 应含自身与祖先: %v", items[4].SectionPath)
	}
	// 标题层级
	if items[0].TextLevel != 1 || items[4].TextLevel != 2 {
		t.Errorf("标题层级错误: %d %d", items[0].TextLevel, items[4].TextLevel)
	}
	// 公式
	if items[2].LaTeX != "E=mc^2" {
		t.Errorf("公式 LaTeX 错误: %q", items[2].LaTeX)
	}
	// prov → PageIdx 0-based + BBox
	if items[1].PageIdx != 0 || items[1].BBox == nil || items[1].BBox.Left != float64(float32(.01)) {
		t.Errorf("prov 映射错误: %+v", items[1])
	}
	if items[6].PageIdx != 1 {
		t.Errorf("表格 PageIdx 应为 page_no-1: %d", items[6].PageIdx)
	}
	// OrderIndex 连续、Source 填充
	for i, it := range items {
		if it.OrderIndex != int64(i) {
			t.Errorf("OrderIndex 断链: items[%d]=%d", i, it.OrderIndex)
		}
		if it.Source != SourceGolight {
			t.Errorf("Source 未填充: items[%d]=%q", i, it.Source)
		}
	}
	// 表格 Markdown：表头分隔行 + 管道转义
	if !strings.Contains(items[6].TableBody, "| 列A | 列B |") ||
		!strings.Contains(items[6].TableBody, "b\\|c") {
		t.Errorf("表格 Markdown 渲染错误:\n%s", items[6].TableBody)
	}
}

// 图表生成相邻的图片和表格条目，原文档仍保留一个图表块。
func TestToContentListChartDataAdjacent(t *testing.T) {
	doc := newLayout("chart-content-list")
	ref := doc.AddPicture(nil, []sourcePosition{{PageNo: 2}}, nil)
	doc.Pictures[ref.Idx].Meta = &PictureMeta{TabularChart: &TabularChartMetaField{
		Title: "季度销量",
		ChartData: &TableData{NumRows: 2, NumCols: 2, TableCells: []TableCell{
			{Text: "季度", RowSpan: 1, ColSpan: 1, StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 0, EndColOffsetIdx: 1, ColumnHeader: true},
			{Text: "销量", RowSpan: 1, ColSpan: 1, StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 1, EndColOffsetIdx: 2, ColumnHeader: true},
			{Text: "一季度", RowSpan: 1, ColSpan: 1, StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 0, EndColOffsetIdx: 1},
			{Text: "10", RowSpan: 1, ColSpan: 1, StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 1, EndColOffsetIdx: 2},
		}},
	}}

	items := ToContentList(doc.document(), SourceGolight)
	if len(items) != 2 || items[0].Type != ItemTypeImage || items[1].Type != ItemTypeTable {
		t.Fatalf("items = %+v, want adjacent image and table", items)
	}
	if items[0].ImageCaption != "季度销量" || items[0].PageIdx != 1 ||
		items[1].TableCaption != "季度销量" || !strings.Contains(items[1].TableBody, "一季度") {
		t.Fatalf("chart items = %+v, want title/provenance/chart data", items)
	}
	if items[0].OrderIndex != 0 || items[1].OrderIndex != 1 ||
		items[0].Source != SourceGolight || items[1].Source != SourceGolight {
		t.Fatalf("chart item ordering/source = %+v", items)
	}
	if len(doc.Tables) != 0 || len(doc.Pictures) != 1 {
		t.Fatalf("cooldoc collections changed: pictures=%d tables=%d", len(doc.Pictures), len(doc.Tables))
	}
	chunks := ChunkContentList(items, ContentChunkOptions{})
	if len(chunks) != 2 || chunks[0].Content != "季度销量" ||
		!strings.Contains(chunks[1].Content, "一季度") {
		t.Fatalf("chart searchable chunks = %+v", chunks)
	}
}

// 验证检索条目沿用布局的左上角归一化坐标。
func TestToContentListNormalizesBBoxOrigin(t *testing.T) {
	doc := newLayout("bbox")
	doc.AddPage(1, 160, 160)
	doc.AddText(LabelText, "正文", []sourcePosition{{
		PageNo: 1,
		BBox: &SourceBox{
			L: 10, T: 100, R: 80, B: 40, CoordOrigin: CoordOriginBottomLeft,
		},
	}}, nil)
	items := ToContentList(doc.document(), SourceGolight)
	if len(items) != 1 || items[0].BBox == nil ||
		*items[0].BBox != (BBox{Left: .0625, Top: .375, Right: .5, Bottom: .75}) {
		t.Fatalf("normalized bbox = %+v", items)
	}
}

// 细分标签供检索过滤使用，普通正文的 JSON 省略空标签。
func TestContentListLabelPassthrough(t *testing.T) {
	doc := newLayout("test")
	doc.AddText(LabelPageHeader, "h", nil, nil)
	doc.AddText(LabelPageFooter, "f", nil, nil)
	doc.AddText(LabelDocumentIndex, "idx", nil, nil)
	list := doc.AddListGroup("list", nil)
	doc.AddListItem(list, "item", false, "·", nil)
	doc.AddCode("code", "go", nil, nil)
	doc.AddCheckbox(true, "cb", nil, nil)
	doc.AddText(LabelCaption, "cap", nil, nil)
	doc.AddFormula("x=1", nil, nil)
	doc.AddText(LabelParagraph, "para", nil, nil)
	doc.AddText(LabelText, "plain", nil, nil)
	got := map[string]Item{}
	for _, it := range ToContentList(doc.document(), SourceGolight) {
		got[it.Text] = it
	}
	checks := []struct {
		text      string
		wantLabel string
		wantType  ItemType
	}{
		{"h", "page_header", ItemTypeText},
		{"f", "page_footer", ItemTypeText},
		{"idx", "document_index", ItemTypeText},
		{"item", "list_item", ItemTypeText},
		{"```go\ncode\n```", "code", ItemTypeText},
		{"[x] cb", "list_item", ItemTypeText},
		{"cap", "caption", ItemTypeText},
		{"x=1", "", ItemTypeEquation},
		{"para", "", ItemTypeText},
		{"plain", "", ItemTypeText},
	}
	for _, c := range checks {
		it, ok := got[c.text]
		if !ok {
			t.Fatalf("missing item %q in %+v", c.text, got)
		}
		if it.Label != c.wantLabel || it.Type != c.wantType {
			t.Fatalf("item %q = {type:%s label:%q}, want type=%s label=%q", c.text, it.Type, it.Label, c.wantType, c.wantLabel)
		}
	}
	// JSON 向后兼容：label 缺省不序列化
	b, err := json.Marshal(Item{Type: ItemTypeText, Text: "x"})
	if err != nil {
		t.Fatalf("marshal item: %v", err)
	}
	if strings.Contains(string(b), "label") {
		t.Fatalf("empty label should be omitted, got %s", b)
	}
}

func TestNamedPageResetsHeadingsAndLists(t *testing.T) {
	doc := &Document{
		Pages: []Page{{Name: "一月"}, {Name: "二月"}},
		Blocks: []Block{
			{ID: "h", Type: BlockHeading, Text: "销量", Regions: []Region{{Page: 1}}},
			{ID: "a", Type: BlockList, Text: "苹果", Regions: []Region{{Page: 1}}},
			{ID: "b", Type: BlockList, Text: "橙子", Regions: []Region{{Page: 2}}},
		},
	}
	items := ToContentList(doc, SourceGolight)
	if len(items) != 3 || ItemHeadingPath(items[1]) != "一月 > 销量" || ItemHeadingPath(items[2]) != "二月" {
		t.Fatalf("跨工作表的章节路径错误: %+v", items)
	}
	chunks := HierarchicalChunks(doc)
	if len(chunks) != 2 || strings.Join(chunks[0].Meta.Headings, "/") != "销量" || len(chunks[1].Meta.Headings) != 0 {
		t.Fatalf("跨工作表的列表或标题串联: %+v", chunks)
	}
}
