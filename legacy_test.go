// 本文件使用公开样本验证旧版文档和电子书的解析入口及失败边界。
package cooldoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLegacyFormats 验证各格式均提供可检索文本、统一来源和内容列表。
func TestLegacyFormats(t *testing.T) {
	cases := []struct {
		ext, want, mime string
	}{
		{"doc", "Heading 1", "application/msword"},
		{"ppt", "库存报告", "application/vnd.ms-powerpoint"},
		{"xls", "Maryland", "application/vnd.ms-excel"},
		{"epub", "Hello", "application/epub+zip"},
		{"chm", "NSIS Users Manual", "application/vnd.ms-htmlhelp"},
	}
	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			name := "sample." + tc.ext
			if got := documentMIMEForExt(filepath.Ext(name)); got != tc.mime {
				t.Fatalf("mime = %q, want %q", got, tc.mime)
			}
			data, err := os.ReadFile(filepath.Join("examples", tc.ext, name))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := ParseByExt(name, data)
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Blocks) == 0 {
				t.Fatal("missing layout blocks")
			}
			if !strings.Contains(doc.Text(), tc.want) {
				t.Fatalf("missing %q in document text", tc.want)
			}
			if len(ToContentList(doc, SourceGolight)) == 0 {
				t.Fatal("empty content_list")
			}
		})
	}
}

// TestLegacyXLSFormatting 验证内置百分比样式和日期格式进入可读单元格值。
func TestLegacyXLSFormatting(t *testing.T) {
	cases := []struct {
		name string
		want []string
	}{
		{"sample.xls", []string{"5%", "6%", "4%"}},
		{"DateFormats.xls", []string{"2007-08-10"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("examples/xls", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := ParseXLS(data)
			if err != nil {
				t.Fatal(err)
			}
			markdown := doc.ToMarkdown()
			for _, want := range tc.want {
				if !strings.Contains(markdown, want) {
					t.Errorf("formatted XLS output missing %q", want)
				}
			}
			if tc.name == "DateFormats.xls" && strings.Contains(markdown, "39304") {
				t.Fatal("date serial leaked instead of a readable date")
			}
		})
	}
}

// TestLegacyDOCExtractsTableText 验证 DOC 中的表格结构及前后段落。
func TestLegacyDOCExtractsTableText(t *testing.T) {
	data, err := os.ReadFile("examples/doc/simple-table.doc")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParseDOC(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 0 || len(doc.Blocks) != 3 || doc.Blocks[0].Type != BlockText || doc.Blocks[1].Type != BlockTable || doc.Blocks[2].Type != BlockText {
		t.Fatalf("unexpected DOC layout: %+v", doc)
	}
	rows := doc.Blocks[1].Table.Rows
	if len(rows) != 2 || len(rows[0]) != 3 || len(rows[1]) != 3 || rows[1][2] != "Cell 2,3" {
		t.Fatalf("DOC table: %v", rows)
	}
	text := doc.Text()
	for _, want := range []string{"Cell 1,1", "Cell 1,2", "Cell 1,3", "Cell 2,1", "Cell 2,2", "Cell 2,3", "This text is below the table."} {
		if !strings.Contains(text, want) {
			t.Errorf("DOC text missing table or trailing paragraph content %q", want)
		}
	}
}

// TestLegacyMalformedAndOldXLS 验证空文件、损坏文件的明确错误及 Excel 95 的数据。
func TestLegacyMalformedAndOldXLS(t *testing.T) {
	for _, ext := range []string{"doc", "xls", "ppt", "epub", "chm"} {
		t.Run(ext, func(t *testing.T) {
			if _, err := ParseByExt("empty."+ext, nil); err == nil {
				t.Fatal("empty file accepted")
			}
			if _, err := ParseByExt("bad."+ext, []byte("invalid data")); err == nil {
				t.Fatal("malformed file accepted")
			}
		})
	}
	data, err := os.ReadFile("testdata/legacy/biff5.xls")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParseXLS(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 3 || doc.Pages[0].Name != "Feuil1" || len(doc.Blocks) < 4 {
		t.Fatalf("unexpected Excel 95 layout: %+v", doc)
	}
	b := doc.Blocks[3]
	if b.Regions[0].Range != "B6:C20" || len(b.Table.Rows) != 15 || b.Table.Rows[14][1] != "225" {
		t.Fatalf("unexpected Excel 95 table: %+v", b)
	}
	if _, err := ParseDOC(data); err == nil {
		t.Fatal("XLS accepted as DOC")
	}
	if _, err := ParseXLS(data[:len(data)/2]); err == nil {
		t.Fatal("truncated XLS accepted")
	}
	encrypted, err := os.ReadFile("testdata/legacy/encrypted.doc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseDOC(encrypted); err == nil || !strings.Contains(err.Error(), "加密 DOC") {
		t.Fatalf("encrypted Word document should have a clear error: %v", err)
	}
}

func TestCHMTOCPaths(t *testing.T) {
	toc := `<meta charset="utf-8"><PARAM NAME="Name" VALUE="标题">
		<param name="Local" value="Guide/Intro.HTML#part1">
		<PARAM name='LOCAL' VALUE='章节/例子.htm'>`
	got := chmTOCPaths([]byte(toc))
	if len(got) != 2 || got[0] != "Guide/Intro.HTML" || got[1] != "章节/例子.htm" {
		t.Fatalf("目录路径或顺序错误: %v", got)
	}
}
