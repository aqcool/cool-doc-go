package cooldoc

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

func TestBinaryOfficeAliases(t *testing.T) {
	for ext, aliases := range map[string][]string{"doc": {"DOT"}, "xls": {"xlt", "XLA"}, "ppt": {"PPS", "pot"}} {
		data, err := os.ReadFile("examples/" + ext + "/sample." + ext)
		if err != nil {
			t.Fatal(err)
		}
		for _, alias := range aliases {
			doc, err := ParseByExt("sample."+alias, data)
			if err != nil || len(doc.Blocks) == 0 || documentMIMEForExt("."+alias) != documentMIMEForExt("."+ext) {
				t.Fatalf("%s: %v", alias, err)
			}
			if ext == "doc" && (len(doc.Blocks) < 9 || doc.Blocks[8].Level != 9) {
				t.Fatal("lost Word outline depth")
			}
		}
	}
}

func TestBinaryXLSTable(t *testing.T) {
	data, err := os.ReadFile("examples/xls/merged.xls")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParseXLS(data)
	if err != nil {
		t.Fatal(err)
	}
	checkDocument(t, "merged.xls", doc)
	if len(doc.Pages) != 3 || doc.Pages[1].Name != "空表" || len(doc.Blocks) != 2 || doc.Blocks[1].Regions[0].Page != 3 {
		t.Fatalf("sheet order: %+v", doc)
	}
	b := doc.Blocks[0]
	want := [][]string{{"物料", "编号", "编号", "数量"}, {"螺丝", "001", "001", "12"}, {"", "001", "001", "12"}, {"合计", "", "", "24"}}
	if b.Type != BlockTable || b.Regions[0] != (Region{Page: 1, Range: "B3:E6"}) || !reflect.DeepEqual(b.Table.Rows, want) || !reflect.DeepEqual(b.Table.Merges, [][4]int{{1, 0, 2, 1}, {3, 0, 1, 3}}) {
		t.Fatalf("unexpected table: %+v", b.Table)
	}
	html := doc.ToHTML()
	if !strings.Contains(html, "rowspan=\"2\"") || !strings.Contains(html, "colspan=\"3\"") || strings.Count(html, "001") != 4 {
		t.Fatalf("HTML: %s", html)
	}
	chunks := HierarchicalChunks(doc)
	if len(chunks) == 0 || strings.Count(chunks[0].Text, "| 001 | 001 | 12 |") != 2 {
		t.Fatalf("chunks: %+v", chunks)
	}
}

func TestOfficeMergeBounds(t *testing.T) {
	src := core.Block{Kind: core.KindTable, Table: &core.Table{
		Rows:   [][]string{{"A", "A", "A"}, {"A", "B", "B"}},
		Merges: []core.Merge{{Row: 0, Col: 1, RowSpan: 2, ColSpan: 2}},
	}}
	b, _, err := officeBlock(&src)
	if err != nil || !reflect.DeepEqual(b.Table.Rows, [][]string{{"A", "A", ""}, {"A", "", ""}}) {
		t.Fatalf("merge: %+v, %v", b.Table, err)
	}
	src.Table.Rows[1] = []string{"A"}
	if _, _, err := officeBlock(&src); err == nil {
		t.Fatal("out-of-bounds merge accepted")
	}
}

func TestBinaryPPTSlides(t *testing.T) {
	data, err := os.ReadFile("examples/ppt/sample.ppt")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParsePPT(data)
	if err != nil {
		t.Fatal(err)
	}
	checkDocument(t, "sample.ppt", doc)
	if len(doc.Pages) != 3 || doc.Pages[0] != (Page{Name: "库存报告", Width: 720, Height: 540}) || doc.Pages[1].Name != "" || doc.Pages[2].Name != "复核" {
		t.Fatalf("slides: %+v", doc.Pages)
	}
	var images []Block
	for _, b := range doc.Blocks {
		if b.Type == BlockImage {
			images = append(images, b)
		}
	}
	if len(images) != 2 || images[0].Regions[0].Page != 1 || images[1].Regions[0].Page != 3 || !strings.HasPrefix(images[0].URI, "data:image/png;base64,") || images[0].URI != images[1].URI {
		t.Fatal("missing image on slide 1 or 3")
	}
	if box := images[0].Regions[0].Box; box == nil || box[0] != 0.5 || box[1] != 0.4 || box[2] <= box[0] || box[3] <= box[1] || box[2] > 1 || box[3] > 1 {
		t.Fatalf("image bounds: %v", box)
	}
	notes := doc.ToMarkdownWithOptions(ExportOptions{Layers: []ContentLayer{LayerNotes}})
	if !strings.Contains(notes, "讲者备注 3") || strings.Contains(doc.ToMarkdown(), "讲者备注") || countBlocks(doc, BlockList) != 3 {
		t.Fatalf("speaker notes or list: %q", notes)
	}
}

