// Package cooldoc 解析多种文档，输出按阅读顺序排列的 Document 布局。
package cooldoc

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aqcool/cool-doc-go/internal/pdfenc"
)

// ItemType 定义 content_list 中元素的模态类型。
type ItemType string

const (
	// ItemTypeText 普通文本段落或标题
	ItemTypeText ItemType = "text"
	// ItemTypeImage 图片及其说明
	ItemTypeImage ItemType = "image"
	// ItemTypeTable 表格及其说明
	ItemTypeTable ItemType = "table"
	// ItemTypeEquation 公式（LaTeX 形式）
	ItemTypeEquation ItemType = "equation"
	// ItemTypeGeneric 其他通用内容块
	ItemTypeGeneric ItemType = "generic"
)

// BBox 表示元素在页面内的边界框（left/top/right/bottom）。
type BBox struct {
	Left   float64 `json:"l"`
	Top    float64 `json:"t"`
	Right  float64 `json:"r"`
	Bottom float64 `json:"b"`
}

// ParseByExt 按扩展名解析文档。
func ParseByExt(name string, data []byte) (*Document, error) {
	return ParseByExtWithOptions(name, data, ParseOptions{})
}

// ParseOptions 是统一解析入口的可选配置；PageOCRHook 作为兼容钩子保留。
type ParseOptions struct {
	// 大小按字节计，0 沿用格式默认值，负数无效。批量解析时逐文档生效。
	MaxFileBytes    int64 // 原始文档，覆盖该格式的默认输入上限
	MaxDecodedBytes int64 // 文档内累计解压或读取额度
	MaxPartBytes    int64 // 文档内单个部件，如 ZIP 条目或 GLB JSON 块
	// OfficePassword 用于打开有密码的二进制 DOC、XLS、PPT。
	OfficePassword string
	// PDFLimits 指定 PDF 文件与页数限制；非正字段使用安全默认值。
	PDFLimits PDFLimits
	// OCRHook 是带完整文件上下文的新 OCR 钩子，优先于 PageOCRHook。
	OCRHook OCRHook
	// PageOCRHook 是旧版页级 OCR 钩子，供 PDF 与图片解析复用。
	PageOCRHook PageOCRHook
	// PDFVisualHook 是 PDF 疑难页面的结构化视觉钩子。
	PDFVisualHook PDFVisualHook
	// PDFVisualAlways 强制所有 PDF 页尝试视觉解析；默认仅按质量信号触发。
	PDFVisualAlways bool
	// MaxPDFVisualPages 限制单文档最多尝试的视觉页数；0 表示不额外限制。
	MaxPDFVisualPages int
	// DisablePopplerFallback 禁用 PDF 的可选 Poppler 降级提取。
	DisablePopplerFallback bool
	// DisablePDFEmbeddedImageExtraction 禁用 PDF 内嵌图片资产的纯 Go 提取。
	DisablePDFEmbeddedImageExtraction bool
	// GarbageThreshold 指定 PDF 文本乱码率触发 OCR 的阈值。
	GarbageThreshold float64
}

