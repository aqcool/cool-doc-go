// chunker_test.go 验证 Document 的层级语义分块：标题路径按 level
// 更新、列表分组整体序列化、表格保持 Markdown 结构，以及来源引用与跨页坐标保留。
package layout

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// TestHierarchicalChunksHeadingLevelJump 验证标题跳级与嵌套树遍历均按官方
// level 更新上下文；标题本身不产出内容 chunk，也不触发长度切分。
func TestHierarchicalChunksHeadingLevelJump(t *testing.T) {
	doc := NewBuilder("层级文档")
	doc.AddPage(1, 200, 200)
	doc.AddPage(2, 200, 200)
	title := doc.AddTitle("使用手册", nil, nil)
	h1 := doc.AddHeading(1, "安装", nil, &title)
	section := doc.AddSectionGroup("跳级章节", &h1)
	h3 := doc.AddHeading(3, "Linux", nil, &section)
	linux := doc.AddText(LabelParagraph, "执行安装命令", []SourcePosition{
		testChunkProv(1, 10, 20, 110, 40),
		testChunkProv(2, 10, 30, 150, 55),
	}, &h3)
	h2 := doc.AddHeading(2, "升级", nil, nil)
	upgrade := doc.AddText(LabelText, "下载新版本", nil, &h2)

	chunks := HierarchicalChunks(doc.Document())
	if len(chunks) != 2 {
		t.Fatalf("chunk 数量 = %d, want 2: %+v", len(chunks), chunks)
	}
	if chunks[0].Text != "执行安装命令" ||
		!reflect.DeepEqual(chunks[0].Meta.Headings, []string{"使用手册", "安装", "Linux"}) {
		t.Fatalf("跳级标题上下文错误: %+v", chunks[0])
	}
	if !reflect.DeepEqual(chunks[0].Meta.BlockIDs, []string{linux.String()}) {
		t.Fatalf("首 chunk 引用 = %v, want %s", chunks[0].Meta.BlockIDs, linux.String())
	}
	if len(chunks[0].Meta.Regions) != 2 ||
		chunks[0].Meta.Regions[0].Page != 1 || chunks[0].Meta.Regions[1].Page != 2 ||
		chunks[0].Meta.Regions[1].Box == nil || chunks[0].Meta.Regions[1].Box[2] != .75 {
		t.Fatalf("跨页 provenance 未完整保留: %+v", chunks[0].Meta.Regions)
	}
	if chunks[1].Text != "下载新版本" ||
		!reflect.DeepEqual(chunks[1].Meta.Headings, []string{"使用手册", "安装", "升级"}) ||
		!reflect.DeepEqual(chunks[1].Meta.BlockIDs, []string{upgrade.String()}) {
		t.Fatalf("标题回退上下文错误: %+v", chunks[1])
	}
}

// TestHierarchicalChunksMergesListGroup 验证一个列表分组只生成一个 chunk，
// 嵌套列表保持 Markdown 层级，元数据引用所有被合并的列表项。
func TestHierarchicalChunksMergesListGroup(t *testing.T) {
	doc := NewBuilder("列表文档")
	doc.AddHeading(1, "步骤", nil, nil)
	list := doc.AddListGroup("步骤列表", nil)
	first := doc.AddListItem(list, "准备环境", false, "", []SourcePosition{testChunkProv(1, 1, 2, 20, 8)})
	second := doc.AddListItem(list, "启动服务", true, "2.", []SourcePosition{testChunkProv(2, 1, 2, 20, 8)})
	nested := doc.AddListGroup("子步骤", &first)
	child := doc.AddListItem(nested, "检查配置", false, "", []SourcePosition{testChunkProv(1, 3, 4, 25, 9)})

	chunks := HierarchicalChunks(doc.Document())
	if len(chunks) != 1 {
		t.Fatalf("列表应整体生成一个 chunk，实际 %d: %+v", len(chunks), chunks)
	}
	wantText := "- 准备环境\n  - 检查配置\n2. 启动服务"
	if chunks[0].Text != wantText {
		t.Fatalf("列表 Markdown = %q, want %q", chunks[0].Text, wantText)
	}
	wantRefs := []string{first.String(), child.String(), second.String()}
	if !reflect.DeepEqual(chunks[0].Meta.BlockIDs, wantRefs) {
		t.Fatalf("列表引用 = %v, want %v", chunks[0].Meta.BlockIDs, wantRefs)
	}
	if !reflect.DeepEqual(chunks[0].Meta.Headings, []string{"步骤"}) {
		t.Fatalf("列表标题上下文错误: %v", chunks[0].Meta.Headings)
	}
	if len(chunks[0].Meta.Regions) != 3 {
		t.Fatalf("列表 provenance 数量 = %d, want 3", len(chunks[0].Meta.Regions))
	}
}

