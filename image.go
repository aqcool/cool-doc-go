// 图片解析保留原始字节的 data URI 和像素尺寸。
package cooldoc

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// defaultImageDPI 是图片未携带可解析物理分辨率时使用的屏幕基准 DPI。
const defaultImageDPI int64 = 72

// ParseImage 解析图片尺寸和资源。
func ParseImage(data []byte) (*Document, error) { return ParseImageWithOptions(data, PDFOptions{}) }

// ParseImageWithOptions 在图片后追加可选的 OCR 结果。
func ParseImageWithOptions(data []byte, opt PDFOptions) (*Document, error) {
	ext := detectImageExt(data)
	if ext == "" {
		return nil, fmt.Errorf("cooldoc: 不支持的图片格式（仅支持 PNG/JPEG/BMP/WEBP）")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 无法读取图片尺寸: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("cooldoc: 图片尺寸无效: %dx%d", config.Width, config.Height)
	}
	mimeType := ooxmlMediaMime(ext)
	if opt.MIMEType == "" {
		opt.MIMEType = mimeType
	}
	doc := NewDocument()
	doc.Pages = []Page{{Width: float64(config.Width), Height: float64(config.Height)}}
	doc.add(Block{Type: BlockImage, URI: imageToDataURI(ext, data), Regions: []Region{{Page: 1, Box: &[4]float32{0, 0, 1, 1}}}})
	if !hasOCRHook(opt) {
		return doc, nil
	}
	ocrText, ok := runOCR(opt, OCRRequest{PageNo: 1, Data: data})
	if !ok {
		return doc, nil
	}
	doc.appendImageOCR(ocrText)
	return doc, nil
}

func (doc *Document) appendImageOCR(ocrText string) {
	if sub, err := ParseMarkdown([]byte(ocrText)); err == nil {
		for i := range sub.Blocks {
			sub.Blocks[i].Regions = []Region{{Page: 1}}
		}
		doc.appendSection(sub)
	}
}

// imageToDataURI 把图片字节编码为 data URI（输入字节本已在内存，
// 不做 maxMediaDataURIBytes 上限保护；空字节返回空串）。
func imageToDataURI(ext string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	return "data:" + ooxmlMediaMime(ext) + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// detectImageExt 按魔数识别图片格式并返回规范扩展名（".png"/".jpg"/
// ".bmp"/".webp"）；无法识别返回空串。
func detectImageExt(data []byte) string {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")):
		return ".png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return ".bmp"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp"
	}
	return ""
}
