package cooldoc

import (
	"bytes"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/xps/xpstest"
)

func TestDocumentFileLimits(t *testing.T) {
	for ext := range inputFormats {
		if _, err := ParseByExtWithOptions("sample"+ext, []byte("ab"), ParseOptions{MaxFileBytes: 1}); err == nil || !strings.Contains(err.Error(), "超过 1 字节") {
			t.Errorf("%s did not reject oversized input before parsing: %v", ext, err)
		}
	}
	if _, err := ParseByExtWithOptions("winmail.dat", []byte("ab"), ParseOptions{MaxFileBytes: 1}); err == nil || !strings.Contains(err.Error(), "TNEF") {
		t.Fatal(err)
	}
	for _, opts := range []ParseOptions{{MaxFileBytes: -1}, {MaxDecodedBytes: -1}, {MaxPartBytes: -1}, {MaxXLSXCells: -1}, {MaxCADPagePixels: -1}, {MaxImageBytes: -1}} {
		if _, err := ParseByExtWithOptions("x.txt", []byte("a"), opts); err == nil {
			t.Fatal("negative limit accepted")
		}
		if err := ParseBatch(t.Context(), nil, BatchOptions{ParseOptions: opts}, func(BatchResult) error { return nil }); err == nil {
			t.Fatal("negative batch limit accepted")
		}
	}
}

func TestDocumentRaisedLimit(t *testing.T) {
	data := bytes.Repeat([]byte(" "), (32<<20)+1)
	copy(data, "1\n00:00:00,000 --> 00:00:01,000\nhello\n\n")
	if _, err := ParseSubtitles(data); err == nil {
		t.Fatal("default limit ignored")
	}
	doc, err := ParseByExtWithOptions("a.srt", data, ParseOptions{MaxFileBytes: int64(len(data))})
	if err != nil || !strings.Contains(doc.Text(), "hello") {
		t.Fatalf("raised limit rejected valid subtitles: %v", err)
	}
	if _, err := ParseByExt("a.srt", data); err == nil {
		t.Fatal("per-call limit leaked")
	}
}

func TestDocumentPartLimits(t *testing.T) {
	ns := xpstest.XPS
	pkg := xpstest.Document(ns, xpstest.Page(ns, 200, 100, xpstest.Glyphs(10, 20, 14, "Hello", "")))
	xlsx := buildExampleXLSX(t)
	samples := map[string][]byte{
		"sample.xps":  pkg.Bytes(),
		"sample.vsdx": mustZipEntriesForTest(t, visioParts()),
		"sample.xlsx": xlsx,
		"strict.xlsx": mustMakeStrictOOXMLForTest(t, xlsx),
		"sample.pptx": buildTestPPTX(t),
	}
	for _, path := range []string{"examples/docx/sample.docx", "examples/epub/sample.epub", "examples/chm/sample.chm", "testdata/office/detail.odt"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		samples[path] = data
	}
	for name, data := range samples {
		t.Run(name, func(t *testing.T) {
			for _, opts := range []ParseOptions{{MaxPartBytes: 1}, {MaxDecodedBytes: 1}} {
				if _, err := ParseByExtWithOptions(name, data, opts); err == nil {
					t.Errorf("limit ignored: part=%d total=%d", opts.MaxPartBytes, opts.MaxDecodedBytes)
				}
			}
			_, err := ParseByExtWithOptions(name, data, ParseOptions{MaxFileBytes: int64(len(data)), MaxPartBytes: math.MaxInt64, MaxDecodedBytes: math.MaxInt64})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	glb := glbTestData(`{"asset":{"version":"2.0","generator":"test"}}`)
	if _, err := ParseByExtWithOptions("x.glb", glb, ParseOptions{MaxPartBytes: int64(len(glb) - 21)}); err == nil {
		t.Fatal("oversized JSON accepted")
	}
	if _, err := ParseByExtWithOptions("x.glb", glb, ParseOptions{MaxPartBytes: int64(len(glb) - 20)}); err != nil {
		t.Fatal(err)
	}
}

func TestBatchDocumentLimits(t *testing.T) {
	in := BatchInput{Name: "outer.zip", Data: batchZip(t, "a.txt", "long", "b.txt", "ok")}
	opts := BatchOptions{ParseOptions: ParseOptions{MaxFileBytes: 2}}
	var results []BatchResult
	err := ParseBatch(t.Context(), []BatchInput{in}, opts, func(r BatchResult) error { results = append(results, r); return nil })
	if err != nil || len(results) != 2 || results[0].Err == nil || results[1].Err != nil || results[1].Document.Text() != "ok" {
		t.Fatal(err, results)
	}
}

func TestEmbeddedImageLimits(t *testing.T) {
	const body = `<o:document xmlns:o="` + odOffice + `"><o:body><o:text><frame><image href="a.png"/></frame></o:text></o:body></o:document>`
	for name, data := range map[string][]byte{
		"a.odt":   mustZipEntriesForTest(t, map[string]string{"content.xml": body, "a.png": "ab"}),
		"a.fodt":  []byte(strings.Replace(body, `<image href="a.png"/>`, `<image><binary-data>YWI=</binary-data></image>`, 1)),
		"a.ipynb": []byte(`{"nbformat":4,"cells":[{"cell_type":"code","outputs":[{"data":{"image/png":"YWI="}}]}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseByExtWithOptions(name, data, ParseOptions{MaxImageBytes: 1}); err == nil {
				t.Fatal("oversized image accepted")
			}
			doc, err := ParseByExtWithOptions(name, data, ParseOptions{MaxImageBytes: 2})
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Blocks) != 1 || !strings.HasSuffix(doc.Blocks[0].URI, ",YWI=") {
				t.Fatalf("image missing at exact limit: %+v", doc.Blocks)
			}
		})
	}
}

func TestBatchSVGImageLimit(t *testing.T) {
	in := BatchInput{Name: "images.zip", Data: batchZip(t, "a.svg", `<svg><text>plan</text></svg>`)}
	opts := BatchOptions{ParseOptions: ParseOptions{MaxImageBytes: 1}}
	var result BatchResult
	err := ParseBatch(t.Context(), []BatchInput{in}, opts, func(r BatchResult) error { result = r; return nil })
	if err != nil || result.Err != nil || result.Document == nil {
		t.Fatal(err, result.Err)
	}
	if blocks := result.Document.Blocks; len(blocks) != 1 || blocks[0].Text != "plan" {
		t.Fatalf("expected text only, got %+v", blocks)
	}
}
