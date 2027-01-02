// svg_test.go 验证 SVG 输入解析：文本提取顺序、危险内容消毒、尺寸解析、
// 纯图形 SVG 的预览与 ParseByExt 注册。
package media_test

import (
	"encoding/base64"
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
)

// sampleSVGText 常规带文本 SVG：标题、描述与两段 text（含 tspan）。
const sampleSVGText = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
  <title>季度产量图</title>
  <desc>2026 年第三季度各月产量对比</desc>
  <rect x="10" y="20" width="380" height="260" fill="#f5f5f5"/>
  <text x="20" y="50" font-size="14">一月产量 <tspan font-weight="bold">1200</tspan> 件</text>
  <text x="20" y="80" font-size="14">二月产量 1500 件</text>
</svg>`

// sampleSVGMalicious 恶意 SVG：script 脚本、foreignObject 内嵌 HTML、
// onload 事件属性与外部 href 引用。
const sampleSVGMalicious = `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" onload="alert(1)">
  <script>alert('xss')</script>
  <image href="https://evil.example.com/track.png" x="0" y="0" width="10" height="10"/>
  <a xlink:href="https://evil.example.com"><text x="1" y="10">外链文字</text></a>
  <foreignObject width="50" height="50"><body onload="steal()"><div>html</div></body></foreignObject>
  <text x="1" y="90">正常文字</text>
</svg>`

// sampleSVGPureGraphic 纯图形 SVG：无任何 text/title/desc。
const sampleSVGPureGraphic = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100">
  <circle cx="50" cy="50" r="40" fill="red"/>
</svg>`

// TestParseSVGExtractsTextInOrder 验证文本条目按 title → desc → text 顺序
// 生成，tspan 字符并入所在 text，页尺寸取 width/height。
func TestParseSVGExtractsTextInOrder(t *testing.T) {
	doc, err := cooldoc.ParseSVG([]byte(sampleSVGText))
	if err != nil {
		t.Fatalf("ParseSVG: %v", err)
	}
	want := []struct {
		label cooldoc.BlockType
		text  string
	}{
		{cooldoc.BlockTitle, "季度产量图"},
		{cooldoc.BlockCaption, "2026 年第三季度各月产量对比"},
		{cooldoc.BlockText, "一月产量 1200 件"},
		{cooldoc.BlockText, "二月产量 1500 件"},
	}
	testutil.CheckDocument(t, "svg", (*layout.Document)(doc))
	if len(doc.Blocks) != len(want)+1 || doc.Blocks[1].TargetID != doc.Blocks[len(want)].ID || doc.Blocks[len(want)].Type != cooldoc.BlockImage {
		t.Fatalf("texts = %+v", doc.Blocks)
	}
	for i, expect := range want {
		if doc.Blocks[i].Type != expect.label || doc.Blocks[i].Text != expect.text {
			t.Fatalf("texts[%d] = {%s %q}, want {%s %q}", i,
				doc.Blocks[i].Type, doc.Blocks[i].Text, expect.label, expect.text)
		}
	}
	page := doc.Pages[0]
	if page.Width != 400 || page.Height != 300 {
		t.Fatalf("page size wrong: %+v", page)
	}
}