func (options ParseOptions) validateSizes() error {
	if options.MaxFileBytes < 0 || options.MaxDecodedBytes < 0 || options.MaxPartBytes < 0 {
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
	f := inputFormats[strings.ToLower(filepath.Ext(name))]
	if strings.EqualFold(filepath.Base(name), "winmail.dat") {
		f.kind = "tnef"
	}
	return options.parse(f.kind, data, name, f.mime)
}

func parseDefault(kind string, data []byte) (*Document, error) {
	return ParseOptions{}.parse(kind, data, "", "")
}

func (options ParseOptions) parse(kind string, data []byte, name, mimeType string) (*Document, error) {
	if err := options.validateSizes(); err != nil {
		return nil, err
	}
	limit := cmp.Or(options.MaxFileBytes, defaultFileBytes(kind, data))
	if kind == "pdf" {
		// 保留 PDF 的专用错误类型以及调用者指定的更严格上限。
		if limit > 0 && (options.PDFLimits.MaxFileBytes <= 0 || limit < options.PDFLimits.MaxFileBytes) {
			options.PDFLimits.MaxFileBytes = limit
		}
	} else if limit > 0 && int64(len(data)) > limit {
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
		return finishLayout(options.buildDocx(data))
	case "doc", "xls", "ppt", "rtf", "vsdx":
		return options.parseMSBin(data, kind)
	case "xlsx":
		return finishLayout(options.buildXLSX(data))
	case "epub":
		return options.parseEPUB(data)
	case "chm":
		return options.parseCHM(data)
	case "csv":
		return ParseCSV(data)
	case "pdf":
		return ParsePDFWithOptions(data, PDFOptions{
			Limits:                         options.PDFLimits,
			VisualHook:                     options.PDFVisualHook,
			VisualAlways:                   options.PDFVisualAlways,
			MaxVisualPages:                 options.MaxPDFVisualPages,
			OCRHook:                        options.OCRHook,
			PageOCRHook:                    options.PageOCRHook,
			MIMEType:                       mimeType,
			Filename:                       filepath.Base(name),
			DisablePopplerFallback:         options.DisablePopplerFallback,
			DisableEmbeddedImageExtraction: options.DisablePDFEmbeddedImageExtraction,
			GarbageThreshold:               options.GarbageThreshold,
		})
	case "pptx":
		return finishLayout(options.buildPPTX(data))
	case "html":
		return ParseHTML(data)
	case "adoc":
		return ParseAsciiDoc(data)
	case "msg":
		return options.parseMSG(data)
	case "mbox":
		return parseMBOX(data)
	case "tnef":
		return parseTNEF(data)
	case "ics":
		return parseVObject(data, "VCALENDAR")
	case "vcf":
		return parseVObject(data, "VCARD")
	case "ipynb":
		return parseNotebook(data)
	case "srt", "vtt":
		return parseSubtitles(data)
	case "eml":
		return ParseEML(data)
	case "png", "jpg", "bmp", "webp":
		return ParseImageWithOptions(data, PDFOptions{
			OCRHook:     options.OCRHook,
			PageOCRHook: options.PageOCRHook,
			MIMEType:    mimeType,
			Filename:    filepath.Base(name),
		})
	case "svg":
		return ParseSVGWithOptions(data, PDFOptions{
			OCRHook:     options.OCRHook,
			PageOCRHook: options.PageOCRHook,
			MIMEType:    mimeType,
			Filename:    filepath.Base(name),
		})
	case "dwg", "dxf":
		// CAD 文本由矢量层直接提取（见 cad.go 文件头），无需 OCR 钩子
		return ParseCADWithOptions(data, PDFOptions{
			MIMEType: mimeType,
			Filename: filepath.Base(name),
		})
	case "glb":
		return options.parseGLB(data)
	case "odf", "odt", "ods", "odp", "odg":
		return options.parseODF(data, map[string]string{"odt": "text", "ods": "spreadsheet", "odp": "presentation", "odg": "drawing"}[kind])
	case "xps":
		return options.parseXPS(data)
	case "xml":
		return parseXML(data)
	case "tsv":
		return ParseTSV(data)
	default:
		return nil, fmt.Errorf("cooldoc: 不支持的文件类型 %s", filepath.Ext(name))
	}
}

// ParseByExtToMarkdown 按文件扩展名分发解析并直接返回 Markdown 文本
// （AI 场景一步到位，等价 ParseByExt 后调用 ToMarkdown）；未知扩展名
// 返回错误，解析成功但文档为空时返回仅含换行的空文档文本。
func ParseByExtToMarkdown(name string, data []byte) (string, error) {
	doc, err := ParseByExt(name, data)
	if err != nil {
		return "", err
	}
	return doc.ToMarkdown(), nil
}

// Item 是 content_list 中的单个元素，覆盖文本、图片、表格、公式等模态。
// 字段按需填充：文本类型填 Text；图片类型填 ImgPath/ImageCaption；
// 表格类型填 TableBody/TableCaption；公式类型填 LaTeX。
// JSON 标签为 content_list 持久化协议，变更需保证向后兼容。
type Item struct {
	Type          ItemType `json:"type"`
	PageIdx       int64    `json:"page_idx,omitempty"`
	Text          string   `json:"text,omitempty"`           // text / equation 的文本或 LaTeX
	TextLevel     int64    `json:"text_level,omitempty"`     // text 标题层级（0=正文，1=一级标题，以此类推）
	Label         string   `json:"label,omitempty"`          // 细粒度元素分类，page_header/page_footer/document_index/list_item/code 等非通用 label 时填充，供下游过滤/分流
	LaTeX         string   `json:"latex,omitempty"`          // equation 的 LaTeX 源码
	ImgPath       string   `json:"img_path,omitempty"`       // image 资源路径（对象存储 key 或相对路径）
	ImageCaption  string   `json:"image_caption,omitempty"`  // image 标题
	ImageFootnote string   `json:"image_footnote,omitempty"` // image 脚注
	TableBody     string   `json:"table_body,omitempty"`     // table，Markdown 格式
	TableCaption  string   `json:"table_caption,omitempty"`  // table 标题
	TableFootnote string   `json:"table_footnote,omitempty"` // table 脚注
	SectionPath   []string `json:"_section_path,omitempty"`  // 章节路径，如 ["1 引言", "1.1 背景"]
	BBox          *BBox    `json:"_bbox,omitempty"`          // 页面内边界框
	OrderIndex    int64    `json:"_order_index,omitempty"`   // 阅读顺序序号
	Source        string   `json:"source,omitempty"`         // 解析器来源（golight/cooldoc），供下游分流
}

// sanitizeText 清理文本中的控制字符（保留换行/回车/制表符），
// 并剔除非法 UTF-8 序列，保证产物可安全入库与序列化。
func sanitizeText(text string) string {
	if text == "" {
		return ""
	}
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t':
			return r
		}
		if r < 32 {
			return -1
		}
		return r
	}, text)
}

