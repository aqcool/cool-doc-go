// DWG 和 DXF 按图框分页。图框外文字置于首页开头，未检测到图框时整图作为一页。
package cooldoc

import (
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font/opentype"

	"github.com/aqcool/cool-doc-go/internal/cad"
	"github.com/aqcool/cool-doc-go/internal/cad/drawing"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/media"
)

// cadFormat 标识 CAD 字节流的容器家族（DWG 二进制 / DXF 文本或二进制）。
type cadFormat string

// CAD 容器家族取值。
const (
	cadFormatDWG cadFormat = "dwg"
	cadFormatDXF cadFormat = "dxf"
)

// CADOptions 指定 CAD 图纸来源和渲染限制。限制为 0 时使用默认值，负数无效。
type CADOptions struct {
	Filename         string // 用文件主干名作为图纸名称。
	MaxCADPagePixels int64  // 单页画布像素数，默认 4 亿
	MaxImageBytes    int64  // 单页 PNG 内嵌字节数，默认 8 MiB
}

// ParseCAD 根据文件内容判断 DWG 或 DXF 格式，并按图框分页。
func ParseCAD(data []byte) (*Document, error) { return fromLayout(layout.Finish(buildCAD(data))) }

func buildCAD(data []byte) (*layout.Builder, error) {
	return buildCADWithOptions(data, CADOptions{})
}

// ParseCADWithOptions 解析 CAD 图纸，每页保留图名、渲染图和图框内文本。
func ParseCADWithOptions(data []byte, opt CADOptions) (*Document, error) {
	return fromLayout(layout.Finish(buildCADWithOptions(data, opt)))
}

func buildCADWithOptions(data []byte, opt CADOptions) (*layout.Builder, error) {
	if min(opt.MaxCADPagePixels, opt.MaxImageBytes) < 0 {
		return nil, fmt.Errorf("cooldoc: CAD 大小限制不能为负数")
	}
	format, err := detectCADFormat(data)
	if err != nil {
		return nil, err
	}
	var cdoc *drawing.Document
	if format == cadFormatDWG {
		cdoc, err = drawing.Parse(data)
	} else {
		cdoc, err = drawing.ParseDXF(data)
	}
	if err != nil {
		return nil, fmt.Errorf("cooldoc: CAD %s 解析失败: %w", format, err)
	}

	doc := layout.NewBuilder(cadDocumentName(opt.Filename))

	pages, outside, err := cad.Render(cdoc, loadCADFont(), cmp.Or(opt.MaxCADPagePixels, 400_000_000))
	if err != nil {
		return nil, fmt.Errorf("cooldoc: CAD 渲染失败: %w", err)
	}
	for i, res := range pages {
		pageNo := int64(i + 1)
		height := float64(res.Height)
		if i == 0 {
			for _, st := range outside {
				doc.AddText(LabelText, st.Text, cadSheetTextProv(1, st, res.Box, float64(res.Width), height), nil)
			}
		}
		doc.AddPage(pageNo, float64(res.Width), height)
		doc.Pages[i].Name = res.Name
		box := res.Box
		group := doc.AddSectionGroup(res.Name, nil)
		prov := []layout.SourcePosition{{
			PageNo: pageNo,
			BBox:   &SourceBox{L: 0, T: 0, R: float64(res.Width), B: height, CoordOrigin: CoordOriginTopLeft},
		}}
		doc.AddHeading(1, res.Name, prov, &group)
		doc.AddPicture(&ImageRef{
			Mimetype: "image/png",
			Dpi:      media.DefaultImageDPI,
			Size:     &ImageSize{Width: float64(res.Width), Height: height},
			URI:      media.DataURI("image/png", res.PNG, opt.MaxImageBytes),
		}, prov, &group)
		for _, st := range res.Texts {
			doc.AddText(LabelText, st.Text, cadSheetTextProv(pageNo, st, box, float64(res.Width), height), &group)
		}
	}
	doc.Meta = &layout.SourceMeta{PageCount: len(pages)}
	return doc, nil
}

// cadDocumentName 从文件名提取文档主干名（图名之外的文档级命名，
// 用于 HTML 标题）；无文件名
// 或无主干时回退 "cad"。
func cadDocumentName(filename string) string {
	base := filepath.Base(strings.TrimSpace(filename))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.TrimSpace(stem) == "" {
		return "cad"
	}
	return stem
}

