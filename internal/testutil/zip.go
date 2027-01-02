package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"sort"
	"testing"
)

// NewZipWriter 创建测试用 zip 写入器。
func NewZipWriter(t testing.TB, buf *bytes.Buffer) *zip.Writer {
	t.Helper()
	return zip.NewWriter(buf)
}

// WriteZipEntry 向 zip 写入单个文件条目。
func WriteZipEntry(t testing.TB, zw *zip.Writer, name, content string) {
	t.Helper()
	f, err := zw.Create(name)
	if err != nil {
		t.Fatalf("create zip entry %s: %v", name, err)
	}
	if _, err := f.Write([]byte(content)); err != nil {
		t.Fatalf("write zip entry %s: %v", name, err)
	}
}

// CloseZipWriter 关闭 zip 写入器。
func CloseZipWriter(t testing.TB, zw *zip.Writer) {
	t.Helper()
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
}

// Zip 把任意条目打包为 zip（二进制内容以 string 携带），
// 条目名排序保证产物稳定。
func Zip(t testing.TB, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := NewZipWriter(t, &buf)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		WriteZipEntry(t, zw, name, entries[name])
	}
	CloseZipWriter(t, zw)
	return buf.Bytes()
}

// PNG 是可解码的 1×1 PNG 图片样例，用于同时验证魔数与尺寸提取。
var PNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
