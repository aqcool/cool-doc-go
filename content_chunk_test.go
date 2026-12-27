// 本文件验证 content_list 知识库分块策略，包括章节聚合、长度限制、
// 大表拆分、多模态分流、噪声过滤和来源定位信息保留。
package cooldoc

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// TestChunkContentListHeadingJump 验证标题层级跳跃时以持久化章节路径为准，
// 不会把相邻但路径不同的正文错误合并。
func TestChunkContentListHeadingJump(t *testing.T) {
	items := []Item{
		{Type: ItemTypeText, Text: "总览", TextLevel: 1, SectionPath: []string{"总览"}, OrderIndex: 1},
		{Type: ItemTypeText, Text: "三级标题", TextLevel: 3, SectionPath: []string{"总览", "三级标题"}, OrderIndex: 2},
		{Type: ItemTypeText, Text: "正文甲", SectionPath: []string{"总览", "三级标题"}, OrderIndex: 3},
		{Type: ItemTypeText, Text: "正文乙", SectionPath: []string{"总览", "三级标题"}, OrderIndex: 4},
		{Type: ItemTypeText, Text: "下一章", TextLevel: 1, SectionPath: []string{"下一章"}, OrderIndex: 5},
	}

	chunks := ChunkContentList(items, ContentChunkOptions{})
	if len(chunks) != 4 {
		t.Fatalf("chunks = %d, want 4: %+v", len(chunks), chunks)
	}
	if chunks[1].HeadingPath != "总览 > 三级标题" || chunks[1].Content != "三级标题" {
		t.Fatalf("jump heading chunk = %+v", chunks[1])
	}
	if chunks[2].Content != "正文甲\n正文乙" || chunks[2].HeadingPath != "总览 > 三级标题" {
		t.Fatalf("merged body chunk = %+v", chunks[2])
	}
}

// TestChunkContentListLongText 验证默认 900 rune 上限和自定义上限均生效。
func TestChunkContentListLongText(t *testing.T) {
	items := []Item{{Type: ItemTypeText, Text: strings.Repeat("甲", 1901), PageIdx: 2, OrderIndex: 7}}
	chunks := ChunkContentList(items, ContentChunkOptions{})
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(chunks))
	}
	for i, chunk := range chunks {
		if got := len([]rune(chunk.Content)); got > 900 {
			t.Fatalf("chunks[%d] runes = %d, want <= 900", i, got)
		}
		if chunk.PageIdx != 2 || chunk.OrderIndex != 7 || chunk.ChunkIndex != 0 {
			t.Fatalf("chunks[%d] metadata = %+v", i, chunk)
		}
	}

	custom := ChunkContentList(items, ContentChunkOptions{MaxRunes: 1000})
	if len(custom) != 2 || len([]rune(custom[0].Content)) != 1000 {
		t.Fatalf("custom chunks = %+v", custom)
	}
}

// TestChunkContentListLargeTable 验证超大 GFM 表格按数据行拆段并重复表头。
func TestChunkContentListLargeTable(t *testing.T) {
	rows := make([][]string, 0, 206)
	rows = append(rows, []string{"序号", "值"})
	for i := 1; i <= 205; i++ {
		rows = append(rows, []string{fmt.Sprint(i), fmt.Sprintf("值%d", i)})
	}
	items := []Item{{
		Type: ItemTypeTable, TableCaption: "统计表", TableBody: RenderMarkdownTable(rows),
		TableFootnote: "数据来源", SectionPath: []string{"报表"}, PageIdx: 3, OrderIndex: 9,
	}}

	chunks := ChunkContentList(items, ContentChunkOptions{})
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(chunks))
	}
	wantRows := []int{101, 101, 6}
	for i, chunk := range chunks {
		if got := len(ParseMarkdownTable(chunk.Content)); got != wantRows[i] {
			t.Fatalf("chunks[%d] rows = %d, want %d", i, got, wantRows[i])
		}
		if !strings.HasPrefix(chunk.Content, "统计表\n") || !strings.HasSuffix(chunk.Content, "\n数据来源") {
			t.Fatalf("chunks[%d] caption/footnote missing: %q", i, chunk.Content)
		}
		if chunk.HeadingPath != "报表" || chunk.PageIdx != 3 || chunk.OrderIndex != 9 {
			t.Fatalf("chunks[%d] metadata = %+v", i, chunk)
		}
	}
}

// TestChunkContentListMultimodalRouting 验证所有来源按相同规则分块。
func TestChunkContentListMultimodalRouting(t *testing.T) {
	items := []Item{
		{Type: ItemTypeImage, ImageCaption: "外部图片", Source: "external", OrderIndex: 1},
		{Type: ItemTypeTable, TableBody: "| A |\n|---|\n| 1 |", Source: "external", OrderIndex: 2},
		{Type: ItemTypeEquation, LaTeX: "x=1", Source: "external", OrderIndex: 3},
		{Type: ItemTypeImage, ImageCaption: "纯 Go 图片", Source: SourceGolight, OrderIndex: 4},
		{Type: ItemTypeEquation, LaTeX: "y=2", Source: SourceGolight, OrderIndex: 5},
	}

	all := ChunkContentList(items, ContentChunkOptions{})
	if len(all) != 5 {
		t.Fatalf("included chunks = %d, want 5: %+v", len(all), all)
	}
}