// TestHierarchicalChunksSerializesTableMarkdown 验证表格单独成块并以 GFM
// Markdown 网格序列化，保留表格自身引用和来源坐标。
func TestHierarchicalChunksSerializesTableMarkdown(t *testing.T) {
	doc := NewBuilder("表格文档")
	doc.AddHeading(1, "参数", nil, nil)
	cells := []TableCell{
		{StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 0, EndColOffsetIdx: 1, Text: "名称", ColumnHeader: true},
		{StartRowOffsetIdx: 0, EndRowOffsetIdx: 1, StartColOffsetIdx: 1, EndColOffsetIdx: 2, Text: "值", ColumnHeader: true},
		{StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 0, EndColOffsetIdx: 1, Text: "模式"},
		{StartRowOffsetIdx: 1, EndRowOffsetIdx: 2, StartColOffsetIdx: 1, EndColOffsetIdx: 2, Text: "安全"},
	}
	table := doc.AddTable(cells, 2, 2, []SourcePosition{testChunkProv(3, 12, 30, 190, 90)}, nil)
	caption := doc.AddText(LabelCaption, "表 1：运行参数", []SourcePosition{testChunkProv(3, 12, 20, 190, 28)}, nil)
	doc.Tables[table.Idx].Captions = []NodeRef{caption}

	chunks := HierarchicalChunks(doc.Document())
	if len(chunks) != 1 {
		t.Fatalf("表格 chunk 数量 = %d, want 1: %+v", len(chunks), chunks)
	}
	want := "表 1：运行参数\n\n| 名称 | 值 |\n| --- | --- |\n| 模式 | 安全 |"
	if chunks[0].Text != want {
		t.Fatalf("表格 Markdown = %q, want %q", chunks[0].Text, want)
	}
	if !reflect.DeepEqual(chunks[0].Meta.BlockIDs, []string{caption.String(), table.String()}) ||
		len(chunks[0].Meta.Regions) != 2 ||
		chunks[0].Meta.Regions[1].Page != 3 {
		t.Fatalf("表格来源元数据错误: %+v", chunks[0].Meta)
	}
}

// TestHierarchicalChunksNilAndEmpty 验证空输入不会生成占位 chunk。
func TestHierarchicalChunksNilAndEmpty(t *testing.T) {
	if chunks := HierarchicalChunks(nil); len(chunks) != 0 {
		t.Fatalf("nil 文档返回 %d 个 chunk", len(chunks))
	}
	if chunks := HierarchicalChunks(NewBuilder("empty").Document()); len(chunks) != 0 {
		t.Fatalf("空文档返回 %d 个 chunk", len(chunks))
	}
}

// TestHybridChunksSplitsByContextualizedTokens 验证标题上下文也计入 token
// 预算，超长单元素被切分后仍保留来源引用。
func TestHybridChunksSplitsByContextualizedTokens(t *testing.T) {
	doc := NewBuilder("hybrid")
	heading := doc.AddHeading(1, "章", nil, nil)
	textRef := doc.AddText(LabelText, "甲乙丙丁戊己庚辛壬癸", nil, &heading)
	chunks := HybridChunks(doc.Document(), HybridChunkOptions{
		MaxTokens: 6,
		CountTokens: func(text string) int {
			return len([]rune(text))
		},
		DisablePeerMerge: true,
	})
	if len(chunks) < 2 {
		t.Fatalf("hybrid chunks=%+v, want split", chunks)
	}
	var rebuilt strings.Builder
	for index, chunk := range chunks {
		if tokens := len([]rune(ContextualizeDocChunk(chunk))); tokens > 6 {
			t.Fatalf("chunks[%d] tokens=%d text=%q headings=%v", index, tokens, chunk.Text, chunk.Meta.Headings)
		}
		if !reflect.DeepEqual(chunk.Meta.BlockIDs, []string{textRef.String()}) {
			t.Fatalf("chunks[%d] source=%+v", index, chunk.Meta)
		}
		rebuilt.WriteString(chunk.Text)
	}
	if rebuilt.String() != "甲乙丙丁戊己庚辛壬癸" {
		t.Fatalf("rebuilt=%q", rebuilt.String())
	}
}

// TestHybridChunksMergesPeersWithMatchingHeadings 验证同标题下的相邻小块
// 在 token 预算内合并，并同步合并块 ID 和来源位置。
func TestHybridChunksMergesPeersWithMatchingHeadings(t *testing.T) {
	doc := NewBuilder("hybrid peers")
	heading := doc.AddHeading(1, "H", nil, nil)
	first := doc.AddText(LabelText, "one", []SourcePosition{testChunkProv(1, 1, 2, 3, 4)}, &heading)
	second := doc.AddText(LabelText, "two", []SourcePosition{testChunkProv(2, 1, 2, 3, 4)}, &heading)
	chunks := HybridChunks(doc.Document(), HybridChunkOptions{
		MaxTokens: 12,
		CountTokens: func(text string) int {
			return len([]rune(text))
		},
	})
	if len(chunks) != 1 || chunks[0].Text != "one\n\ntwo" ||
		!reflect.DeepEqual(chunks[0].Meta.BlockIDs, []string{first.String(), second.String()}) ||
		len(chunks[0].Meta.Regions) != 2 {
		t.Fatalf("merged peers=%+v", chunks)
	}
}