// textGarbageRatio 计算文本乱码率：U+FFFD、非空白控制字符与 Unicode
// 全部私用区字符占全部非空白 rune 的比例（0-1）。
// 空文本或全空白文本返回 0；用于解析产物质量检测（如 PDF CMap 缺失
// 导致的替换符乱码，乱码率超阈值的文档可降级处理）。
func textGarbageRatio(text string) float64 {
	total, bad := 0, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if r == '\uFFFD' || unicode.IsControl(r) || pdfenc.IsUnicodePrivateUse(r) {
			bad++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(bad) / float64(total)
}

// ItemToText 把任意 Item 转换成可入向量库的纯文本表示。
// 图片/表格/公式的详细描述由上层按需生成，这里只输出已有文本字段。
func ItemToText(item Item) string {
	switch item.Type {
	case ItemTypeText:
		return item.Text
	case ItemTypeImage:
		parts := make([]string, 0, 3)
		if item.ImageCaption != "" {
			parts = append(parts, item.ImageCaption)
		}
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
		if item.ImageFootnote != "" {
			parts = append(parts, item.ImageFootnote)
		}
		return strings.Join(parts, "\n")
	case ItemTypeTable:
		parts := make([]string, 0, 4)
		if item.TableCaption != "" {
			parts = append(parts, item.TableCaption)
		}
		if item.TableBody != "" {
			parts = append(parts, item.TableBody)
		}
		if item.TableFootnote != "" {
			parts = append(parts, item.TableFootnote)
		}
		return strings.Join(parts, "\n")
	case ItemTypeEquation:
		if item.LaTeX != "" {
			return item.LaTeX
		}
		return item.Text
	case ItemTypeGeneric:
		return item.Text
	default:
		return item.Text
	}
}

// JoinItemTexts 把多个元素文本按阅读顺序拼接，用换行分隔。
func JoinItemTexts(items []Item) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text := ItemToText(item)
		if strings.TrimSpace(text) == "" {
			continue
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

// ItemHeadingPath 把元素的章节路径拼接成字符串（"A > B" 形式）。
func ItemHeadingPath(item Item) string {
	if len(item.SectionPath) == 0 {
		return ""
	}
	return strings.Join(item.SectionPath, " > ")
}
