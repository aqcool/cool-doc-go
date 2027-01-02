package cooldoc

import (
	"github.com/aqcool/cool-doc-go/internal/email"
	"github.com/aqcool/cool-doc-go/internal/format"
	"github.com/aqcool/cool-doc-go/internal/markup"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/office"
)

// SupportedFormats 返回按字母排序且不带点的扩展名。调用者可自由修改返回值。
func SupportedFormats() []string { return format.SupportedFormats() }

// ParseText 保留整段文本，空输入返回零个块。
func ParseText(data []byte) (*Document, error) { return fromLayout(markup.ParseText(data)) }

// ParseMarkdown 解析 GFM Markdown。一级标题作为文档标题，其他标题按层级生成章节。
func ParseMarkdown(data []byte) (*Document, error) { return fromLayout(markup.ParseMarkdown(data)) }

// ParseAsciiDoc 按行解析章节、列表、表格、代码块和图片引用。
func ParseAsciiDoc(data []byte) (*Document, error) { return fromLayout(markup.ParseAsciiDoc(data)) }

// ParseHTML 解析正文和表格，保留图片引用，忽略脚本和隐藏元素。
func ParseHTML(data []byte) (*Document, error) { return fromLayout(markup.ParseHTML(data)) }

// ParseImage 解析图片尺寸和资源。
func ParseImage(data []byte) (*Document, error) { return fromLayout(media.ParseImage(data)) }

// ParseEPUB 按 EPUB spine 顺序提取 XHTML 章节及其标题和正文。
func ParseEPUB(data []byte) (*Document, error) { return parseDefault("epub", data) }

// ParseCHM 按帮助文件主题目录提取 HTML 正文；缺少目录时按归档顺序读取主题页。
func ParseCHM(data []byte) (*Document, error) { return parseDefault("chm", data) }

// ParseGLB 提取 GLB 2.0 字节流中实际存在的结构与属性，返回统一文档。
// 损坏容器、非法引用或循环节点返回错误；几何和纹理不进入输出文档，
// 不根据网格推测型号、工程材料、尺寸或 BOM。
func ParseGLB(data []byte) (*Document, error) { return parseDefault("glb", data) }

// ParseSVG 保留净化后的 SVG 预览，按顺序提取标题、描述与文本节点。
func ParseSVG(data []byte) (*Document, error) { return parseDefault("svg", data) }

// ParseNotebook 读取 nbformat 4 的单元格和已保存的输出，不执行代码。
func ParseNotebook(data []byte) (*Document, error) { return parseDefault("ipynb", data) }

// ParseSubtitles 保留时间范围和说话人，跳过 WebVTT 的样式与注释。
func ParseSubtitles(data []byte) (*Document, error) { return parseDefault("srt", data) }

// ParseRTF 读取富文本中的段落、列表、表格及图片。
func ParseRTF(data []byte) (*Document, error) { return parseDefault("rtf", data) }

// ParseVisio 读取 Visio 2013 及更高版本的绘图、模板与模具。
func ParseVisio(data []byte) (*Document, error) { return parseDefault("vsdx", data) }

// ParseDOC 读取二进制 Word 正文。没有可靠分页时不生成页码。
func ParseDOC(data []byte) (*Document, error) { return parseDefault("doc", data) }

// ParseXLS 读取 BIFF5/8 工作表、合并范围及公式缓存值。
func ParseXLS(data []byte) (*Document, error) { return parseDefault("xls", data) }

// ParsePPT 按放映顺序读取二进制 PowerPoint，包括空白页和讲者备注。
func ParsePPT(data []byte) (*Document, error) { return parseDefault("ppt", data) }

func ParseODF(data []byte) (*Document, error) { return parseDefault("odf", data) }

// ParseXML 以元素名保留上下文，属性和混合内容按原顺序读取。
func ParseXML(data []byte) (*Document, error) { return parseDefault("xml", data) }

// ParseXPS 按固定文档序列读取 XPS 和 OpenXPS，保留空白页。坐标使用点。
func ParseXPS(data []byte) (*Document, error) { return parseDefault("xps", data) }

// ParseDocx 解析 Word 文档，保留表格、图片、批注和脚注。
// 缺少标题样式时，根据段落字号和粗体推断标题。
func ParseDocx(data []byte) (*Document, error) { return fromLayout(office.Options{}.ParseDocx(data)) }

// ParsePPTX 按幻灯片顺序解析演示文稿，保留空白页、图表、备注和批注。
func ParsePPTX(data []byte) (*Document, error) { return fromLayout(office.Options{}.ParsePPTX(data)) }

// ParseXLSX 每张工作表对应一页，按连通区域拆分表格，保留图片、图表和批注。
// 隐藏工作表保留在布局中，默认导出时隐藏。
func ParseXLSX(data []byte) (*Document, error) { return fromLayout(office.Options{}.ParseXLSX(data)) }

// ParseCSV 直接保留显示值，短行补齐至最大列宽。
func ParseCSV(data []byte) (*Document, error) { return fromLayout(office.ParseCSV(data)) }

func ParseTSV(data []byte) (*Document, error) { return fromLayout(office.ParseTSV(data)) }

// ParseMSG 只读取邮件内容和附件名，不展开附件。
func ParseMSG(data []byte) (*Document, error) { return parseDefault("msg", data) }

func ParseTNEF(data []byte) (*Document, error) { return parseDefault("tnef", data) }

// ParseMBOX 按信封行切分 mboxrd 邮箱，复用 EML 的正文选择和附件处理。
func ParseMBOX(data []byte) (*Document, error) { return parseDefault("mbox", data) }

func ParseICS(data []byte) (*Document, error) { return parseDefault("ics", data) }

func ParseVCard(data []byte) (*Document, error) { return parseDefault("vcf", data) }

// ParseEML 解析 EML 邮件（RFC 5322 头 + MIME 正文）为 Document。
func ParseEML(data []byte) (*Document, error) { return fromLayout(email.ParseEML(data)) }
