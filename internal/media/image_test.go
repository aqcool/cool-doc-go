package media_test

import (
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
)

func TestParseImageKeepsStructuredPicture(t *testing.T) {
	doc, err := cooldoc.ParseImage(testutil.PNG)
	if err != nil {
		t.Fatalf("ParseImage: %v", err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Type != cooldoc.BlockImage || !strings.HasPrefix(doc.Blocks[0].URI, "data:image/png;base64,") || *doc.Blocks[0].Regions[0].Box != ([4]float32{0, 0, 1, 1}) {
		t.Fatalf("image: %+v", doc.Blocks)
	}
	testutil.CheckDocument(t, "png", (*layout.Document)(doc))
	if page := doc.Pages[0]; page.Width != 1 || page.Height != 1 {
		t.Fatalf("page metadata wrong: %+v", doc.Pages)
	}
}

// TestParseImageRejectsUnknownFormat 验证非图片字节与全部魔数分支：
// PNG/JPEG/BMP/WEBP 接受，其余拒绝。
func TestParseImageRejectsUnknownFormat(t *testing.T) {
	if _, err := cooldoc.ParseImage([]byte("hello world")); err == nil ||
		!strings.Contains(err.Error(), "不支持的图片格式") {
		t.Fatalf("unknown format should be rejected, got %v", err)
	}
	// 各格式魔数均被识别（此处仅断言不再报"格式不支持"）
	samples := map[string][]byte{
		"png":  {0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'},
		"jpg":  {0xFF, 0xD8, 0xFF, 0xE0},
		"bmp":  {'B', 'M'},
		"webp": {'R', 'I', 'F', 'F', 0, 0, 0, 0, 'W', 'E', 'B', 'P'},
	}
	for name, sample := range samples {
		_, err := cooldoc.ParseImage(sample)
		if err != nil && strings.Contains(err.Error(), "不支持的图片格式") {
			t.Fatalf("%s sample should pass magic detection, got %v", name, err)
		}
	}
}

// TestParseByExtImage 验证 ParseByExt 对图片扩展名的注册。
func TestParseByExtImage(t *testing.T) {
	for _, name := range []string{"a.png", "b.JPG", "c.jpeg", "d.bmp", "e.webp"} {
		doc, err := cooldoc.ParseByExt(name, testutil.PNG)
		if err != nil || len(doc.Blocks) != 1 || doc.Blocks[0].Type != cooldoc.BlockImage {
			t.Fatalf("%s should dispatch to ParseImage, got doc=%+v err=%v", name, doc, err)
		}
	}
}
