package cooldoc

import "strings"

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
