package media

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// ParseImage 解析图片尺寸和资源。
func ParseImage(data []byte) (*layout.Document, error) {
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
	doc := layout.NewDocument()
	doc.Pages = []layout.Page{{Width: float64(config.Width), Height: float64(config.Height)}}
	layout.Add(doc, layout.Block{Type: layout.BlockImage, URI: imageToDataURI(ext, data), Regions: []layout.Region{{Page: 1, Box: &[4]float32{0, 0, 1, 1}}}})
	return doc, nil
}

// 独立图片是文档本身，只受输入文件大小限制。
func imageToDataURI(ext string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	return "data:" + MIME(ext) + ";base64," + base64.StdEncoding.EncodeToString(data)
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
