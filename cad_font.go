package cooldoc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

//go:embed assets/cad/cad.ttf.gz
var cadFont []byte

// go-cad 只接受文件路径，每次解析的所有图框共用一个私有临时文件。
func cadFontPath() (string, func()) {
	if r, err := gzip.NewReader(bytes.NewReader(cadFont)); err == nil {
		defer r.Close()
		if f, err := os.CreateTemp("", "cool-doc-cad-*.ttf"); err == nil {
			remove := func() { os.Remove(f.Name()) }
			_, err := io.Copy(f, r)
			if closeErr := f.Close(); err == nil && closeErr == nil {
				return f.Name(), remove
			}
			remove()
		}
	}

	// 临时目录不可写时补充 go-cad 已有的 Linux 字体探测。
	var path string
	switch runtime.GOOS {
	case "darwin":
		path = "/System/Library/Fonts/Supplemental/Arial Unicode.ttf"
	case "windows":
		if dir := os.Getenv("WINDIR"); dir != "" {
			path = filepath.Join(dir, "Fonts", "msyh.ttc")
		}
	}
	return path, func() {}
}
