// Package archive expands documents in archive order without writing members to disk.
package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
)

const (
	MaxEntries = 10000
	MaxDepth   = 3
)

func Supported(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".zip", ".tar", ".gz", ".tgz":
		return true
	}
	return false
}

type Entry struct {
	Source, Name string
	Data         []byte
	Err          error
}

type walker struct {
	emitted   int
	ctx       context.Context
	emit      func(Entry)
	maxMember int64
	left      int64
	count     int
}

func (w *walker) report(e Entry) {
	w.emitted++
	w.emit(e)
}

// Walk shares both limits across nested archives. A bad entry is reported in place.
func Walk(ctx context.Context, name string, data []byte, maxMember, maxArchive int64, emit func(Entry)) {
	w := walker{ctx: ctx, emit: emit, maxMember: maxMember, left: maxArchive}
	w.visit(Entry{Source: name, Name: name, Data: data}, 0)
}

func (w *walker) visit(e Entry, depth int) {
	if w.ctx.Err() != nil {
		return
	}
	if e.Err != nil || !Supported(e.Name) {
		w.report(e)
		return
	}
	before := w.emitted
	if depth >= MaxDepth {
		e.Err = fmt.Errorf("压缩包嵌套超过 %d 层", MaxDepth)
	} else {
		switch strings.ToLower(path.Ext(e.Name)) {
		case ".zip":
			e.Err = w.zip(e, depth+1)
		case ".tar":
			e.Err = w.tar(e, depth+1, depth == 0)
		case ".gz", ".tgz":
			e.Err = w.gzip(e, depth+1)
		}
	}
	if e.Err == nil && before == w.emitted && w.ctx.Err() == nil {
		e.Err = fmt.Errorf("空压缩包")
	}
	if e.Err != nil {
		e.Data = nil
		w.report(e)
	}
}

func (w *walker) member(parent, name string, seen map[string]bool) (Entry, bool) {
	n, ok := memberPath(name)
	e := Entry{Source: parent + "!/" + n, Name: n}
	if !ok {
		e.Source = parent
		e.Err = fmt.Errorf("不安全的成员路径 %.200q", name)
	} else if seen[n] {
		e.Err = fmt.Errorf("重复成员路径")
	} else {
		seen[n] = true
		return e, true
	}
	w.report(e)
	return e, false
}

func (w *walker) zip(e Entry, depth int) error {
	z, err := zip.NewReader(bytes.NewReader(e.Data), int64(len(e.Data)))
	if err != nil {
		return err
	}
	if len(z.File) > MaxEntries-w.count {
		return fmt.Errorf("ZIP 成员数超限")
	}
	if err := overlapping(z.File); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range z.File {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		w.count++
		if w.count > MaxEntries {
			return fmt.Errorf("ZIP 成员数超限")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		item, ok := w.member(e.Source, zipName(f.Name, f.Extra), seen)
		if !ok {
			continue
		}
		switch {
		case !f.Mode().IsRegular() || f.Flags&1 != 0:
			item.Err = fmt.Errorf("不读取链接、特殊文件或加密成员")
		case f.UncompressedSize64 > uint64(w.maxMember):
			item.Err = fmt.Errorf("ZIP 成员展开超过 %d 字节", w.maxMember)
		case f.UncompressedSize64 > uint64(w.left):
			item.Err = fmt.Errorf("ZIP 成员超过归档剩余额度 %d 字节", w.left)
		default:
			r, err := f.Open()
			if err != nil {
				item.Err = err
			} else {
				item.Data, item.Err = io.ReadAll(io.LimitReader(r, min(int64(f.UncompressedSize64), math.MaxInt64-1)+1))
				r.Close()
				w.left -= int64(len(item.Data))
				if w.left < 0 {
					return fmt.Errorf("ZIP 解压总量超限")
				}
				if item.Err == nil && uint64(len(item.Data)) != f.UncompressedSize64 {
					item.Err = fmt.Errorf("ZIP 成员长度错误")
				}
			}
		}
		w.visit(item, depth)
	}
	return nil
}

func (w *walker) tar(e Entry, depth int, charge bool) error {
	if len(e.Data) < 512 {
		return fmt.Errorf("TAR 文件截断")
	}
	r := bytes.NewReader(e.Data)
	tr := tar.NewReader(r)
	seen := map[string]bool{}
	for {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		w.count++
		if w.count > MaxEntries {
			return fmt.Errorf("TAR 成员数超限")
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		item, ok := w.member(e.Source, h.Name, seen)
		if !ok {
			continue
		}
		if h.Typeflag != tar.TypeReg || sparse(h) {
			item.Err = fmt.Errorf("不读取链接、稀疏文件或特殊文件")
		} else if h.Size < 0 || h.Size > int64(r.Len()) {
			return fmt.Errorf("TAR 成员长度错误")
		} else if h.Size > w.maxMember {
			item.Err = fmt.Errorf("TAR 成员超过 %d 字节", w.maxMember)
		} else if charge && h.Size > w.left {
			item.Err = fmt.Errorf("TAR 成员超过归档剩余额度 %d 字节", w.left)
		} else {
			// 嵌套 TAR 和 TGZ 在外层展开时已经计入额度。
			if charge {
				w.left -= h.Size
			}
			// 普通 TAR 成员复用已有缓冲区。限制容量，避免解析器 append 覆盖下一个成员。
			start := len(e.Data) - r.Len()
			end := start + int(h.Size)
			item.Data = e.Data[start:end:end]
		}
		w.visit(item, depth)
	}
}

func (w *walker) gzip(e Entry, depth int) error {
	r, err := gzip.NewReader(bytes.NewReader(e.Data))
	if err != nil {
		return err
	}
	defer r.Close()
	name := innerName(e.Name, r.Name)
	lower := strings.ToLower(e.Name)
	asTar := strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") || strings.EqualFold(path.Ext(name), ".tar")
	limit := w.left
	memberLimit := !asTar && w.maxMember < limit
	if memberLimit {
		limit = w.maxMember
	}
	data, err := io.ReadAll(io.LimitReader(r, min(limit, math.MaxInt64-1)+1))
	w.left = max(0, w.left-int64(len(data)))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		if memberLimit {
			return fmt.Errorf("GZIP 成员展开超过 %d 字节", limit)
		}
		return fmt.Errorf("GZIP 展开超过归档剩余额度 %d 字节", limit)
	}
	if asTar {
		e.Data = data
		return w.tar(e, depth, false)
	}
	w.count++
	if w.count > MaxEntries {
		return fmt.Errorf("GZIP 成员数超限")
	}
	w.visit(Entry{Source: e.Source + "!/" + name, Name: name, Data: data}, depth)
	return nil
}
