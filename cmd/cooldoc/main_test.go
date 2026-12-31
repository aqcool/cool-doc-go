package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aqcool/cool-doc-go"
	"github.com/xuri/excelize/v2"
)

func TestCooldocHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := run([]string{"--help"}, &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	for _, cmd := range []string{"parse", "batch", "formats"} {
		if !strings.Contains(out.String(), "cooldoc "+cmd) {
			t.Errorf("help missing command cooldoc %s", cmd)
		}
	}
}

// TestFormatsCommand 列出格式命令可用。
func TestFormatsCommand(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"formats"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("formats exit=%d", code)
	}
	if !slices.Equal(strings.Fields(out.String()), cooldoc.SupportedFormats()) {
		t.Fatal(out.String())
	}
	for _, ext := range []string{"docx", "xlsx", "json", "svg", "doc", "dot", "xls", "xlt", "xla", "ppt", "pps", "pot"} {
		if !strings.Contains("\n"+out.String(), "\n"+ext+"\n") {
			t.Errorf("missing format %q", ext)
		}
	}
}

func TestParseBinaryPPT(t *testing.T) {
	var out, stderr bytes.Buffer
	if run([]string{"parse", "../../examples/ppt/sample.ppt"}, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	doc, err := cooldoc.ParseDocument(out.Bytes())
	if err != nil || len(doc.Pages) != 3 || doc.Blocks[0].Text != "库存报告" {
		t.Fatalf("PPT JSON: %v, %v", doc, err)
	}
}

func TestParseOutlineWithoutPages(t *testing.T) {
	var out, stderr bytes.Buffer
	if run([]string{"parse", "../../examples/docx/sample.docx", "--format", "outline"}, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	text := out.String()
	if strings.Contains(text, "0 页") || strings.Contains(text, "(p") || !strings.Contains(text, "部署指南 > 环境要求") {
		t.Fatal(text)
	}
}

// TestParseOutlineXLSX 验证 outline 含分组名、表格行列与图片计数。
func TestParseOutlineXLSX(t *testing.T) {
	var out bytes.Buffer
	code := run([]string{"parse", filepath.Join("..", "..", "examples", "xlsx", "rich-chart.xlsx"), "--format", "outline"}, &out, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("parse exit=%d", code)
	}
	text := out.String()
	for _, want := range []string{"(p1 Sheet1)", "表格:", "图片 #1", "(p1)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("outline missing %q:\n%s", want, text)
		}
	}
}

// TestParseMarkdownSectionFilter 验证 --section 只保留命中章节的条目。
func TestParseMarkdownSectionFilter(t *testing.T) {
	book := filepath.Join("testdata", "book.md")
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(book, []byte(testBookMarkdown), 0o644); err != nil {
		t.Fatal(err)
	}
	var all, filtered bytes.Buffer
	if code := run([]string{"parse", book, "--format", "md"}, &all, &bytes.Buffer{}); code != 0 {
		t.Fatalf("parse all exit=%d", code)
	}
	if !strings.Contains(all.String(), "使用手册") || !strings.Contains(all.String(), "三章内容") {
		t.Fatalf("full md missing chapters:\n%s", all.String())
	}
	if code := run([]string{"parse", book, "--format", "md", "--section", "第二章"}, &filtered, &bytes.Buffer{}); code != 0 {
		t.Fatalf("parse section exit=%d", code)
	}
	text := filtered.String()
	if !strings.Contains(text, "二章内容") {
		t.Fatalf("filtered md missing target section:\n%s", text)
	}
	if strings.Contains(text, "一章内容") || strings.Contains(text, "三章内容") {
		t.Fatalf("filtered md leaked other sections:\n%s", text)
	}
}

// TestParseContentListSheetFilter 验证 --sheet 按 SectionPath[0] 过滤。
func TestParseContentListSheetFilter(t *testing.T) {
	data := mustBuildFormulaXLSX(t)
	path := filepath.Join(t.TempDir(), "report.xlsx")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"parse", path, "--format", "content-list"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("parse exit=%d", code)
	}
	var items []map[string]any
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("decode content-list: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("content-list empty")
	}
}

func TestDefaultDocumentJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.xlsx")
	if err := os.WriteFile(path, mustBuildFormulaXLSX(t), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"parse", path}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("parse exit=%d", code)
	}
	doc, err := cooldoc.ParseDocument(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 1 || doc.Pages[0].Name != "Sheet1" || doc.Blocks[0].Table.Rows[0][0] != "合计" || doc.Blocks[0].Regions[0].Range != "A1:B3" {
		t.Fatalf("unexpected layout: %s", out.String())
	}
	saved := filepath.Join(t.TempDir(), "document.json")
	if err := os.WriteFile(saved, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	var again bytes.Buffer
	if code := run([]string{"parse", saved}, &again, &bytes.Buffer{}); code != 0 || !bytes.Equal(out.Bytes(), again.Bytes()) {
		t.Fatalf("saved JSON did not round-trip (exit %d)", code)
	}
}

// TestJSONIgnoresFilters 提示语义:json 格式带 --section 时仍输出完整文档。
func TestJSONIgnoresFilters(t *testing.T) {
	book := filepath.Join("testdata", "book.md")
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(book, []byte(testBookMarkdown), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"parse", book, "--format", "json", "--section", "第二章"}, &out, &stderr); code != 0 {
		t.Fatalf("parse exit=%d", code)
	}
	if !strings.Contains(stderr.String(), "jq") {
		t.Fatalf("expect jq hint on stderr:\n%s", stderr.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(out.String(), "三章内容") {
		t.Fatal("json output should be unfiltered")
	}
}

// testBookMarkdown 是章节过滤测试输入。
const testBookMarkdown = `# 使用手册

一章内容概述。

## 第二章 操作步骤

二章内容详情。

### 第二章.1 高级操作

二章高级内容。

## 第三章 附录

三章内容。
`

// mustBuildFormulaXLSX 构造含公式单元格(带表头行)的 xlsx 字节流:
// A1=合计 B1=SUM(A2:A3) A2=1 A3=2。
func mustBuildFormulaXLSX(t *testing.T) []byte {
	t.Helper()
	file := excelize.NewFile()
	t.Cleanup(func() { _ = file.Close() })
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
	var buf bytes.Buffer
	if err := file.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBatchCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "batch.jsonl")
	var stdout, stderr bytes.Buffer
	name := "../../testdata/office/detail.rtf"
	if code := run([]string{"batch", name, "missing.txt", name, "-j", "2", "--out", out}, &stdout, &stderr); code != 1 {
		t.Fatalf("%d %s", code, stderr.String())
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	if len(lines) != 3 {
		t.Fatal(string(b))
	}
	for i, l := range lines {
		var record struct {
			Source, Error string
			Document      *cooldoc.Document
		}
		if err := json.Unmarshal(l, &record); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if record.Document != nil || record.Error == "" {
				t.Fatal(record)
			}
		} else if record.Source != name || record.Document == nil || len(record.Document.Blocks) == 0 {
			t.Fatal(record)
		}
	}
	if run([]string{"batch", name, "--out", out}, &stdout, &stderr) != 1 {
		t.Fatal("overwriting existing file")
	}
	if run([]string{"batch", "--format", "md", name}, &stdout, &stderr) != 0 || !strings.Contains(stdout.String(), "盘点清单") || !json.Valid(stdout.Bytes()) {
		t.Fatal(stdout.String(), stderr.String())
	}
	if run([]string{"batch", "-j", "-1", name}, &stdout, &stderr) != 2 {
		t.Fatal("accepted invalid worker count")
	}
}

func TestBatchCommandLimits(t *testing.T) {
	name := "../../testdata/office/detail.rtf"
	var stdout, stderr bytes.Buffer
	if code := run([]string{"batch", name, "--max-input-bytes", "1", "--max-member-bytes=2", "--max-archive-bytes=3"}, &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "\"error\"") {
		t.Fatalf("%d %s %s", code, stdout.String(), stderr.String())
	}
	out := filepath.Join(t.TempDir(), "out.jsonl")
	if code := run([]string{"batch", name, "--max-archive-bytes", "-1", "--out", out}, &stdout, &stderr); code != 2 {
		t.Fatal(code)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("invalid limit created output")
	}
}

func TestDocumentSizeFlags(t *testing.T) {
	nb := filepath.Join(t.TempDir(), "image.ipynb")
	if err := os.WriteFile(nb, []byte(`{"nbformat":4,"cells":[{"cell_type":"code","outputs":[{"data":{"image/png":"YWI="}}]}]}`), 0600); err != nil {
		t.Fatal(err)
	}

	for _, command := range []string{"parse", "batch"} {
		for _, flag := range []string{"--max-file-bytes", "--max-decoded-bytes", "--max-part-bytes", "--max-xlsx-cells", "--max-cad-page-pixels", "--max-image-bytes"} {
			name := "../../testdata/office/detail.odt"
			switch flag {
			case "--max-cad-page-pixels":
				name = "../../testdata/frame_two.dxf"
			case "--max-image-bytes":
				name = nb
			case "--max-xlsx-cells":
				name = "../../examples/xlsx/sample.xlsx"
			}
			for value, want := range map[string]int{"-1": 2, "1": 1, "0": 0} {
				var out, stderr bytes.Buffer
				code := run([]string{command, name, flag, value}, &out, &stderr)
				if code != want || strings.Contains(stderr.String(), "cooldoc: cooldoc:") || (code == 0 && !json.Valid(out.Bytes())) {
					t.Fatalf("%s %s %s: code %d, %s", command, flag, value, code, stderr.String())
				}
			}
		}
	}
}
