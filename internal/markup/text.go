package markup

import (
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// SanitizeText 去除无效 UTF-8 和控制字符，保留换行、回车和制表符。
func SanitizeText(text string) string {
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	return strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return -1
		}
		return r
	}, text)
}

func PlainText(data []byte) string {
	return SanitizeText(strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF")))
}

// ParseText 保留整段文本，空输入返回零个块。
func ParseText(data []byte) (*layout.Document, error) {
	doc := layout.NewDocument()
	if text := PlainText(data); text != "" {
		layout.Add(doc, layout.Block{Type: layout.BlockText, Text: text})
	}
	return doc, nil
}
