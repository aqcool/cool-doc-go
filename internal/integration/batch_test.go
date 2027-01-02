package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
	"github.com/aqcool/cool-doc-go/internal/xps/xpstest"
)

func batchZip(t *testing.T, pairs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := testutil.NewZipWriter(t, &b)
	for i := 0; i < len(pairs); i += 2 {
		testutil.WriteZipEntry(t, z, pairs[i], pairs[i+1])
	}
	testutil.CloseZipWriter(t, z)
	return b.Bytes()
}
func batchGzip(t *testing.T, data []byte) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestBatchArchives(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range []string{"./dir/订单.tsv", "top.md"} {
		data := "A\tA\n001\t001"
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(data)), Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	tgz := batchGzip(t, buf.Bytes())
	ns := xpstest.OpenXPS
	oxps := xpstest.Document(ns, xpstest.Page(ns, 200, 100, xpstest.Glyphs(10, 20, 14, "OpenXPS", ""))).Bytes()
	zip := batchZip(t, "b.vsdx", string(testutil.Zip(t, visioParts())), "a.oxps", string(oxps), "inner.tgz", string(tgz))
	inputs := []cooldoc.BatchInput{{Name: "outer.ZIP", Data: zip}, {Name: "x.tar", Data: buf.Bytes()}, {Name: "x.tar.gz", Data: tgz}, {Name: "hi.txt.gz", Data: batchGzip(t, []byte("你好"))}, {Path: "../../testdata/office/detail.rtf"}}
	want := []string{"outer.ZIP!/b.vsdx", "outer.ZIP!/a.oxps", "outer.ZIP!/inner.tgz!/dir/订单.tsv", "outer.ZIP!/inner.tgz!/top.md", "x.tar!/dir/订单.tsv", "x.tar!/top.md", "x.tar.gz!/dir/订单.tsv", "x.tar.gz!/top.md", "hi.txt.gz!/hi.txt", "../../testdata/office/detail.rtf"}
	var baseline []string
	for _, workers := range []int{1, 4, 0} {
		var names, outputs []string
		err := cooldoc.ParseBatch(t.Context(), inputs, cooldoc.BatchOptions{Workers: workers, Markdown: workers != 1}, func(r cooldoc.BatchResult) error {
			if r.Err != nil {
				return r.Err
			}
			names = append(names, r.Source)
			if workers == 1 {
				testutil.CheckDocument(t, r.Source, (*layout.Document)(r.Document))
				outputs = append(outputs, r.Document.ToMarkdown())
			} else {
				if r.Document != nil {
					t.Fatal("Markdown should release document")
				}
				outputs = append(outputs, r.Markdown)
			}
			return nil
		})
		if err != nil || !slices.Equal(names, want) {
			t.Fatalf("workers=%d %v %v", workers, names, err)
		}
		if workers == 1 {
			baseline = outputs
		}
		if !slices.Equal(outputs, baseline) || !strings.Contains(outputs[2], "| 001 | 001 |") || !strings.Contains(outputs[8], "你好") {
			t.Fatal(outputs)
		}
	}
}