// TestHybridChunksRepeatsTableHeader 验证超大表格按行切分时每段重复
// Markdown 表头，且不会超过用户提供的 token 上限。
func TestHybridChunksRepeatsTableHeader(t *testing.T) {
	doc := NewBuilder("hybrid table")
	var cells []TableCell
	rows := [][]string{{"名称", "值"}, {"A", "1111"}, {"B", "2222"}, {"C", "3333"}, {"D", "4444"}}
	for rowIndex, row := range rows {
		for colIndex, value := range row {
			cells = append(cells, TableCell{
				Text: value, RowSpan: 1, ColSpan: 1,
				StartRowOffsetIdx: int64(rowIndex), EndRowOffsetIdx: int64(rowIndex + 1),
				StartColOffsetIdx: int64(colIndex), EndColOffsetIdx: int64(colIndex + 1),
				ColumnHeader: rowIndex == 0,
			})
		}
	}
	doc.AddTable(cells, int64(len(rows)), 2, nil, nil)
	chunks := HybridChunks(doc.Document(), HybridChunkOptions{
		MaxTokens: 44,
		CountTokens: func(text string) int {
			return len([]rune(text))
		},
		DisablePeerMerge: true,
	})
	if len(chunks) < 2 {
		t.Fatalf("table chunks=%+v, want split", chunks)
	}
	header := "| 名称 | 值 |\n| --- | --- |"
	for index, chunk := range chunks {
		if !strings.HasPrefix(chunk.Text, header) || len([]rune(ContextualizeDocChunk(chunk))) > 44 {
			t.Fatalf("table chunks[%d]=%q", index, chunk.Text)
		}
	}
}

// testChunkProv 构造 chunk 测试使用的页面来源坐标。
func testChunkProv(page int64, l, t, r, b float64) SourcePosition {
	return SourcePosition{
		PageNo: page,
		BBox:   &SourceBox{L: l, T: t, R: r, B: b, CoordOrigin: CoordOriginTopLeft},
	}
}

func TestHybridLongUnicode(t *testing.T) {
	text := "开头。" + strings.Repeat("中🙂e", 3000) + "结尾！\n短句"
	doc := &Document{Blocks: []Block{{ID: "h", Type: BlockHeading, Text: "标题"}, {ID: "p", Type: BlockText, Text: text}}}
	opts := HybridChunkOptions{MaxTokens: 127, DisablePeerMerge: true}
	got := HybridChunks(doc, opts)
	opts.CountTokens = func(s string) int { return len([]rune(s)) }
	if !reflect.DeepEqual(got, HybridChunks(doc, opts)) {
		t.Fatal("默认字符计数与自定义计数器切分边界不一致")
	}
	var joined strings.Builder
	for _, part := range got {
		if opts.CountTokens(ContextualizeDocChunk(part)) > opts.MaxTokens {
			t.Fatal("分块超过预算")
		}
		joined.WriteString(part.Text)
	}
	if joined.String() != text {
		t.Fatal("分块改变原文")
	}
}

func TestHierarchicalChunksSeparateLists(t *testing.T) {
	doc := &Document{}
	for i := range 1000 {
		doc.Blocks = append(doc.Blocks, Block{ID: strconv.Itoa(i), Type: BlockList, Text: "甲"})
	}
	doc.Blocks = append(doc.Blocks,
		Block{Type: BlockHeading, Level: 1, Text: "下一节"},
		Block{ID: "a", Type: BlockList, Text: "乙"},
		Block{ID: "b", Type: BlockList, Text: "丙"},
		Block{Type: BlockText, Text: "正文"},
		Block{ID: "c", Type: BlockList, Text: "丁"},
	)
	got := HierarchicalChunks(doc)
	if len(got) != 4 || got[0].Text != strings.Repeat("- 甲\n", 999)+"- 甲" ||
		got[1].Text != "- 乙\n- 丙" || got[2].Text != "正文" || got[3].Text != "- 丁" {
		t.Fatal("列表文本或分组错误")
	}
	if len(got[0].Meta.BlockIDs) != 1000 || got[0].Meta.BlockIDs[999] != "999" ||
		!reflect.DeepEqual(got[1].Meta.BlockIDs, []string{"a", "b"}) ||
		!reflect.DeepEqual(got[1].Meta.Headings, []string{"下一节"}) {
		t.Fatal("列表来源或标题错误")
	}
}
