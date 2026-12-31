package cooldoc

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// xlsx 多 sheet 与大表拆分
// ──────────────────────────────────────────────────────────────────────────────

// mustBuildTestXLSX 构造多 sheet 的 xlsx 字节流。
func mustBuildTestXLSX(t *testing.T, sheets map[string][][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	first := true
	for name, rows := range sheets {
		if first {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				t.Fatalf("rename sheet: %v", err)
			}
			first = false
		} else if _, err := f.NewSheet(name); err != nil {
			t.Fatalf("new sheet: %v", err)
		}
		for r, row := range rows {
			for c, cell := range row {
				cellName, _ := excelize.CoordinatesToCellName(c+1, r+1)
				if err := f.SetCellValue(name, cellName, cell); err != nil {
					t.Fatalf("set cell: %v", err)
				}
			}
		}
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	return buf.Bytes()
}

// 没有缓存结果时保留公式文本和单元格位置。
func TestParseXLSXUncachedFormula(t *testing.T) {
	file := excelize.NewFile()
	defer func() { _ = file.Close() }()
	if err := file.SetCellValue("Sheet1", "A1", "合计"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("Sheet1", "B1", "SUM(A2:A3)"); err != nil {
		t.Fatal(err)
	}
	for cell, value := range map[string]int{"A2": 1, "A3": 2} {
		if err := file.SetCellValue("Sheet1", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	var buffer bytes.Buffer
	if err := file.Write(&buffer); err != nil {
		t.Fatal(err)
	}

	doc, err := ParseXLSX(buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Table.Rows[0][1] != "=SUM(A2:A3)" || doc.Blocks[0].Regions[0].Range != "A1:B3" {
		t.Fatalf("formula table: %+v", doc.Blocks)
	}
	checkDocument(t, "xlsx-formula", doc)
}

// ──────────────────────────────────────────────────────────────────────────────
// XLSX 和 CSV 的表格边界、合并区域与分隔符。
// ──────────────────────────────────────────────────────────────────────────────

// mustBuildMergedXLSX 构造带值 cell 与合并区域的单 sheet xlsx 字节流：
// values 键为 "A1" 形式坐标；merges 为 {"A1","C1"} 形式的合并区域对。
func mustBuildMergedXLSX(t *testing.T, sheet string, values map[string]string, merges [][2]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		t.Fatalf("rename sheet: %v", err)
	}
	for cell, text := range values {
		if err := f.SetCellValue(sheet, cell, text); err != nil {
			t.Fatalf("set cell %s: %v", cell, err)
		}
	}
	for _, m := range merges {
		if err := f.MergeCell(sheet, m[0], m[1]); err != nil {
			t.Fatalf("merge %v: %v", m, err)
		}
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	return buf.Bytes()
}

// TestParseXLSXMultiSheetOneTablePerRegion 验证各表格归属工作表及 Markdown 表头。
func TestParseXLSXMultiSheetOneTablePerRegion(t *testing.T) {
	data := mustBuildTestXLSX(t, map[string][][]string{
		"参数说明": {{"参数", "说明"}, {"timeout", "超时时间"}},
		"错误码":  {{"code", "含义"}, {"400", "参数错误"}},
	})
	doc, err := buildXLSX(data)
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	items := ToContentList(doc.document(), SourceGolight)
	var tables []Item
	for _, item := range items {
		if item.Type == ItemTypeTable {
			tables = append(tables, item)
		}
	}
	if len(tables) != 2 {
		t.Fatalf("expected 2 table items (one connected region per sheet), got %d: %+v", len(tables), items)
	}
	for _, tb := range tables {
		if !strings.Contains(tb.TableBody, "| --- |") {
			t.Fatalf("table body missing GFM separator: %q", tb.TableBody)
		}
	}
	// sheet 归属由分组树表达：table 的 parent 指向对应 sheet 分组
	groupName := func(ref *nodeRef) string {
		if ref == nil || ref.Kind != refGroups || ref.Idx < 0 || ref.Idx >= int64(len(doc.Groups)) {
			return ""
		}
		return doc.Groups[ref.Idx].Name
	}
	paths := map[string]bool{}
	for i := range doc.Tables {
		paths[groupName(doc.Tables[i].Parent)] = true
	}
	if !paths["参数说明"] || !paths["错误码"] {
		t.Fatalf("sheet groups missing from table parents: %+v", doc.Tables)
	}
	text := JoinItemTexts(items)
	if !strings.Contains(text, "超时时间") || !strings.Contains(text, "参数错误") {
		t.Fatalf("aggregated text missing sheet content: %q", text)
	}
}

// TestParseXLSXLargeSheetSingleTable 验证连续区域保留为一张表，行数切分留给分块阶段。
func TestParseXLSXLargeSheetSingleTable(t *testing.T) {
	rows := [][]string{{"参数", "说明"}}
	for i := 0; i < 250; i++ {
		rows = append(rows, []string{"key_" + itoa(i), "value"})
	}
	data := mustBuildTestXLSX(t, map[string][][]string{"大表": rows})

	doc, err := buildXLSX(data)
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Tables) != 1 {
		t.Fatalf("expected single table for one connected region, got %d", len(doc.Tables))
	}
	tb := &doc.Tables[0]
	if len(tb.Table.Rows) != 251 || len(tb.Table.Rows[0]) != 2 {
		t.Fatalf("unexpected table dims: %dx%d", len(tb.Table.Rows), len(tb.Table.Rows[0]))
	}
	// prov 为 0-based 单元格索引坐标包络：{l:0,t:0,r:2,b:251}
	if p := tb.Prov[0].BBox; p.L != 0 || p.T != 0 || p.R != 2 || p.B != 251 {
		t.Fatalf("unexpected prov bbox: %+v", p)
	}
	if txt := tb.Table.Rows[0][0]; txt != "参数" {
		t.Fatalf("header cell wrong: %q", txt)
	}
}

// TestParseXLSXDisconnectedRegionsTwoTables 验证由空行或空列隔开的表格分别保留坐标。
func TestParseXLSXDisconnectedRegionsTwoTables(t *testing.T) {
	// 块 1 占 A1:B2；空行 3 与空列 C 隔断；块 2 占 D4:E5
	data := mustBuildMergedXLSX(t, "分块", map[string]string{
		"A1": "a", "B1": "b",
		"A2": "c", "B2": "d",
		"D4": "e", "E4": "f",
		"D5": "g", "E5": "h",
	}, nil)
	doc, err := buildXLSX(data)
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Tables) != 2 {
		t.Fatalf("expected 2 tables for disconnected regions, got %d", len(doc.Tables))
	}
	// 产出顺序按锚点行列序：块 1 在前
	t1, t2 := &doc.Tables[0], &doc.Tables[1]
	if len(t1.Table.Rows) != 2 || len(t1.Table.Rows[0]) != 2 {
		t.Fatalf("table1 dims: %dx%d", len(t1.Table.Rows), len(t1.Table.Rows[0]))
	}
	if txt := t1.Table.Rows[0][0]; txt != "a" {
		t.Fatalf("table1 anchor cell: %q", txt)
	}
	if p := t1.Prov[0].BBox; p.L != 0 || p.T != 0 || p.R != 2 || p.B != 2 {
		t.Fatalf("table1 prov bbox: %+v", p)
	}
	if txt := t2.Table.Rows[0][0]; txt != "e" {
		t.Fatalf("table2 anchor cell: %q", txt)
	}
	// D4 为 0-based (3,3)：prov bbox = {l:3,t:3,r:5,b:5}
	if p := t2.Prov[0].BBox; p.L != 3 || p.T != 3 || p.R != 5 || p.B != 5 {
		t.Fatalf("table2 prov bbox: %+v", p)
	}
}

func TestParseXLSXMergedCellSpans(t *testing.T) {
	data := mustBuildMergedXLSX(t, "合并", map[string]string{"A1": "h1", "B1": "h2", "A2": "x", "B2": "大格", "A3": "y"}, [][2]string{{"B2", "C3"}})
	doc, err := ParseXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Regions[0].Range != "A1:C3" {
		t.Fatalf("blocks=%+v", doc.Blocks)
	}
	table := doc.Blocks[0].Table
	if len(table.Merges) != 1 || table.Merges[0] != ([4]int{1, 1, 2, 2}) || !reflect.DeepEqual(table.Rows, [][]string{{"h1", "h2", ""}, {"x", "大格", ""}, {"y", "", ""}}) {
		t.Fatalf("table=%+v", table)
	}
	checkDocument(t, "xlsx-merge", doc)
}

func TestXLSXMarkdownPreservesRepeatedValuesAndMergedArea(t *testing.T) {
	data := mustBuildMergedXLSX(t, "库存", map[string]string{
		"A1": "分类", "B1": "数量", "C1": "数量",
		"A2": "设备", "B2": "120", "C2": "120",
		"B3": "120", "C3": "120",
		"B4": "120", "C4": "120",
		"A5": "设备", "B5": "合计",
	}, [][2]string{{"A2", "A4"}, {"B5", "D6"}})
	doc, err := ParseXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	// D 列和第 6 行只有合并占位，仍须保留。
	want := `| 分类 | 数量 | 数量 |  |
| --- | --- | --- | --- |
| 设备 | 120 | 120 |  |
|  | 120 | 120 |  |
|  | 120 | 120 |  |
| 设备 | 合计 |  |  |
|  |  |  |  |`
	if got := doc.ToMarkdown(); !strings.HasSuffix(strings.TrimSpace(got), want) {
		t.Errorf("Markdown 表格不符：\n%s", got)
	}
	if items := ToContentList(doc, SourceGolight); len(items) != 1 || items[0].TableBody != want {
		t.Errorf("content_list 表格不符：%+v", items)
	}
	chunks := HierarchicalChunks(doc)
	if len(chunks) != 1 {
		t.Fatalf("期望 1 个表格分块，得到 %d 个", len(chunks))
	}
	if chunks[0].Text != want {
		t.Errorf("chunk 表格不符：\n%s", chunks[0].Text)
	}
}

// TestParseXLSXLeadingTitleSplit 验证首行"跨全列合并的单一标题"拆出为 TEXT
// 元素（挂 sheet 分组下，prov 为单元格索引坐标），表格锚点行下移、原第二行
// 成为表内首行表头。
func TestParseXLSXLeadingTitleSplit(t *testing.T) {
	data := mustBuildMergedXLSX(t, "带标题", map[string]string{
		"A1": "设备清单",
		"A2": "名称", "B2": "数量", "C2": "状态",
		"A3": "网关", "B3": "3", "C3": "ok",
	}, [][2]string{{"A1", "C1"}})
	doc, err := buildXLSX(data)
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	// 标题拆出为 TEXT 挂 sheet 分组下
	if len(doc.Texts) != 1 || doc.Texts[0].Text != "设备清单" || doc.Texts[0].Label != LabelText {
		t.Fatalf("title text wrong: %+v", doc.Texts)
	}
	// TEXT prov = {l:0,t:0,r:3,b:1}
	if tp := doc.Texts[0].Prov[0].BBox; tp.L != 0 || tp.T != 0 || tp.R != 3 || tp.B != 1 {
		t.Fatalf("title prov bbox: %+v", tp)
	}
	// TEXT 与表格同挂一个 sheet 分组
	if doc.Texts[0].Parent == nil || doc.Tables[0].Parent == nil ||
		doc.Texts[0].Parent.Kind != refGroups || doc.Tables[0].Parent.Kind != refGroups ||
		doc.Texts[0].Parent.Idx != doc.Tables[0].Parent.Idx {
		t.Fatalf("title/table parent wrong: %+v %+v", doc.Texts[0].Parent, doc.Tables[0].Parent)
	}
	// 表格锚点下移：2 行 3 列，表内首行为原第二行表头
	if len(doc.Tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(doc.Tables))
	}
	tb := &doc.Tables[0]
	if len(tb.Table.Rows) != 2 || len(tb.Table.Rows[0]) != 3 {
		t.Fatalf("table dims: %dx%d", len(tb.Table.Rows), len(tb.Table.Rows[0]))
	}
	if txt := tb.Table.Rows[0][0]; txt != "名称" {
		t.Fatalf("table header cell: %q", txt)
	}
	if txt := tb.Table.Rows[1][0]; txt != "网关" {
		t.Fatalf("table data cell: %q", txt)
	}
	if tb.Table.HeaderRows != 1 {
		t.Fatal("missing header")
	}
	// 表 prov = {l:0,t:1,r:3,b:3}
	if p := tb.Prov[0].BBox; p.L != 0 || p.T != 1 || p.R != 3 || p.B != 3 {
		t.Fatalf("table prov bbox: %+v", p)
	}
}

// TestParseXLSXHiddenSheetUsesInvisibleLayer 验证隐藏 sheet 仍保留页面、
// 分组与内容，但统一标记为 invisible 层，避免丢失不可见数据。
func TestParseXLSXHiddenSheetUsesInvisibleLayer(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetSheetName("Sheet1", "可见"); err != nil {
		t.Fatalf("rename sheet: %v", err)
	}
	if _, err := f.NewSheet("隐藏"); err != nil {
		t.Fatalf("new sheet: %v", err)
	}
	if err := f.SetCellValue("可见", "A1", "public"); err != nil {
		t.Fatalf("set cell: %v", err)
	}
	if err := f.SetCellValue("隐藏", "A1", "hidden"); err != nil {
		t.Fatalf("set cell: %v", err)
	}
	if err := f.SetSheetVisible("隐藏", false); err != nil {
		t.Fatalf("hide sheet: %v", err)
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	doc, err := buildXLSX(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Groups) != 2 || doc.Groups[0].Name != "可见" || doc.Groups[1].Name != "隐藏" {
		t.Fatalf("groups wrong: %+v", doc.Groups)
	}
	if doc.Groups[0].ContentLayer != LayerBody || doc.Groups[1].ContentLayer != LayerInvisible {
		t.Fatalf("sheet layers wrong: visible=%s hidden=%s", doc.Groups[0].ContentLayer, doc.Groups[1].ContentLayer)
	}
	if len(doc.Tables) != 2 {
		t.Fatalf("expected 2 tables, got %d", len(doc.Tables))
	}
	if txt := doc.Tables[0].Table.Rows[0][0]; txt != "public" {
		t.Fatalf("visible sheet cell: %q", txt)
	}
	if txt := doc.Tables[1].Table.Rows[0][0]; txt != "hidden" || doc.Tables[1].ContentLayer != LayerInvisible {
		t.Fatalf("hidden sheet table wrong: text=%q layer=%s", txt, doc.Tables[1].ContentLayer)
	}
	if len(doc.Pages) < 2 || doc.Meta == nil || doc.Meta.PageCount != 2 {
		t.Fatalf("hidden sheet page missing: pages=%+v meta=%+v", doc.Pages, doc.Meta)
	}
	parsed := doc.document()
	raw, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ParseDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []*Document{parsed, restored} {
		for _, text := range []string{d.ToMarkdown(), d.ToHTML(), d.Text()} {
			if !strings.Contains(text, "public") || strings.Contains(text, "hidden") || strings.Contains(text, "隐藏") {
				t.Errorf("unexpected visible content: %s", text)
			}
		}
		chunks := ChunkDocument(d, ContentChunkOptions{})
		if len(chunks) != 1 || !strings.Contains(chunks[0].Content, "public") {
			t.Errorf("unexpected chunks: %+v", chunks)
		}
		if md := d.ToMarkdownWithOptions(ExportOptions{Layers: []ContentLayer{LayerInvisible}}); !strings.Contains(md, "hidden") {
			t.Errorf("explicit hidden export lost data: %s", md)
		}
	}
}

// TestParseXLSXPicturesCommentsAndCoordinateOrder 验证工作表内图片和批注均保留：
// 图片带资产信息和单元格坐标，批注进入 notes 层并关联表格；
// sheet 子节点最终按对象左上角坐标稳定排序，不受元素提取先后影响。
func TestParseXLSXPicturesCommentsAndCoordinateOrder(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetCellValue("Sheet1", "D4", "数据"); err != nil {
		t.Fatalf("set cell: %v", err)
	}
	if err := f.AddPictureFromBytes("Sheet1", "A1", &excelize.Picture{
		Extension: ".png",
		File:      minimalPNG,
		Format:    &excelize.GraphicOptions{AltText: "设备图"},
	}); err != nil {
		t.Fatalf("add picture: %v", err)
	}
	if err := f.AddComment("Sheet1", excelize.Comment{Cell: "D4", Author: "审核人", Text: "需要确认"}); err != nil {
		t.Fatalf("add comment: %v", err)
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	checkImageLimit(t, "image.xlsx", buf.Bytes())
	doc, err := buildXLSX(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Pictures) != 1 || doc.Pictures[0].Image == nil {
		t.Fatalf("picture missing: %+v", doc.Pictures)
	}
	picture := &doc.Pictures[0]
	if picture.Image.Mimetype != "image/png" || picture.Image.Size == nil ||
		picture.Image.Size.Width != 1 || picture.Image.Size.Height != 1 ||
		!strings.HasPrefix(picture.Image.URI, "data:image/png;base64,") {
		t.Fatalf("picture asset wrong: %+v", picture.Image)
	}
	if len(picture.Prov) != 1 || picture.Prov[0].BBox.L != 0 || picture.Prov[0].BBox.T != 0 {
		t.Fatalf("picture coordinate wrong: %+v", picture.Prov)
	}
	if len(picture.Captions) != 1 || doc.Texts[picture.Captions[0].Idx].Text != "设备图" {
		t.Fatalf("picture caption wrong: %+v", picture.Captions)
	}

	var note *textNode
	for i := range doc.Texts {
		if doc.Texts[i].ContentLayer == LayerNotes {
			note = &doc.Texts[i]
			break
		}
	}
	if note == nil || note.Text != "需要确认" || len(note.Prov) != 1 ||
		note.Prov[0].BBox.L != 3 || note.Prov[0].BBox.T != 3 {
		t.Fatalf("comment note wrong: %+v", note)
	}
	if len(doc.Tables) != 1 || len(doc.Tables[0].Comments) != 1 || &doc.Texts[doc.Tables[0].Comments[0].Idx] != note {
		t.Fatalf("comment reference missing: %+v", doc.Tables)
	}

	if len(doc.Groups) != 1 || len(doc.Groups[0].Children) < 3 {
		t.Fatalf("sheet children missing: %+v", doc.Groups)
	}
	children := doc.Groups[0].Children
	if children[0].Kind != refPictures || children[1].Kind != refTables || children[2].Kind != refTexts {
		t.Fatalf("coordinate order wrong: %+v", children)
	}
}

// TestParseXLSXEmbeddedChartUsesPictureMeta 验证普通工作表的嵌入图表
// 经 DrawingML 锚点解析后产出 pictureNode，且使用实际图表类型分类。
func TestParseXLSXEmbeddedChartUsesPictureMeta(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	for cell, value := range map[string]any{"A1": "月份", "B1": "销量", "A2": "1月", "B2": 10} {
		if err := f.SetCellValue("Sheet1", cell, value); err != nil {
			t.Fatalf("set cell %s: %v", cell, err)
		}
	}
	if err := f.AddChart("Sheet1", "D4", &excelize.Chart{
		Type: excelize.Line,
		Series: []excelize.ChartSeries{{
			Name:       "Sheet1!$B$1",
			Categories: "Sheet1!$A$2:$A$2",
			Values:     "Sheet1!$B$2:$B$2",
		}},
	}); err != nil {
		t.Fatalf("add chart: %v", err)
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	doc, err := buildXLSX(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Pictures) != 1 || doc.Pictures[0].Meta == nil || doc.Pictures[0].Meta.Classification == nil {
		t.Fatalf("embedded chart missing: %+v", doc.Pictures)
	}
	if got := doc.Pictures[0].Meta.Classification.Predictions[0].ClassName; got != "line_chart" {
		t.Fatalf("chart class = %q", got)
	}
	if len(doc.Pictures[0].Prov) != 1 || doc.Pictures[0].Prov[0].BBox.L != 3 || doc.Pictures[0].Prov[0].BBox.T != 3 {
		t.Fatalf("chart anchor wrong: %+v", doc.Pictures[0].Prov)
	}
	if doc.Pictures[0].Image == nil || doc.Pictures[0].Meta.TabularChart == nil {
		t.Fatalf("chart preview/data missing: %+v", doc.Pictures[0])
	}
	assertChartTable(t, doc.Pictures[0].Meta.TabularChart.ChartData, [][]string{
		{"类别", "销量"}, {"1月", "10"},
	})
	if len(doc.Groups) != 1 || len(doc.Groups[0].Children) != 2 ||
		doc.Groups[0].Children[0].Kind != refTables || doc.Groups[0].Children[1].Kind != refPictures {
		t.Fatalf("chart coordinate order wrong: %+v", doc.Groups)
	}
	checkLayoutRoundTrip(t, "xlsx-chart-formula", doc)
}

// TestParseXLSXChartSheetBasicPicture 验证图表工作表不被 GetRows 失败路径
// 静默丢弃，至少产出一个可定位、可后续注入 chart data 的 pictureNode。
func TestParseXLSXChartSheetBasicPicture(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.AddChartSheet("销量图", &excelize.Chart{
		Type:  excelize.Bar,
		Title: excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: "销量图"}}},
	}); err != nil {
		t.Fatalf("add chart sheet: %v", err)
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	doc, err := buildXLSX(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(doc.Groups) != 2 || doc.Groups[1].Name != "销量图" || doc.Groups[1].Label != GroupLabelSheet {
		t.Fatalf("chart sheet group missing: %+v", doc.Groups)
	}
	if len(doc.Pictures) != 1 || doc.Pictures[0].Parent == nil || doc.Pictures[0].Parent.Idx != 1 {
		t.Fatalf("chart sheet picture missing: %+v", doc.Pictures)
	}
	meta := doc.Pictures[0].Meta
	if meta == nil || meta.Classification == nil || len(meta.Classification.Predictions) != 1 ||
		meta.Classification.Predictions[0].ClassName != "bar_chart" {
		t.Fatalf("chart classification missing: %+v", meta)
	}
	if meta.TabularChart == nil || meta.TabularChart.Title != "销量图" || meta.TabularChart.ChartData == nil {
		t.Fatalf("chart data integration point missing: %+v", meta)
	}
	if len(doc.Pages) < 2 {
		t.Fatalf("chart sheet page missing: %+v", doc.Pages)
	}
}

// TestParseXLSXPreservesPivotTableSemantics 验证数据透视表的名称、源区域、
// 行列字段、值聚合与筛选项通过官方 tableNode 与 meta 保留。
func TestParseXLSXPreservesPivotTableSemantics(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	rows := [][]any{
		{"区域", "产品", "年份", "销售额"},
		{"华东", "网关", "2025", 10},
		{"华东", "传感器", "2025", 20},
		{"华南", "网关", "2024", 30},
		{"华南", "传感器", "2025", 40},
	}
	for rowIndex, row := range rows {
		for colIndex, value := range row {
			cell, _ := excelize.CoordinatesToCellName(colIndex+1, rowIndex+1)
			if err := f.SetCellValue("Sheet1", cell, value); err != nil {
				t.Fatalf("set %s: %v", cell, err)
			}
		}
	}
	if err := f.AddPivotTable(&excelize.PivotTableOptions{
		DataRange: "Sheet1!A1:D5", PivotTableRange: "Sheet1!F3:K10", Name: "销售汇总",
		Rows:    []excelize.PivotTableField{{Data: "区域"}},
		Columns: []excelize.PivotTableField{{Data: "产品"}},
		Data:    []excelize.PivotTableField{{Data: "销售额", Name: "销售总额", Subtotal: "Sum"}},
		Filter:  []excelize.PivotTableField{{Data: "年份", SelectedItems: []string{"2025"}}},
	}); err != nil {
		t.Fatalf("add pivot table: %v", err)
	}
	var buffer bytes.Buffer
	if _, err := f.WriteTo(&buffer); err != nil {
		t.Fatalf("write pivot xlsx: %v", err)
	}

	doc, err := buildXLSX(buffer.Bytes())
	if err != nil {
		t.Fatalf("parse pivot xlsx: %v", err)
	}
	var pivotTable *tableNode
	for index := range doc.Tables {
		if doc.Tables[index].Pivot != nil {
			pivotTable = &doc.Tables[index]
			break
		}
	}
	if pivotTable == nil || len(pivotTable.Captions) != 1 {
		t.Fatalf("pivot table semantics missing: %+v", doc.Tables)
	}
	metadata := pivotTable.Pivot
	if metadata.Name != "销售汇总" || metadata.DataRange != "Sheet1!A1:D5" ||
		len(metadata.Rows) != 1 || metadata.Rows[0].Data != "区域" ||
		len(metadata.Columns) != 1 || metadata.Columns[0].Data != "产品" ||
		len(metadata.Data) != 1 || metadata.Data[0].Subtotal != "Sum" ||
		len(metadata.Filters) != 1 || len(metadata.Filters[0].SelectedItems) != 1 || metadata.Filters[0].SelectedItems[0] != "2025" {
		t.Fatalf("pivot metadata=%+v", metadata)
	}
	caption := doc.Texts[pivotTable.Captions[0].Idx].Text
	if !strings.Contains(caption, "数据透视表：销售汇总") || !strings.Contains(caption, "销售总额（Sum）") || !strings.Contains(caption, "2025") {
		t.Fatalf("pivot caption=%q", caption)
	}
	checkLayoutRoundTrip(t, "xlsx-pivot-table", doc)
}

// TestParseCSVDelimiterSniffing 验证优先选择字段数稳定且列数最多的分隔符。
func TestParseCSVDelimiterSniffing(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"逗号", "名称,数量\n网关,3\n\"摄像头,红外\",2\n"},
		{"分号", "名称;数量\n网关;3\n摄像头;2\n"},
		{"制表符", "名称\t数量\n网关\t3\n摄像头\t2\n"},
	}
	for _, tc := range cases {
		doc, err := ParseCSV([]byte(tc.body))
		if err != nil {
			t.Fatalf("%s: parse csv: %v", tc.name, err)
		}
		if len(doc.Blocks) != 1 {
			t.Fatalf("%s: expected 1 table, got %d", tc.name, len(doc.Blocks))
		}
		tb := &doc.Blocks[0]
		if len(tb.Table.Rows) != 3 || len(tb.Table.Rows[0]) != 2 {
			t.Fatalf("%s: table dims: %dx%d", tc.name, len(tb.Table.Rows), len(tb.Table.Rows[0]))
		}
		if txt := tb.Table.Rows[1][1]; txt != "3" {
			t.Fatalf("%s: cell (1,1) = %q", tc.name, txt)
		}
		if tb.Table.HeaderRows != 1 || len(tb.Table.Merges) != 0 {
			t.Fatalf("unexpected table: %+v", tb.Table)
		}
		// csv 不生成 prov
		if len(tb.Regions) != 0 {
			t.Fatalf("%s: csv should not have prov", tc.name)
		}
	}
	// 引号内的逗号不分列：逗号方言第 3 行首格为完整字段
	doc, err := ParseCSV([]byte(cases[0].body))
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if txt := doc.Blocks[0].Table.Rows[2][0]; txt != "摄像头,红外" {
		t.Fatalf("quoted cell = %q", txt)
	}
}

// TestParseCSVQuotedNewlineAndStableWidth 验证引号内换行作为单个字段保存，
// 短行按最大列宽补空单元格，保证官方表格网格坐标稳定。
func TestParseCSVQuotedNewlineAndStableWidth(t *testing.T) {
	doc, err := ParseCSV([]byte("\xef\xbb\xbf名称,说明,备注\n网关,\"第一行\n第二行\",正常\n传感器,在线\n"))
	if err != nil {
		t.Fatalf("ParseCSV: %v", err)
	}
	if len(doc.Blocks) != 1 {
		t.Fatalf("tables = %d", len(doc.Blocks))
	}
	rows := doc.Blocks[0].Table.Rows
	if len(rows) != 3 || len(rows[2]) != 3 || rows[1][1] != "第一行\n第二行" || rows[2][2] != "" || rows[0][0] != "名称" {
		t.Fatalf("CSV rows=%q", rows)
	}
}

// TestParseCSVEmptyAndFallback 验证空输入和单列数据。
func TestParseCSVEmptyAndFallback(t *testing.T) {
	doc, err := ParseCSV(nil)
	if err != nil {
		t.Fatalf("empty csv: %v", err)
	}
	if len(doc.Blocks) != 0 {
		t.Fatalf("empty csv should produce empty document: %+v", doc)
	}

	// 单列：所有候选分隔符都解析为单列，回退逗号
	doc, err = ParseCSV([]byte("单列\n内容\n"))
	if err != nil {
		t.Fatalf("single column csv: %v", err)
	}
	if len(doc.Blocks) != 1 {
		t.Fatalf("expected 1 table, got %d", len(doc.Blocks))
	}
	if tb := &doc.Blocks[0]; len(tb.Table.Rows) != 2 || len(tb.Table.Rows[0]) != 1 {
		t.Fatalf("single column dims: %dx%d", len(tb.Table.Rows), len(tb.Table.Rows[0]))
	}
}

// TestParseCSVLargeRowsSingleTable 验证 csv 大表不再按行数拆分（旧"100 行
// 拆段并重复表头"断言随复刻规则移除，分段语义下沉至知识库切片层）：
// 250 行数据产出单个 251 行网格 table。
func TestParseCSVLargeRowsSingleTable(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("参数,说明\n")
	for i := 0; i < 250; i++ {
		sb.WriteString("key_" + itoa(i) + ",value\n")
	}
	doc, err := ParseCSV([]byte(sb.String()))
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(doc.Blocks) != 1 {
		t.Fatalf("expected single table, got %d", len(doc.Blocks))
	}
	if tb := &doc.Blocks[0]; len(tb.Table.Rows) != 251 || len(tb.Table.Rows[0]) != 2 {
		t.Fatalf("table dims: %dx%d", len(tb.Table.Rows), len(tb.Table.Rows[0]))
	}
}

// itoa 轻量 int 转字符串。
func itoa(i int) string {
	return strconv.Itoa(i)
}

func TestXLSXSharedAndCachedFormula(t *testing.T) {
	data := mustBuildTestXLSX(t, map[string][][]string{"Sheet1": {{"x"}}})
	data = appendZipEntries(t, data, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
 <sheetData>
  <row r="1"><c r="A1"><v>7</v></c><c r="B1"><f t="shared" ref="B1:B2" si="0">A1*2</f><v>14</v></c><c r="C1"><f>IF(A1&gt;1,3,0)</f></c></row>
  <row r="2"><c r="A2"><v>7</v></c><c r="B2"><f t="shared" si="0"/></c><c r="C2"><f>1+1</f><v>2</v></c></row>
 </sheetData></worksheet>`})
	doc, err := ParseXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"7", "14", "=IF(A1>1,3,0)"}, {"7", "=A2*2", "2"}}
	if len(doc.Blocks) != 1 || !reflect.DeepEqual(doc.Blocks[0].Table.Rows, want) {
		t.Fatalf("公式或缓存值错误: %+v", doc.Blocks[0].Table)
	}
}

func TestXLSXCellBudget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  []byte
		cells int64
	}{
		{"sparse", mustBuildMergedXLSX(t, "L", map[string]string{"A1": "1", "B1": "1", "C1": "1", "A2": "2", "A3": "3"}, nil), 9},
		{"separate", mustBuildMergedXLSX(t, "间隔", map[string]string{"A1": "1", "Z20": "2"}, nil), 2},
		{"merge", mustBuildMergedXLSX(t, "合并", map[string]string{"A1": "1"}, [][2]string{{"A1", "C3"}}), 9},
		{"denseMerge", mustBuildMergedXLSX(t, "合并", map[string]string{"A1": "1", "C1": "3"}, [][2]string{{"A1", "B1"}}), 3},
		{"workbook", mustBuildTestXLSX(t, map[string][][]string{"甲": {{"1", "1"}}, "乙": {{"2", "2"}}}), 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parse := func(limit int64) (*Document, error) {
				return ParseByExtWithOptions("data.xlsx", tc.data, ParseOptions{MaxXLSXCells: limit})
			}
			if doc, err := parse(tc.cells - 1); err == nil || doc != nil || !strings.Contains(err.Error(), "MaxXLSXCells") {
				t.Fatalf("上限未生效: %v", err)
			}
			got, err := parse(tc.cells)
			if err != nil {
				t.Fatal(err)
			}
			want, err := ParseXLSX(tc.data)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("按边界解析结果不一致: %v", err)
			}
		})
	}
}

func TestXLSXRejectsHugeMergeBeforeExpansion(t *testing.T) {
	base := mustBuildTestXLSX(t, map[string][][]string{"Sheet1": {{"x"}}})
	data := appendZipEntries(t, base, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData/><mergeCells count="1"><mergeCell ref="A1:ZZ10000"/></mergeCells></worksheet>`})
	if _, err := ParseXLSX(data); err == nil || !strings.Contains(err.Error(), "MaxXLSXCells") {
		t.Fatalf("期待合并范围超限，得到 %v", err)
	}
}

func TestXLSXFarColumns(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	format := "00000"
	style, err := f.NewStyle(&excelize.Style{CustomNumFmt: &format})
	if err != nil {
		t.Fatal(err)
	}
	for axis, v := range map[string]any{"AMJ1": "重复", "AMK1": "重复", "AMJ2": 7, "AMK2": true, "AMK4": "尾行"} {
		if err := f.SetCellValue("Sheet1", axis, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SetCellStyle("Sheet1", "AMJ2", "AMJ2", style); err != nil {
		t.Fatal(err)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	doc, err := ParseByExtWithOptions("sheet.xlsx", data, ParseOptions{MaxXLSXCells: 5})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"重复", "重复"}, {"00007", "TRUE"}}
	if len(doc.Blocks) != 2 || !reflect.DeepEqual(doc.Blocks[0].Table.Rows, want) ||
		!reflect.DeepEqual(doc.Blocks[1].Table.Rows, [][]string{{"尾行"}}) {
		t.Fatalf("远列格式或空行位置错误: %s", doc.ToMarkdown())
	}
	if _, err := ParseByExtWithOptions("sheet.xlsx", data, ParseOptions{MaxXLSXCells: 4}); err == nil || !strings.Contains(err.Error(), "MaxXLSXCells") {
		t.Fatalf("期待远列超限，得到 %v", err)
	}
}

func TestXLSXFarFormulas(t *testing.T) {
	base := mustBuildTestXLSX(t, map[string][][]string{"Sheet1": {{"x"}}})
	for _, r := range []int{1, 100} {
		start := strconv.Itoa(r)
		next := strconv.Itoa(r + 1)
		xml := strings.NewReplacer("{a}", start, "{b}", next).Replace(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
		<row r="{a}"><c r="AMJ{a}"><v>7</v></c><c r="AMK{a}"><f t="shared" ref="AMK{a}:AMK{b}" si="0">AMJ{a}*2</f><v>15</v></c></row>
		<row r="{b}"><c r="AMJ{b}"><v>7</v></c><c r="AMK{b}"><f t="shared" si="0"/></c></row>
		</sheetData></worksheet>`)
		doc, err := ParseXLSX(appendZipEntries(t, base, map[string]string{"xl/worksheets/sheet1.xml": xml}))
		if err != nil {
			t.Fatal(err)
		}
		want := [][]string{{"7", "15"}, {"7", "=AMJ" + next + "*2"}}
		if len(doc.Blocks) != 1 || !reflect.DeepEqual(doc.Blocks[0].Table.Rows, want) {
			t.Fatalf("远列共享公式或缓存丢失: %s", doc.ToMarkdown())
		}
	}
}

func TestXLSXOverlappingMerges(t *testing.T) {
	base := mustBuildTestXLSX(t, map[string][][]string{"Sheet1": {{"x"}}})
	xml := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
	<row r="1"><c r="A1"><v>7</v></c><c r="B1"><v>7</v></c><c r="C1"><v>9</v></c></row>
	</sheetData><mergeCells count="2"><mergeCell ref="A1:B1"/><mergeCell ref="B1:C1"/></mergeCells></worksheet>`
	doc, err := ParseXLSX(appendZipEntries(t, base, map[string]string{"xl/worksheets/sheet1.xml": xml}))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 || !reflect.DeepEqual(doc.Blocks[0].Table.Merges, [][4]int{{0, 0, 1, 3}}) ||
		!reflect.DeepEqual(doc.Blocks[0].Table.Rows, [][]string{{"7", "", ""}}) {
		t.Fatalf("重叠合并区域错误: %s", doc.ToMarkdown())
	}
}
