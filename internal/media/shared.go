package media

import (
	"cmp"
	"encoding/base64"
	"strings"
)

const DefaultMaxImageBytes = 8 << 20

func ImageByteLimit(limit int64) int64 {
	return cmp.Or(limit, DefaultMaxImageBytes)
}

// 按 Base64 编码前的字节数判断是否内嵌。
func DataURI(mimeType string, data []byte, limit int64) string {
	if len(data) == 0 || int64(len(data)) > ImageByteLimit(limit) {
		return ""
	}
	var b strings.Builder
	b.Grow(len("data:;base64,") + len(mimeType) + base64.StdEncoding.EncodedLen(len(data)))
	b.WriteString("data:")
	b.WriteString(mimeType)
	b.WriteString(";base64,")
	enc := base64.NewEncoder(base64.StdEncoding, &b)
	_, _ = enc.Write(data)
	_ = enc.Close()
	return b.String()
}

// MIME OOXML 媒体文件扩展名 → MIME 类型；未知扩展名回退
// application/octet-stream。ext 允许带或不带前导点，大小写不敏感。
func MIME(ext string) string {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "bmp":
		return "image/bmp"
	case "webp":
		return "image/webp"
	case "tif", "tiff":
		return "image/tiff"
	case "svg":
		return "image/svg+xml"
	case "emf":
		return "image/emf"
	case "wmf":
		return "image/wmf"
	default:
		return "application/octet-stream"
	}
}

// DefaultImageDPI 是图片未携带可解析物理分辨率时使用的屏幕基准 DPI。
const DefaultImageDPI int64 = 72
