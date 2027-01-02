package integration

import (
	"bytes"
	"math"
	"os"
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/testutil"
	"github.com/aqcool/cool-doc-go/internal/xps/xpstest"
)

func TestDocumentFileLimits(t *testing.T) {
	for _, name := range cooldoc.SupportedFormats() {
		ext := "." + name
		if _, err := cooldoc.ParseByExtWithOptions("sample"+ext, []byte("ab"), cooldoc.ParseOptions{MaxFileBytes: 1}); err == nil || !strings.Contains(err.Error(), "超过 1 字节") {
			t.Errorf("%s did not reject oversized input before parsing: %v", ext, err)
		}
	}
	if _, err := cooldoc.ParseByExtWithOptions("winmail.dat", []byte("ab"), cooldoc.ParseOptions{MaxFileBytes: 1}); err == nil || !strings.Contains(err.Error(), "TNEF") {
		t.Fatal(err)
	}
	for _, opts := range []cooldoc.ParseOptions{{MaxFileBytes: -1}, {MaxDecodedBytes: -1}, {MaxPartBytes: -1}, {MaxXLSXCells: -1}, {MaxCADPagePixels: -1}, {MaxImageBytes: -1}} {
		if _, err := cooldoc.ParseByExtWithOptions("x.txt", []byte("a"), opts); err == nil {
			t.Fatal("negative limit accepted")
		}
		if err := cooldoc.ParseBatch(t.Context(), nil, cooldoc.BatchOptions{ParseOptions: opts}, func(cooldoc.BatchResult) error { return nil }); err == nil {
			t.Fatal("negative batch limit accepted")
		}
	}
}

func TestDocumentRaisedLimit(t *testing.T) {
	data := bytes.Repeat([]byte(" "), (32<<20)+1)
	copy(data, "1\n00:00:00,000 --> 00:00:01,000\nhello\n\n")
	if _, err := cooldoc.ParseSubtitles(data); err == nil {
		t.Fatal("default limit ignored")
	}
	doc, err := cooldoc.ParseByExtWithOptions("a.srt", data, cooldoc.ParseOptions{MaxFileBytes: int64(len(data))})
	if err != nil || !strings.Contains(doc.Text(), "hello") {
		t.Fatalf("raised limit rejected valid subtitles: %v", err)
	}
	if _, err := cooldoc.ParseByExt("a.srt", data); err == nil {
		t.Fatal("per-call limit leaked")
	}
}

func TestDocumentPartLimits(t *testing.T) {
	ns := xpstest.XPS
	pkg := xpstest.Document(ns, xpstest.Page(ns, 200, 100, xpstest.Glyphs(10, 20, 14, "Hello", "")))
	xlsx := testutil.InventoryXLSX(t)
	if _, err := cooldoc.ParseByExtWithOptions("sample.xlsx", xlsx, cooldoc.ParseOptions{MaxXLSXCells: 1}); err == nil || !strings.Contains(err.Error(), "MaxXLSXCells") {
		t.Fatalf("expected XLSX cell limit error, got %v", err)
	}
	samples := map[string][]byte{
		"sample.xps":  pkg.Bytes(),
		"sample.vsdx": testutil.Zip(t, visioParts()),
		"sample.xlsx": xlsx,
		"strict.xlsx": mustMakeStrictOOXMLForTest(t, xlsx),
		"sample.pptx": testutil.PPTX(t),
	}
	for _, path := range []string{"../../examples/docx/sample.docx", "../../examples/epub/sample.epub", "../../examples/chm/sample.chm", "../../testdata/office/detail.odt"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		samples[path] = data
	}
	for name, data := range samples {
		t.Run(name, func(t *testing.T) {
			for _, opts := range []cooldoc.ParseOptions{{MaxPartBytes: 1}, {MaxDecodedBytes: 1}} {
				if _, err := cooldoc.ParseByExtWithOptions(name, data, opts); err == nil {
					t.Errorf("limit ignored: part=%d total=%d", opts.MaxPartBytes, opts.MaxDecodedBytes)
				}
			}
			_, err := cooldoc.ParseByExtWithOptions(name, data, cooldoc.ParseOptions{MaxFileBytes: int64(len(data)), MaxPartBytes: math.MaxInt64, MaxDecodedBytes: math.MaxInt64})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	glb := testutil.GLB(`{"asset":{"version":"2.0","generator":"test"}}`)
	if _, err := cooldoc.ParseByExtWithOptions("x.glb", glb, cooldoc.ParseOptions{MaxPartBytes: int64(len(glb) - 21)}); err == nil {
		t.Fatal("oversized JSON accepted")
	}
	if _, err := cooldoc.ParseByExtWithOptions("x.glb", glb, cooldoc.ParseOptions{MaxPartBytes: int64(len(glb) - 20)}); err != nil {
		t.Fatal(err)
	}
}

func TestBatchDocumentLimits(t *testing.T) {
	in := cooldoc.BatchInput{Name: "outer.zip", Data: batchZip(t, "a.txt", "long", "b.txt", "ok")}
	opts := cooldoc.BatchOptions{ParseOptions: cooldoc.ParseOptions{MaxFileBytes: 2}}
	var results []cooldoc.BatchResult
	err := cooldoc.ParseBatch(t.Context(), []cooldoc.BatchInput{in}, opts, func(r cooldoc.BatchResult) error { results = append(results, r); return nil })
	if err != nil || len(results) != 2 || results[0].Err == nil || results[1].Err != nil || results[1].Document.Text() != "ok" {
		t.Fatal(err, results)
	}
}

func TestEmbeddedImageLimits(t *testing.T) {
	const body = `<o:document xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0"><o:body><o:text><frame><image href="a.png"/></frame></o:text></o:body></o:document>`
	for name, data := range map[string][]byte{
		"a.odt":   testutil.Zip(t, map[string]string{"content.xml": body, "a.png": "ab"}),
		"a.fodt":  []byte(strings.Replace(body, `<image href="a.png"/>`, `<image><binary-data>YWI=</binary-data></image>`, 1)),
		"a.ipynb": []byte(`{"nbformat":4,"cells":[{"cell_type":"code","outputs":[{"data":{"image/png":"YWI="}}]}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := cooldoc.ParseByExtWithOptions(name, data, cooldoc.ParseOptions{MaxImageBytes: 1}); err == nil {
				t.Fatal("oversized image accepted")
			}
			doc, err := cooldoc.ParseByExtWithOptions(name, data, cooldoc.ParseOptions{MaxImageBytes: 2})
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
	in := cooldoc.BatchInput{Name: "images.zip", Data: batchZip(t, "a.svg", `<svg><text>plan</text></svg>`)}
	opts := cooldoc.BatchOptions{ParseOptions: cooldoc.ParseOptions{MaxImageBytes: 1}}
	var result cooldoc.BatchResult
	err := cooldoc.ParseBatch(t.Context(), []cooldoc.BatchInput{in}, opts, func(r cooldoc.BatchResult) error { result = r; return nil })
	if err != nil || result.Err != nil || result.Document == nil {
		t.Fatal(err, result.Err)
	}
	if blocks := result.Document.Blocks; len(blocks) != 1 || blocks[0].Text != "plan" {
		t.Fatalf("expected text only, got %+v", blocks)
	}
}
