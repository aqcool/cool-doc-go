package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"testing"
)

func TestMemberValidation(t *testing.T) {
	for _, name := range []string{"../file", `a\..\b`, `C:\temp\doc.txt`, "/tmp/file", "\x00", "."} {
		if _, ok := memberPath(name); ok {
			t.Errorf("accepted %q", name)
		}
	}
	if n, ok := memberPath(`.\dir\doc.txt`); !ok || n != "dir/doc.txt" {
		t.Fatal(n)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"a.txt", "larger.txt", "ok.txt"} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	var got []Entry
	w := walker{ctx: t.Context(), left: 11, maxMember: 11, emit: func(e Entry) { got = append(got, e) }}
	w.visit(Entry{Name: "docs.zip", Source: "docs.zip", Data: buf.Bytes()}, 0)
	if len(got) != 3 || got[0].Err != nil || got[1].Err == nil || got[2].Err != nil || w.left != 0 {
		t.Fatal(got, w.left)
	}
	w.count = MaxEntries
	w.visit(Entry{Name: "docs.zip", Source: "docs.zip", Data: buf.Bytes()}, 0)
	if len(got) != 4 || got[3].Err == nil {
		t.Fatal("missing entry limit")
	}
}

func TestTarLink(t *testing.T) {
	var b bytes.Buffer
	z := tar.NewWriter(&b)
	if err := z.WriteHeader(&tar.Header{Name: "doc.txt", Typeflag: tar.TypeSymlink, Linkname: "outside.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	count := 0
	Walk(t.Context(), "x.tar", b.Bytes(), 1024, 1024, func(e Entry) {
		count++
		if e.Err == nil || e.Data != nil {
			t.Fatal("link followed")
		}
	})
	if count != 1 {
		t.Fatal(count)
	}
}