func TestBatchSizeLimits(t *testing.T) {
	data := []byte("abcd")
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(opts cooldoc.BatchOptions, in []cooldoc.BatchInput, want ...bool) {
		t.Helper()
		var ok []bool
		err := cooldoc.ParseBatch(t.Context(), in, opts, func(r cooldoc.BatchResult) error {
			ok = append(ok, r.Err == nil)
			return nil
		})
		if err != nil || !slices.Equal(ok, want) {
			t.Fatalf("%s: success=%v, want %v, err=%v", in[0].Name, ok, want, err)
		}
	}
	files := []cooldoc.BatchInput{{Name: "file.txt", Data: data}, {Path: path}}
	check(cooldoc.BatchOptions{MaxInputBytes: 3}, files, false, false)
	check(cooldoc.BatchOptions{MaxInputBytes: 4}, files, true, true)
	check(cooldoc.BatchOptions{MaxInputBytes: math.MaxInt64}, files, true, true)

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zip := batchZip(t, "a.txt", string(data), "b.txt", string(data))
	for _, in := range []cooldoc.BatchInput{{Name: "a.zip", Data: zip}, {Name: "a.tar", Data: buf.Bytes()}} {
		check(cooldoc.BatchOptions{MaxMemberBytes: 3}, []cooldoc.BatchInput{in}, false, false)
		check(cooldoc.BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: 7}, []cooldoc.BatchInput{in, in}, true, false, true, false)
		check(cooldoc.BatchOptions{MaxArchiveBytes: 8}, []cooldoc.BatchInput{in}, true, true)
	}
	gz := []cooldoc.BatchInput{{Name: "a.txt.gz", Data: batchGzip(t, data)}}
	check(cooldoc.BatchOptions{MaxMemberBytes: 3}, gz, false)
	check(cooldoc.BatchOptions{MaxArchiveBytes: 3}, gz, false)
	check(cooldoc.BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: 4}, gz, true)
	tgz := []cooldoc.BatchInput{{Name: "a.tgz", Data: batchGzip(t, buf.Bytes())}}
	check(cooldoc.BatchOptions{MaxMemberBytes: 3}, tgz, false, false)
	check(cooldoc.BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: int64(buf.Len())}, tgz, true, true)
	nested := []cooldoc.BatchInput{{Name: "outer.zip", Data: batchZip(t, "inner.zip", string(zip), "end.txt", "x")}}
	check(cooldoc.BatchOptions{MaxArchiveBytes: int64(len(zip)) + 7}, nested, true, false, true)

	for _, opts := range []cooldoc.BatchOptions{{MaxInputBytes: -1}, {MaxMemberBytes: -1}, {MaxArchiveBytes: -1}} {
		if err := cooldoc.ParseBatch(t.Context(), files, opts, func(cooldoc.BatchResult) error {
			t.Fatal("invalid options must fail before dispatch")
			return nil
		}); err == nil {
			t.Fatal("accepted negative limit")
		}
	}
}

func TestBatchFailures(t *testing.T) {
	nested := []byte("data")
	for range 4 {
		nested = batchZip(t, "file.zip", string(nested))
	}
	broken := batchGzip(t, []byte("wrong checksum"))
	broken[len(broken)-5] ^= 1
	inputs := []cooldoc.BatchInput{
		{Name: "a.zip", Data: batchZip(t, "../evil.txt", "no", "/tmp/no.txt", "no", "bad.xps", "bad", "scan.pdf", "%PDF-1.7", "ok.txt", "ok", "ok.txt", "no", "unknown.xxx", "no")},
		{Name: "bad.zip", Data: nested}, {Name: "bad.txt.gz", Data: broken}, {Name: "empty.tar", Data: make([]byte, 1024)}, {Path: "../../testdata/office/missing.rtf"}, {Name: "after.txt", Data: []byte("last")}}
	var good []string
	count := 0
	err := cooldoc.ParseBatch(t.Context(), inputs, cooldoc.BatchOptions{Workers: 3}, func(r cooldoc.BatchResult) error {
		if r.Err != nil {
			count++
		} else {
			good = append(good, strings.TrimSpace(r.Document.Text()))
		}
		return nil
	})
	if err != nil || count != 10 || !slices.Equal(good, []string{"ok", "last"}) {
		t.Fatalf("%v %d %v", err, count, good)
	}
}

func TestBatchParallelOrder(t *testing.T) {
	opts := cooldoc.BatchOptions{Workers: 2}
	var names []string
	err := cooldoc.ParseBatch(t.Context(), []cooldoc.BatchInput{{Name: "first.xlsx", Data: testutil.InventoryXLSX(t)}, {Name: "second.png", Data: testutil.PNG}}, opts, func(r cooldoc.BatchResult) error { names = append(names, r.Source); return r.Err })
	if err != nil || !slices.Equal(names, []string{"first.xlsx", "second.png"}) {
		t.Fatal(err, names)
	}
}

func TestBatchStop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	inputs := []cooldoc.BatchInput{{Name: "one.zip", Data: batchZip(t, "1.txt", "A", "2.txt", "B", "3.txt", "C", "4.txt", "D")}}
	stop := errors.New("stop")
	calls := 0
	emit := func(r cooldoc.BatchResult) error { calls++; return stop }
	if err := cooldoc.ParseBatch(ctx, inputs, cooldoc.BatchOptions{Workers: 2}, emit); !errors.Is(err, stop) || calls != 1 {
		t.Fatal(err, calls)
	}
	if err := cooldoc.ParseBatch(ctx, inputs, cooldoc.BatchOptions{Workers: 33}, emit); err == nil {
		t.Fatal("worker limit")
	}
	cancel()
	if err := cooldoc.ParseBatch(ctx, inputs, cooldoc.BatchOptions{}, emit); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
}