// TestParseSVGPictureKeepsSanitizedCopy 验证 pictureNode 携带净化后 SVG 的
// data URI，且危险内容不出现在任何产出字段。
func TestParseSVGPictureKeepsSanitizedCopy(t *testing.T) {
	doc, err := cooldoc.ParseSVG([]byte(sampleSVGMalicious))
	if err != nil {
		t.Fatalf("ParseSVG: %v", err)
	}
	if testutil.CountBlocks(doc.Blocks, cooldoc.BlockImage) != 1 {
		t.Fatalf("picture missing: %+v", doc.Blocks)
	}
	image := doc.Blocks[len(doc.Blocks)-1]
	if !strings.HasPrefix(image.URI, "data:image/svg+xml;base64,") {
		t.Fatalf("image metadata wrong: %+v", image)
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(image.URI, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatalf("data URI not base64: %v", err)
	}
	clean := string(payload)
	for _, banned := range []string{"<script", "foreignObject", "onload", "evil.example.com", "alert"} {
		if strings.Contains(clean, banned) {
			t.Fatalf("sanitized copy still contains %q: %s", banned, clean)
		}
	}
	// 正常文字保留：<a> 元素合法（仅剥离其外部 xlink:href），包裹的文字不丢
	if !strings.Contains(clean, "正常文字") {
		t.Fatalf("sanitized copy lost normal text: %s", clean)
	}
	var sawNormal, sawLinked bool
	for _, txt := range doc.Blocks {
		switch txt.Text {
		case "正常文字":
			sawNormal = true
		case "外链文字":
			sawLinked = true
		}
	}
	if !sawNormal || !sawLinked {
		t.Fatalf("texts lost legal content: normal=%v linked=%v texts=%+v", sawNormal, sawLinked, doc.Blocks)
	}
}

// TestParseSVGRejectsNonSVGRoot 验证根元素不是 <svg> 与非 XML 输入被拒绝。
func TestParseSVGRejectsNonSVGRoot(t *testing.T) {
	for name, data := range map[string]string{
		"html root": `<html><body>x</body></html>`,
		"not xml":   "plain text",
		"empty":     "",
	} {
		if _, err := cooldoc.ParseSVG([]byte(data)); err == nil {
			t.Fatalf("%s should be rejected", name)
		}
	}
}

// TestParseSVGSizeFallback 验证尺寸解析：viewBox 回退与默认尺寸。
func TestParseSVGSizeFallback(t *testing.T) {
	doc, err := cooldoc.ParseSVG([]byte(sampleSVGPureGraphic))
	if err != nil {
		t.Fatalf("ParseSVG: %v", err)
	}
	if page := doc.Pages[0]; page.Width != 200 || page.Height != 100 {
		t.Fatalf("viewBox fallback size wrong: %+v", page)
	}
	doc, err = cooldoc.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	if err != nil {
		t.Fatalf("ParseSVG: %v", err)
	}
	if page := doc.Pages[0]; page.Width != 300 || page.Height != 150 {
		t.Fatalf("default size wrong: %+v", page)
	}
	// 单位换算：pt → px
	doc, err = cooldoc.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="72pt" height="1in"/>`))
	if err != nil {
		t.Fatalf("ParseSVG: %v", err)
	}
	if page := doc.Pages[0]; page.Width != 96 || page.Height != 96 {
		t.Fatalf("unit conversion wrong: %+v", page)
	}
}

func TestParseSVGPureGraphic(t *testing.T) {
	doc, err := cooldoc.ParseSVG([]byte(sampleSVGPureGraphic))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Type != cooldoc.BlockImage || !strings.HasPrefix(doc.Blocks[0].URI, "data:image/svg+xml;base64,") || doc.Text() != "" {
		t.Fatal("纯图形 SVG 应仅返回图片")
	}
}

// TestParseByExtSVG 验证 ParseByExt 的 SVG 路由。
func TestParseByExtSVG(t *testing.T) {
	doc, err := cooldoc.ParseByExt("demo.svg", []byte(sampleSVGText))
	if err != nil {
		t.Fatalf("ParseByExt: %v", err)
	}
	if !strings.Contains(doc.Text(), "季度产量图") {
		t.Fatal("missing SVG text")
	}
	// content_list 派生包含 text 与 picture 项
	items := cooldoc.ToContentList(doc, cooldoc.SourceGolight)
	var sawText, sawPicture bool
	for _, item := range items {
		switch item.Type {
		case cooldoc.ItemTypeText:
			if strings.Contains(item.Text, "季度产量图") {
				sawText = true
			}
		case cooldoc.ItemTypeImage:
			sawPicture = true
		}
	}
	if !sawText || !sawPicture {
		t.Fatalf("content list wrong: text=%v picture=%v items=%+v", sawText, sawPicture, items)
	}
}
