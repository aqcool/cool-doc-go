package cooldoc

import "github.com/aqcool/cool-doc-go/internal/layout"

// ExportOptions 指定导出的内容层。Layers 为空时只导出正文。
type ExportOptions = layout.ExportOptions

// ToMarkdown 将正文导出为 Markdown。
func (d *Document) ToMarkdown() string { return ExportMarkdown(d) }

// ToMarkdownWithOptions 将指定内容层导出为 Markdown。
func (d *Document) ToMarkdownWithOptions(o ExportOptions) string {
	return ExportMarkdownWithOptions(d, o)
}

// ExportMarkdown 将正文导出为 Markdown。
func ExportMarkdown(doc *Document) string { return layout.ExportMarkdown((*layout.Document)(doc)) }

// ExportMarkdownWithOptions 将指定内容层导出为 Markdown。
func ExportMarkdownWithOptions(doc *Document, o ExportOptions) string {
	return layout.ExportMarkdownWithOptions((*layout.Document)(doc), o)
}

// ToHTML 将正文导出为完整的 HTML 文档。
func (d *Document) ToHTML() string { return ExportHTML(d) }

// ToHTMLWithOptions 将指定内容层导出为 HTML。
func (d *Document) ToHTMLWithOptions(o ExportOptions) string { return ExportHTMLWithOptions(d, o) }

// ExportHTML 将正文导出为完整的 HTML 文档。
func ExportHTML(d *Document) string { return layout.ExportHTML((*layout.Document)(d)) }

// ExportHTMLWithOptions 将指定内容层导出为 HTML。
func ExportHTMLWithOptions(d *Document, o ExportOptions) string {
	return layout.ExportHTMLWithOptions((*layout.Document)(d), o)
}

// ParseMarkdownTable 读取 GFM 表格，缺少表头分隔行时按管道符拆列。
func ParseMarkdownTable(md string) [][]string { return layout.ParseMarkdownTable(md) }

// RenderMarkdownTable 只渲染传入的行，不额外添加表头或分隔行。
func RenderMarkdownTable(rows [][]string) string { return layout.RenderMarkdownTable(rows) }
