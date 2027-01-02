package cooldoc

import (
	"archive/zip"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/aqcool/cool-doc-go/internal/testutil"
)

// 输入在计时前生成，便于单独比较解析、导出与分块的分配量。
func benchmarkWorkbook(b *testing.B, kind string) []byte {
	b.Helper()
	f := excelize.NewFile()
	defer f.Close()
	stream, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		b.Fatal(err)
	}
	height, width := 10000, 10
	column := "A"
	switch kind {
	case "FarColumn2000":
		height, width, column = 2000, 1, "AMJ"
	case "Sparse1000x1000":
		height, width = 1000, 1000
	}
	for i := 1; i <= height; i++ {
		if kind == "Sparse1000x1000" && i > 1 {
			width = 1
		}
		row := make([]any, width)
		for j := range row {
			row[j] = fmt.Sprintf("item%06d", i*10+j+1)
		}
		if kind == "Merged10000x10" && i == 5000 {
			row[5] = nil
		}
		if err := stream.SetRow(fmt.Sprintf("%s%d", column, i), row); err != nil {
			b.Fatal(err)
		}
	}
	if kind == "Merged10000x10" {
		if err := stream.MergeCell("E5000", "F5000"); err != nil {
			b.Fatal(err)
		}
	}
	if err := stream.Flush(); err != nil {
		b.Fatal(err)
	}
	data, err := f.WriteToBuffer()
	if err != nil {
		b.Fatal(err)
	}
	return data.Bytes()
}

func BenchmarkXLSX(b *testing.B) {
	for _, tc := range []struct {
		name           string
		height, merges int
	}{
		{"Dense10000x10", 10000, 0},
		{"Sparse1000x1000", 1000, 0},
		{"Merged10000x10", 10000, 1},
		{"FarColumn2000", 2000, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := benchmarkWorkbook(b, tc.name)
			b.ReportAllocs()
			for b.Loop() {
				doc, err := ParseXLSX(data)
				if err != nil {
					b.Fatal(err)
				}
				if len(doc.Blocks) != 1 || len(doc.Blocks[0].Table.Rows) != tc.height || len(doc.Blocks[0].Table.Merges) != tc.merges {
					b.Fatal("表格行数或合并数不符")
				}
			}
		})
	}
}

func BenchmarkHybridLongText(b *testing.B) {
	for _, size := range []int{25000, 50000, 100000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			doc, err := ParseText([]byte(strings.Repeat("abcde", size/5)))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if len(HybridChunks(doc, HybridChunkOptions{})) != (size+511)/512 {
					b.Fatal("分块数不符")
				}
			}
		})
	}
}

func BenchmarkTableChunks(b *testing.B) {
	rows := make([][]string, 10000)
	for i := range rows {
		rows[i] = make([]string, 10)
		for j := range rows[i] {
			rows[i][j] = fmt.Sprintf("item%06d", (i+1)*10+j+1)
		}
	}
	doc := &Document{Blocks: []Block{{ID: "t", Type: BlockTable, Table: &Table{Rows: rows, HeaderRows: 1}}}}
	b.Run("ContentList", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(ChunkContentList(ToContentList(doc, ""), ContentChunkOptions{})) != 100 {
				b.Fatal("分块数不符")
			}
		}
	})
	b.Run("Document", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(ChunkDocument(doc, ContentChunkOptions{})) != 100 {
				b.Fatal("分块数不符")
			}
		}
	})
}

func BenchmarkListChunks(b *testing.B) {
	for _, size := range []int{1000, 2000, 4000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			doc := &Document{Blocks: make([]Block, size)}
			for i := range doc.Blocks {
				doc.Blocks[i] = Block{ID: fmt.Sprint(i), Type: BlockList, Text: "item001234"}
			}
			b.ReportAllocs()
			for b.Loop() {
				chunks := HierarchicalChunks(doc)
				if len(chunks) != 1 || len(chunks[0].Meta.BlockIDs) != size {
					b.Fatal("列表项数量不符")
				}
			}
		})
	}
}