// cadSheetTextProv 把图纸文本的世界坐标近似映射为页面像素 bbox：渲染
// 视口在图框包围盒外扩 2% 边距，此处按
// 图框盒直接线性映射，bbox 存在边距级（约 2%）系统偏差，仅作检索定位
// 参考；Y 轴翻转到 左上角 原点，插入点为基线左端。文本
// 宽度按 CJK 全角/半角字宽估算（真实字形宽依赖渲染字体链，无法精确
// 复原）。图框盒退化（零宽高/非有限值）时退化为仅页号。
func cadSheetTextProv(pageNo int64, st cad.SheetText, box [4]float64, pageW, pageH float64) []layout.SourcePosition {
	worldW := box[2] - box[0]
	worldH := box[3] - box[1]
	if worldW <= 0 || worldH <= 0 || math.IsNaN(worldW) || math.IsInf(worldW, 0) ||
		math.IsNaN(st.X) || math.IsInf(st.X, 0) || math.IsNaN(st.Y) || math.IsInf(st.Y, 0) {
		return []layout.SourcePosition{{PageNo: pageNo}}
	}
	scaleX := pageW / worldW
	scaleY := pageH / worldH
	// 异常字高（0/负/非有限）按图框世界高度的 1% 兜底，保证 bbox 可用
	textH := st.Height
	if textH <= 0 || math.IsNaN(textH) || math.IsInf(textH, 0) {
		textH = worldH * 0.01
	}
	px := (st.X - box[0]) * scaleX
	py := (box[3] - st.Y) * scaleY
	textW := cadTextWidthEstimate(st.Text) * textH * scaleY
	return []layout.SourcePosition{{
		PageNo: pageNo,
		BBox: &SourceBox{
			L:           px,
			T:           py - textH*scaleY,
			R:           px + textW,
			B:           py,
			CoordOrigin: CoordOriginTopLeft,
		},
	}}
}

// cadTextWidthEstimate 按字符宽度估算文本显示宽度（以字高为单位）：
// CJK/全角字符计 1.0，其余计 0.55（拉丁比例字体的粗略中值）。
func cadTextWidthEstimate(text string) float64 {
	width := 0.0
	for _, r := range text {
		if r > 0x2E7F { // CJK 统一表意区起点之后按全角计（含兼容区/扩展 A）
			width++
			continue
		}
		width += 0.55
	}
	if width < 1 {
		width = 1
	}
	return width
}

// detectCADFormat 识别 CAD 容器格式：DWG 魔数（文件头 6 字节版本串）
// 优先——二进制格式前缀唯一可靠；未命中再看 DXF 二进制哨兵与 ASCII
// 特征（组码 0 + SECTION 起始段，或 999 注释行）。三者皆不匹配返回
// 明确错误，由调用方拒绝而非猜测分发。
func detectCADFormat(data []byte) (cadFormat, error) {
	if len(data) >= 6 && isDWGVersionMagic(string(data[:6])) {
		return cadFormatDWG, nil
	}
	if bytes.HasPrefix(data, drawing.DxfBinaryMagic) {
		return cadFormatDXF, nil
	}
	if looksLikeASCIIDXF(data) {
		return cadFormatDXF, nil
	}
	return "", fmt.Errorf("cooldoc: 无法识别 CAD 格式：既非 DWG 版本串也非 DXF（ASCII/二进制）特征")
}

// isDWGVersionMagic 判断 6 字节文件头是否为 DWG 版本串：AC1002~AC1032
// 数字串覆盖 R2.5~R2018 全部主流容器（区间存在官方未使用的空洞，识别
// 从宽、解析从严）；更早版本为点分短串（AC1.2/AC1.40/AC1.50/AC2.10，
// 微 Cad 时代另有 MC0.0），串长不足 6 字节以 NUL 补齐，先剥离再前缀匹配。
func isDWGVersionMagic(head string) bool {
	if strings.HasPrefix(head, "AC10") {
		n, err := strconv.Atoi(head[2:6])
		return err == nil && n >= 1002 && n <= 1032
	}
	legacy := strings.TrimRight(head, "\x00")
	for _, prefix := range []string{"AC1.2", "AC1.4", "AC1.5", "AC2.1", "MC0.0"} {
		if strings.HasPrefix(legacy, prefix) {
			return true
		}
	}
	return false
}

// looksLikeASCIIDXF 判断字节流前部是否具备 ASCII DXF 特征：组码 0 行后
// 紧跟 SECTION 值行（任何 DXF 必以 SECTION 段起始），或出现 999 注释
// 组码行。只扫前 4KB/64 行，避免为明显非 DXF 的大文件做全文扫描；
// 先剥 UTF-8 BOM（部分工具导出 ASCII DXF 时带 BOM，会粘在首个组码
// 行行首导致匹配失败）。
func looksLikeASCIIDXF(data []byte) bool {
	head := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(head) > 4096 {
		head = head[:4096]
	}
	lines := strings.SplitN(string(head), "\n", 64)
	for i := 0; i+1 < len(lines); i++ {
		switch strings.TrimSpace(lines[i]) {
		case "0":
			if strings.TrimSpace(lines[i+1]) == "SECTION" {
				return true
			}
		case "999":
			return true
		}
	}
	return false
}

//go:embed assets/cad/cad.ttf.gz
var cadFont []byte

// 共享只读字体。不同画布各自创建字形缓存和绘制上下文。
var loadCADFont = sync.OnceValue(func() *opentype.Font {
	reader, err := gzip.NewReader(bytes.NewReader(cadFont))
	if err != nil {
		return nil
	}
	defer reader.Close()
	var data bytes.Buffer
	data.Grow(10 << 20)
	if _, err := data.ReadFrom(reader); err != nil {
		return nil
	}
	font, _ := opentype.Parse(data.Bytes())
	return font
})
