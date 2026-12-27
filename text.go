package cooldoc

import (
	"strings"
	"unicode/utf8"
)

// sanitizeText 去除无效 UTF-8 和控制字符，保留换行、回车和制表符。
func sanitizeText(text string) string {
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

func plainText(data []byte) string {
	return sanitizeText(strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF")))
}

// ParseText 保留整段文本，空输入返回零个块。
func ParseText(data []byte) (*Document, error) {
	doc := NewDocument()
	if text := plainText(data); text != "" {
		doc.add(Block{Type: BlockText, Text: text})
	}
	return doc, nil
}