// 用同一份真实母版和版式生成多页演示文稿，避免图表渲染影响计时。
func benchmarkSlides(b *testing.B, count int) []byte {
	b.Helper()
	z, err := zip.OpenReader("examples/pptx/real-3dpie.pptx")
	if err != nil {
		b.Fatal(err)
	}
	defer z.Close()
	const officeRelNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	parts := map[string]string{}
	for _, name := range []string{"ppt/slideLayouts/slideLayout7.xml", "ppt/slideLayouts/_rels/slideLayout7.xml.rels", "ppt/slideMasters/slideMaster1.xml"} {
		data, err := fs.ReadFile(&z.Reader, name)
		if err != nil {
			b.Fatal(name)
		}
		parts[name] = string(data)
	}
	var ids, rels strings.Builder
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, 255+i, i)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/slide" Target="slides/slide%d.xml"/>`, i, officeRelNS, i)
		name := fmt.Sprintf("slide%d.xml", i)
		parts["ppt/slides/"+name] = `<p:sld ` + testutil.PPTXNamespaces + `><p:cSld><p:spTree><p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Title</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`
		parts["ppt/slides/_rels/"+name+".rels"] = `<Relationships><Relationship Id="rId1" Type="` + officeRelNS + `/slideLayout" Target="../slideLayouts/slideLayout7.xml"/></Relationships>`
	}
	parts["ppt/presentation.xml"] = `<p:presentation ` + testutil.PPTXNamespaces + `><p:sldIdLst>` + ids.String() + `</p:sldIdLst></p:presentation>`
	parts["ppt/_rels/presentation.xml.rels"] = "<Relationships>" + rels.String() + "</Relationships>"
	return testutil.Zip(b, parts)
}

func BenchmarkParsers(b *testing.B) {
	b.Run("CHM", func(b *testing.B) {
		data, err := os.ReadFile("examples/chm/sample.chm")
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			doc, err := ParseCHM(data)
			if err != nil || len(doc.Blocks) == 0 {
				b.Fatalf("CHM 解析失败: %v", err)
			}
		}
	})
	for _, n := range []int{1000, 2000, 4000} {
		b.Run(fmt.Sprintf("HTML%d", n), func(b *testing.B) {
			data := []byte("<p>" + strings.Repeat("<span>item000001</span>", n) + "</p>")
			b.ReportAllocs()
			for b.Loop() {
				doc, err := ParseHTML(data)
				if err != nil || len(doc.Blocks) != 1 || len(doc.Blocks[0].Text) != 11*n-1 {
					b.Fatalf("HTML 文本不符: %v", err)
				}
			}
		})
	}
	b.Run("PPTX100", func(b *testing.B) {
		data := benchmarkSlides(b, 100)
		b.ReportAllocs()
		for b.Loop() {
			doc, err := ParsePPTX(data)
			if err != nil || len(doc.Pages) != 100 || len(doc.Blocks) != 100 {
				b.Fatalf("PPTX 页数或内容不符: %v", err)
			}
		}
	})
	b.Run("DOCX4000", func(b *testing.B) {
		body := strings.Repeat("<w:p><w:r><w:t>普通文本</w:t></w:r></w:p>", 4000)
		data := testutil.Zip(b, map[string]string{"word/document.xml": testutil.DocxXML(body)})
		b.ReportAllocs()
		for b.Loop() {
			doc, err := ParseDocx(data)
			if err != nil || len(doc.Blocks) != 4000 {
				b.Fatalf("DOCX 段落数不符: %v", err)
			}
		}
	})
}

// 计时包含原始分辨率渲染和图片内嵌，PNG 大小按 Base64 编码前的总字节数统计。
func BenchmarkCAD(b *testing.B) {
	for _, tc := range []struct {
		name                 string
		width, height, pages int
	}{
		{"lw_example2018.dwg", 16384, 6575, 1},
		{"frame_two.dxf", 4096, 2896, 2},
		{"sample_2018.dxf", 4096, 13168, 1},
		{"line_2000.dwg", 4096, 4096, 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := readCADFixture(b, tc.name)
			b.ReportAllocs()
			var doc *Document
			for b.Loop() {
				var err error
				doc, err = ParseCAD(data)
				if err != nil {
					b.Fatal(err)
				}
			}
			if len(doc.Pages) != tc.pages {
				b.Fatal("图框数量不符")
			}
			for _, page := range doc.Pages {
				if page.Width != float64(tc.width) || page.Height != float64(tc.height) {
					b.Fatal("图纸分辨率变化")
				}
			}
			images, size := 0, 0
			for _, block := range doc.Blocks {
				if block.Type != BlockImage {
					continue
				}
				raw, ok := strings.CutPrefix(block.URI, "data:image/png;base64,")
				if !ok || raw == "" {
					b.Fatal("缺少 PNG")
				}
				size += len(strings.TrimRight(raw, "=")) * 3 / 4
				images++
			}
			if images != tc.pages {
				b.Fatal("缺少图纸预览")
			}
			b.ReportMetric(float64(size), "PNG-B/op")
		})
	}
}
