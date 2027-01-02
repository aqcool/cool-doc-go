// Package cooldoc 将 Office 文档、网页、电子书、邮件和图纸等解析为统一的 Document。
//
// 使用 ParseByExt 按文件名选择解析器，使用 ParseBatch 并行处理文件和压缩包。
// Document.Blocks 按阅读顺序排列，可导出 Markdown、HTML 或 JSON。
package cooldoc

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/email"
	"github.com/aqcool/cool-doc-go/internal/format"
	"github.com/aqcool/cool-doc-go/internal/markup"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/office"
)

// ParseByExt 按扩展名解析文档。
func ParseByExt(name string, data []byte) (*Document, error) {
	return ParseByExtWithOptions(name, data, ParseOptions{})
}

// ParseOptions 是统一解析入口的可选配置。
type ParseOptions struct {
	// 限制为 0 时沿用格式默认值，负数无效。批量解析时逐文档生效。
	MaxFileBytes     int64 // 原始文档，覆盖该格式的默认输入上限
	MaxDecodedBytes  int64 // 文档内累计解压或读取额度
	MaxPartBytes     int64 // 文档内单个部件，如 ZIP 条目或 GLB JSON 块
	MaxImageBytes    int64 // 单张内嵌图片的原始字节数，0 使用 8 MiB
	MaxCADPagePixels int64 // CAD 单页画布像素数，0 使用 4 亿
	MaxXLSXCells     int64 // XLSX 工作簿全部数据区域展开后的单元格总数，0 使用 400 万
	// OfficePassword 用于打开有密码的二进制 DOC、XLS、PPT。
	OfficePassword string
}

func (options ParseOptions) validateSizes() error {
	if min(options.MaxFileBytes, options.MaxDecodedBytes, options.MaxPartBytes, options.MaxXLSXCells, options.MaxImageBytes, options.MaxCADPagePixels) < 0 {
		return fmt.Errorf("cooldoc: 文档大小限制不能为负数")
	}
	return nil
}

// 默认值按解析器而非文件后缀区分，别名和直接调用使用同一上限。
func defaultFileBytes(kind string, data []byte) int64 {
	switch kind {
	case "ics", "vcf", "srt", "vtt":
		return 32 << 20
	case "xml":
		return 48 << 20
	case "tnef", "ipynb":
		return 64 << 20
	case "odf", "odt", "ods", "odp", "odg":
		if !bytes.HasPrefix(data, []byte("PK")) {
			return 48 << 20
		}
		return 128 << 20
	case "doc", "xls", "ppt", "rtf", "vsdx", "xps", "msg", "mbox", "glb":
		return 128 << 20
	}
	return 0
}

// ParseByExtWithOptions 使用给定的解析选项按扩展名读取文档。
func ParseByExtWithOptions(name string, data []byte, options ParseOptions) (*Document, error) {
	kind := format.Kind(filepath.Ext(name))
	if strings.EqualFold(filepath.Base(name), "winmail.dat") {
		kind = "tnef"
	}
	return options.parse(kind, data, name)
}

func parseDefault(kind string, data []byte) (*Document, error) {
	return ParseOptions{}.parse(kind, data, "")
}

func (options ParseOptions) parse(kind string, data []byte, name string) (*Document, error) {
	if err := options.validateSizes(); err != nil {
		return nil, err
	}
	limit := cmp.Or(options.MaxFileBytes, defaultFileBytes(kind, data))
	if limit > 0 && int64(len(data)) > limit {
		return nil, fmt.Errorf("cooldoc: %s 文件 %d 字节，超过 %d 字节上限", strings.ToUpper(kind), len(data), limit)
	}
	switch kind {
	case "json":
		return ParseDocument(data)
	case "txt":
		return ParseText(data)
	case "md":
		return ParseMarkdown(data)
	case "docx":
		return fromLayout(options.office().ParseDocx(data))
	case "doc", "xls", "ppt", "rtf", "vsdx":
		return fromLayout(options.office().ParseMSBin(data, kind))
	case "xlsx":
		return fromLayout(options.office().ParseXLSX(data))
	case "epub":
		return fromLayout(markup.ParseEPUB(data, options.MaxDecodedBytes, options.MaxPartBytes))
	case "chm":
		return fromLayout(markup.ParseCHM(data, options.MaxDecodedBytes, options.MaxPartBytes))
	case "csv":
		return ParseCSV(data)
	case "pptx":
		return fromLayout(options.office().ParsePPTX(data))
	case "html":
		return ParseHTML(data)
	case "adoc":
		return ParseAsciiDoc(data)
	case "msg":
		return fromLayout(email.ParseMSG(data, options.MaxDecodedBytes, options.MaxPartBytes))
	case "mbox":
		return fromLayout(email.ParseMBOX(data))
	case "tnef":
		return fromLayout(email.ParseTNEF(data))
	case "ics":
		return fromLayout(email.ParseVObject(data, "VCALENDAR"))
	case "vcf":
		return fromLayout(email.ParseVObject(data, "VCARD"))
	case "ipynb":
		return fromLayout(markup.ParseNotebook(data, options.MaxImageBytes))
	case "srt", "vtt":
		return fromLayout(markup.ParseSubtitles(data))
	case "eml":
		return ParseEML(data)
	case "png", "jpg", "bmp", "webp":
		return ParseImage(data)
	case "svg":
		return fromLayout(media.ParseSVG(data, options.MaxImageBytes))
	case "dwg", "dxf":
		return ParseCADWithOptions(data, CADOptions{
			Filename:         filepath.Base(name),
			MaxCADPagePixels: options.MaxCADPagePixels,
			MaxImageBytes:    options.MaxImageBytes,
		})
	case "glb":
		return fromLayout(media.ParseGLB(data, options.MaxPartBytes))
	case "odf", "odt", "ods", "odp", "odg":
		return fromLayout(options.office().ParseODF(data, map[string]string{"odt": "text", "ods": "spreadsheet", "odp": "presentation", "odg": "drawing"}[kind]))
	case "xps":
		return fromLayout(options.office().ParseXPS(data))
	case "xml":
		return fromLayout(office.ParseXML(data))
	case "tsv":
		return ParseTSV(data)
	default:
		return nil, fmt.Errorf("cooldoc: 不支持的文件类型 %s", filepath.Ext(name))
	}
}

// ParseByExtToMarkdown 按扩展名解析文档并导出 Markdown。
func ParseByExtToMarkdown(name string, data []byte) (string, error) {
	doc, err := ParseByExt(name, data)
	if err != nil {
		return "", err
	}
	return doc.ToMarkdown(), nil
}

func (options ParseOptions) office() office.Options {
	return office.Options{
		MaxDecodedBytes: options.MaxDecodedBytes, MaxPartBytes: options.MaxPartBytes,
		MaxImageBytes: options.MaxImageBytes, MaxXLSXCells: options.MaxXLSXCells,
		OfficePassword: options.OfficePassword,
	}
}
