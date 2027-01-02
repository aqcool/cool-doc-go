package cooldoc

import (
	"strings"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/markup"
	"github.com/aqcool/cool-doc-go/internal/testutil"
)

func TestSanitizeText(t *testing.T) {
	got := markup.SanitizeText("a\x00b\x01c\nd\te")
	if got != "abc\nd\te" {
		t.Fatalf("sanitize = %q", got)
	}
}

func TestItemHeadingPath(t *testing.T) {
	if got := ItemHeadingPath(Item{SectionPath: []string{"部署指南", "环境要求"}}); got != "部署指南 > 环境要求" {
		t.Fatalf("heading path = %q", got)
	}
	if ItemHeadingPath(Item{}) != "" {
		t.Fatal("empty section path should render empty")
	}
}

func TestJoinItemTexts(t *testing.T) {
	got := JoinItemTexts([]Item{
		{Type: ItemTypeText, Text: "A"},
		{Type: ItemTypeTable, TableBody: "| a |"},
		{Type: ItemTypeText, Text: ""},
	})
	if got != "A\n| a |" {
		t.Fatalf("joined = %q", got)
	}
}

func TestParseText(t *testing.T) {
	pdoc, err := ParseText([]byte("  hello \x01world  "))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	items := ToContentList(pdoc, SourceGolight)
	if len(items) != 1 || items[0].Text != "hello world" {
		t.Fatalf("unexpected items: %+v", items)
	}
	// ParseText 产出经过 markup.SanitizeText：控制字符被清理、首尾空白被裁剪
	if text := pdoc.Text(); strings.TrimSpace(text) != "hello world" {
		t.Fatalf("text = %q", text)
	}
	if empty, _ := ParseText(nil); len(empty.Blocks) != 0 {
		t.Fatalf("empty input should return empty doc")
	}
}

// TestParseTextBOM 验证 UTF-8 BOM 不会进入首个文本元素。
func TestParseTextBOM(t *testing.T) {
	doc, err := ParseText([]byte("\xef\xbb\xbf正文"))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Text != "正文" {
		t.Fatalf("BOM should be stripped: %+v", doc.Blocks)
	}
}

// TestParseByExtToMarkdown 验证一步导出：Markdown 输入按原文还原、docx 输入
// 经解析还原、未知扩展名返回错误。
func TestParseByExtToMarkdown(t *testing.T) {
	out, err := ParseByExtToMarkdown("样例.md", []byte("# 标题一\n\n正文内容\n"))
	if err != nil {
		t.Fatalf("md: %v", err)
	}
	if !strings.Contains(out, "# 标题一") || !strings.Contains(out, "正文内容") {
		t.Fatalf("md out: %s", out)
	}

	docxData := testutil.Docx(t, testutil.DocxXML(
		`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>部署指南</w:t></w:r></w:p>`+
			`<w:p><w:r><w:t>准备 Docker 环境。</w:t></w:r></w:p>`))
	out, err = ParseByExtToMarkdown("部署.docx", docxData)
	if err != nil {
		t.Fatalf("docx: %v", err)
	}
	if !strings.Contains(out, "# 部署指南") || !strings.Contains(out, "准备 Docker 环境。") {
		t.Fatalf("docx out: %s", out)
	}

	if _, err := ParseByExtToMarkdown("unknown.xyz", []byte("x")); err == nil {
		t.Fatal("unknown ext should return error")
	}
}
