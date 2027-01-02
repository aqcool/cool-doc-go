// Package office 解析办公文档，共享 Office 图表、批注、嵌入对象和表格处理。
package office

type Options struct {
	MaxDecodedBytes int64
	MaxPartBytes    int64
	MaxImageBytes   int64
	MaxXLSXCells    int64
	OfficePassword  string
}
