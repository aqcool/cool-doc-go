package cooldoc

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
	"time"

	"github.com/aqcool/cool-doc-go/internal/xps/xpstest"
)

func batchZip(t *testing.T, pairs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := newZipWriterForTest(t, &b)
	for i := 0; i < len(pairs); i += 2 {
		writeZipEntryForTest(t, z, pairs[i], pairs[i+1])
	}
	closeZipWriterForTest(t, z)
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
	zip := batchZip(t, "b.vsdx", string(mustZipEntriesForTest(t, visioParts())), "a.oxps", string(oxps), "inner.tgz", string(tgz))
	inputs := []BatchInput{{Name: "outer.ZIP", Data: zip}, {Name: "x.tar", Data: buf.Bytes()}, {Name: "x.tar.gz", Data: tgz}, {Name: "hi.txt.gz", Data: batchGzip(t, []byte("你好"))}, {Path: "testdata/office/detail.rtf"}}
	want := []string{"outer.ZIP!/b.vsdx", "outer.ZIP!/a.oxps", "outer.ZIP!/inner.tgz!/dir/订单.tsv", "outer.ZIP!/inner.tgz!/top.md", "x.tar!/dir/订单.tsv", "x.tar!/top.md", "x.tar.gz!/dir/订单.tsv", "x.tar.gz!/top.md", "hi.txt.gz!/hi.txt", "testdata/office/detail.rtf"}
	var baseline []string
	for _, workers := range []int{1, 4, 0} {
		var names, outputs []string
		err := ParseBatch(t.Context(), inputs, BatchOptions{Workers: workers, Markdown: workers != 1}, func(r BatchResult) error {
			if r.Err != nil {
				return r.Err
			}
			names = append(names, r.Source)
			if workers == 1 {
				checkDocument(t, r.Source, r.Document)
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
	check := func(opts BatchOptions, in []BatchInput, want ...bool) {
		t.Helper()
		var ok []bool
		err := ParseBatch(t.Context(), in, opts, func(r BatchResult) error {
			ok = append(ok, r.Err == nil)
			return nil
		})
		if err != nil || !slices.Equal(ok, want) {
			t.Fatalf("%s: success=%v, want %v, err=%v", in[0].Name, ok, want, err)
		}
	}
	files := []BatchInput{{Name: "file.txt", Data: data}, {Path: path}}
	check(BatchOptions{MaxInputBytes: 3}, files, false, false)
	check(BatchOptions{MaxInputBytes: 4}, files, true, true)
	check(BatchOptions{MaxInputBytes: math.MaxInt64}, files, true, true)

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
	for _, in := range []BatchInput{{Name: "a.zip", Data: zip}, {Name: "a.tar", Data: buf.Bytes()}} {
		check(BatchOptions{MaxMemberBytes: 3}, []BatchInput{in}, false, false)
		check(BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: 7}, []BatchInput{in, in}, true, false, true, false)
		check(BatchOptions{MaxArchiveBytes: 8}, []BatchInput{in}, true, true)
	}
	gz := []BatchInput{{Name: "a.txt.gz", Data: batchGzip(t, data)}}
	check(BatchOptions{MaxMemberBytes: 3}, gz, false)
	check(BatchOptions{MaxArchiveBytes: 3}, gz, false)
	check(BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: 4}, gz, true)
	tgz := []BatchInput{{Name: "a.tgz", Data: batchGzip(t, buf.Bytes())}}
	check(BatchOptions{MaxMemberBytes: 3}, tgz, false, false)
	check(BatchOptions{MaxMemberBytes: 4, MaxArchiveBytes: int64(buf.Len())}, tgz, true, true)
	nested := []BatchInput{{Name: "outer.zip", Data: batchZip(t, "inner.zip", string(zip), "end.txt", "x")}}
	check(BatchOptions{MaxArchiveBytes: int64(len(zip)) + 7}, nested, true, false, true)

	for _, opts := range []BatchOptions{{MaxInputBytes: -1}, {MaxMemberBytes: -1}, {MaxArchiveBytes: -1}} {
		if err := ParseBatch(t.Context(), files, opts, func(BatchResult) error {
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
	inputs := []BatchInput{
		{Name: "a.zip", Data: batchZip(t, "../evil.txt", "no", "/tmp/no.txt", "no", "bad.xps", "bad", "ok.txt", "ok", "ok.txt", "no", "unknown.xxx", "no")},
		{Name: "bad.zip", Data: nested}, {Name: "bad.txt.gz", Data: broken}, {Name: "empty.tar", Data: make([]byte, 1024)}, {Path: "testdata/office/missing.rtf"}, {Name: "after.txt", Data: []byte("last")}}
	var good []string
	count := 0
	err := ParseBatch(t.Context(), inputs, BatchOptions{Workers: 3}, func(r BatchResult) error {
		if r.Err != nil {
			count++
		} else {
			good = append(good, strings.TrimSpace(r.Document.Text()))
		}
		return nil
	})
	if err != nil || count != 9 || !slices.Equal(good, []string{"ok", "last"}) {
		t.Fatalf("%v %d %v", err, count, good)
	}
}

func TestBatchParallelOrder(t *testing.T) {
	second := make(chan struct{})
	hook := func(req OCRRequest) (string, error) {
		if req.Filename == "first.png" {
			select {
			case <-second:
			case <-time.After(3 * time.Second):
				t.Error("no parallelism")
			}
		} else {
			close(second)
		}
		return req.Filename, nil
	}
	opts := BatchOptions{Workers: 2, ParseOptions: ParseOptions{OCRHook: hook}}
	var names []string
	err := ParseBatch(t.Context(), []BatchInput{{Name: "first.png", Data: minimalPNG}, {Name: "second.png", Data: minimalPNG}}, opts, func(r BatchResult) error { names = append(names, r.Source); return r.Err })
	if err != nil || !slices.Equal(names, []string{"first.png", "second.png"}) {
		t.Fatal(err, names)
	}
}

func TestBatchStop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	inputs := []BatchInput{{Name: "one.zip", Data: batchZip(t, "1.txt", "A", "2.txt", "B", "3.txt", "C", "4.txt", "D")}}
	stop := errors.New("stop")
	calls := 0
	emit := func(r BatchResult) error { calls++; return stop }
	if err := ParseBatch(ctx, inputs, BatchOptions{Workers: 2}, emit); !errors.Is(err, stop) || calls != 1 {
		t.Fatal(err, calls)
	}
	if err := ParseBatch(ctx, inputs, BatchOptions{Workers: 33}, emit); err == nil {
		t.Fatal("worker limit")
	}
	cancel()
	if err := ParseBatch(ctx, inputs, BatchOptions{}, emit); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
}