func TestBinaryOfficePasswordOption(t *testing.T) {
	data, err := os.ReadFile("testdata/legacy/encrypted.doc")
	if err != nil {
		t.Fatal(err)
	}
	opts := ParseOptions{OfficePassword: "invalid-test-password"}
	doc, err := ParseByExtWithOptions("encrypted.doc", data, opts)
	if doc != nil || !errors.Is(err, core.ErrWrongPassword) || strings.Contains(err.Error(), opts.OfficePassword) {
		t.Fatalf("unexpected result for wrong password: %v", err)
	}
}

func TestLibreOfficeTables(t *testing.T) {
	for _, tc := range []struct {
		file   string
		ranges []string
		merges [][][4]int
	}{
		{"detail.doc", nil, [][][4]int{{{1, 0, 2, 1}, {3, 0, 1, 2}}}},
		{"table.ppt", nil, [][][4]int{{{1, 0, 2, 1}, {3, 0, 1, 2}}}},
		{"formats.xls", []string{"B2:G8", "B11:E11", "G13:H15", "B17:B17", "B1:B1"}, [][][4]int{
			{{5, 0, 2, 2}, {5, 2, 2, 2}}, {{0, 1, 1, 3}}, {{0, 0, 3, 2}}, nil, nil,
		}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/legacy/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := ParseByExt(tc.file, data)
			if err != nil {
				t.Fatal(err)
			}
			checkDocument(t, tc.file, doc)
			var tables []Block
			var notes []string
			for _, b := range doc.Blocks {
				switch b.Type {
				case BlockTable:
					tables = append(tables, b)
				case BlockNote:
					notes = append(notes, b.Text)
				}
			}
			if len(tables) != len(tc.merges) {
				t.Fatalf("tables = %d", len(tables))
			}
			for i, b := range tables {
				if !reflect.DeepEqual(b.Table.Merges, tc.merges[i]) {
					t.Errorf("table %d merges = %v", i, b.Table.Merges)
				}
				if tc.ranges != nil && b.Regions[0].Range != tc.ranges[i] {
					t.Errorf("table %d range = %s", i, b.Regions[0].Range)
				}
			}
			switch tc.file {
			case "table.ppt":
				if !reflect.DeepEqual(notes, []string{"备注：金额已复核", "1"}) {
					t.Errorf("notes = %q", notes)
				}
				if strings.Count(doc.ToMarkdown(), "001") != 4 {
					t.Error("lost repeated values")
				}
			case "formats.xls":
				if strings.Contains(doc.ToMarkdown(), "## 隐藏\n") || strings.Contains(doc.Text(), "隐藏内容") {
					t.Error("hidden XLS sheet exported")
				}
				if !reflect.DeepEqual(tables[2].Table.Rows, [][]string{{"单独合并", ""}, {"", ""}, {"", ""}}) {
					t.Errorf("trailing covered cells = %v", tables[2].Table.Rows)
				}
				if strings.Count(doc.ToMarkdown(), "000007") != 2 {
					t.Error("lost number format or repeated values")
				}
			case "detail.doc":
				if doc.Blocks[0].Type != BlockHeading || countBlocks(doc, BlockList) != 2 || doc.Blocks[len(doc.Blocks)-1].Text != "下文\n第二行" {
					t.Error("lost heading, list or trailing paragraph")
				}
			}
		})
	}
}
