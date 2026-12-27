package cooldoc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"sync"

	"golang.org/x/image/font/opentype"
)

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