// TestChunkContentListNoiseAndBBox 验证噪声标签在文本聚合前不会丢失，且同页
// 相邻正文合并后保留首页、阅读顺序与边界框并集。
func TestChunkContentListNoiseAndBBox(t *testing.T) {
	items := []Item{
		{Type: ItemTypeText, Text: "重复页眉", Label: "page_header", PageIdx: 1, OrderIndex: 1},
		{Type: ItemTypeText, Text: "正文一", PageIdx: 2, OrderIndex: 2, BBox: &BBox{Left: 10, Top: 20, Right: 30, Bottom: 40}},
		{Type: ItemTypeText, Text: "正文二", PageIdx: 2, OrderIndex: 3, BBox: &BBox{Left: 5, Top: 15, Right: 50, Bottom: 60}},
		{Type: ItemTypeText, Text: "目录项", Label: "document_index", PageIdx: 2, OrderIndex: 4},
		{Type: ItemTypeText, Text: "重复页脚", Label: "page_footer", PageIdx: 2, OrderIndex: 5},
	}

	chunks := ChunkContentList(items, ContentChunkOptions{})
	if len(chunks) != 1 {
		t.Fatalf("chunks = %+v", chunks)
	}
	chunk := chunks[0]
	if chunk.Content != "正文一\n正文二" || chunk.PageIdx != 2 || chunk.OrderIndex != 2 {
		t.Fatalf("chunk = %+v", chunk)
	}
	if chunk.BBox == nil || *chunk.BBox != (BBox{Left: 5, Top: 15, Right: 50, Bottom: 60}) {
		t.Fatalf("bbox = %+v", chunk.BBox)
	}
}

func TestChunkContentListTextBoundaries(t *testing.T) {
	items := []Item{
		{Type: ItemTypeText, Text: "甲", BBox: &BBox{Right: 1}},
		{Type: ItemTypeText, Text: "乙", BBox: &BBox{Right: 2}},
		{Type: ItemTypeText, Text: "丙", OrderIndex: 2},
		{Type: ItemTypeText, Text: "丁", SectionPath: []string{"a", "b"}},
		{Type: ItemTypeText, Text: "戊", SectionPath: []string{"a\x00b"}},
	}
	chunks := ChunkContentList(items, ContentChunkOptions{MaxRunes: 3})
	if len(chunks) != 4 || chunks[0].Content != "甲\n乙" || chunks[1].Content != "丙" ||
		chunks[1].OrderIndex != 2 || chunks[2].Content != "丁" || chunks[3].Content != "戊" {
		t.Fatalf("unexpected groups: %+v", chunks)
	}
	chunks[0].BBox.Right = 9
	if items[0].BBox.Right != 1 || items[1].BBox.Right != 2 {
		t.Fatal("output changed the source bounding boxes")
	}
}

func TestChunkDocumentMatchesContentList(t *testing.T) {
	table := &Table{Rows: [][]string{{"物料", "编号", "编号", "值"}, {"螺丝", "001", "001", "12"}, {"", "001", "001", "12"}, {"甲|乙", "2", "2", "3"}, {"末行"}}, HeaderRows: 1, Merges: [][4]int{{1, 0, 2, 1}}}
	doc := &Document{Pages: []Page{{Name: "库存"}}, Blocks: []Block{
		{ID: "h", Type: BlockHeading, Text: "标题", Regions: []Region{{Page: 1}}},
		{ID: "t", Type: BlockTable, Table: table, Regions: []Region{{Page: 1, Box: &[4]float32{0, 0, 1, 1}}}},
		{ID: "c", Type: BlockCaption, TargetID: "t", Text: "说明"},
		{ID: "chart", Type: BlockChart, URI: "chart.png", Text: "销量", Table: table},
		{ID: "tail", Type: BlockText, Text: "正文"},
	}}
	for _, maxRows := range []int{1, 2, 4, 0} {
		opts := ContentChunkOptions{TableMaxRows: maxRows}
		want := ChunkContentList(ToContentList(doc, ""), opts)
		got := ChunkDocument(doc, opts)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("maxRows=%d\ngot=%+v\nwant=%+v", maxRows, got, want)
		}
	}
}

func TestChunkDocumentInlineTable(t *testing.T) {
	table := &Table{Rows: [][]string{{"指令", "说明"}, {"test <XMM0>", "换行<br>符"}, {"甲", "**加粗**"}, {"乙", "[链接](url)"}, {"-", "-"}}, HeaderRows: 1}
	doc := &Document{Blocks: []Block{{ID: "t", Type: BlockTable, Table: table}}}
	opts := ContentChunkOptions{TableMaxRows: 2}
	got := ChunkDocument(doc, opts)
	if want := ChunkContentList(ToContentList(doc, ""), opts); !reflect.DeepEqual(got, want) {
		t.Fatalf("特殊标记改变了分块结果: got=%+v want=%+v", got, want)
	}
}

func TestStoredTableChunksMatchMarkdownParser(t *testing.T) {
	for _, body := range []string{
		"| 甲 | 001 |\n| 甲 | 001 |\n|  | 0 |",
		"| a\\|b | 12 |\n| x | 3 |",
		"| a | **加粗** |\n| - | - |\n| z | x |",
		"| a | b |\n| 缺列 |\n| a | b | c |",
		"|     a | b |\n| c | z |",
	} {
		md := "| 名称 | 值 |\n| --- | --- |\n" + body
		rows := ParseMarkdownTable(md)
		if len(rows) < 3 {
			t.Fatalf("fixture: %q", md)
		}
		var want []string
		for _, row := range rows[1:] {
			want = append(want, RenderMarkdownTable([][]string{rows[0], row}))
		}
		if got := splitTableMarkdown(md, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("md=%q got=%q want=%q", md, got, want)
		}
	}
}
