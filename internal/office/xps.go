package office

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/xps"
)

func (options Options) ParseXPS(data []byte) (*layout.Document, error) {
	src, err := xps.Open(bytes.NewReader(data), int64(len(data)), xps.Limits{MaxDecodedBytes: cmp.Or(options.MaxDecodedBytes, 256<<20), MaxPartBytes: options.MaxPartBytes})
	if err != nil {
		return nil, fmt.Errorf("cooldoc: XPS: %w", err)
	}
	stats := src.XMLCuts()
	if len(src.Pages) == 0 || src.SequenceDamaged || src.DocsMissing+src.DocsDamaged+src.DocsCut+src.PagesCut != 0 || stats.Cuts() > 0 {
		return nil, fmt.Errorf("cooldoc: XPS 页面序列无效或超限")
	}
	doc := layout.NewDocument()
	var worker xps.Worker
	left := 64 << 20
	for i := range src.Pages {
		var info xps.PageInfo
		out := xps.Output{Left: left}
		if err := src.ReadPage(i, &out, &worker, &info); err != nil {
			return nil, fmt.Errorf("XPS 第 %d 页: %w", i+1, err)
		}
		if out.Err != nil {
			return nil, fmt.Errorf("XPS 第 %d 页: %w", i+1, out.Err)
		}
		if info.Spent || info.Width <= 0 || info.Height <= 0 || info.Width > 1e9 || info.Height > 1e9 || info.XMLCuts.Cuts() > 0 || info.MarksCut+info.CellsCut != 0 {
			return nil, fmt.Errorf("cooldoc: XPS 第 %d 页无效或超限", i+1)
		}
		page := layout.Page{Width: info.Width, Height: info.Height}
		doc.Pages = append(doc.Pages, page)
		if err := appendXPSPage(doc, src, page, &out, info.Marks, media.ImageByteLimit(options.MaxImageBytes)); err != nil {
			return nil, fmt.Errorf("XPS 第 %d 页: %w", i+1, err)
		}
		left = out.Left
	}
	return doc, nil
}

func appendXPSPage(doc *layout.Document, src *xps.Document, page layout.Page, out *xps.Output, marks *xps.Marks, maxImageBytes int64) error {
	mark := func(p xps.Piece) xps.Mark {
		if marks != nil && p.Mark >= 0 {
			return marks.Marks[p.Mark]
		}
		return xps.Mark{Cell: -1, Rank: math.MaxInt32}
	}
	if marks != nil {
		slices.SortStableFunc(out.Pieces, func(a, b xps.Piece) int { return int(mark(a).Rank - mark(b).Rank) })
	}
	tables := map[int32]*layout.Table{}
	cells := map[int32]*strings.Builder{}
	var line strings.Builder
	var box [4]float64
	var last xps.Piece
	var kind layout.BlockType
	add := func(b layout.Block, coords [4]float64, hidden bool) {
		b.Regions = []layout.Region{{Page: len(doc.Pages), Box: layout.NormalizedBox(page, coords[0], coords[1], coords[2], coords[3])}}
		layout.Add(doc, b)
		if hidden {
			layout.SetStyle(doc, doc.Blocks[len(doc.Blocks)-1].ID, layout.BlockStyle{Layer: layout.LayerInvisible})
		}
	}
	flush := func() {
		if text := strings.TrimSpace(line.String()); text != "" {
			add(layout.Block{Type: kind, Text: text}, box, last.Hidden)
		}
		line.Reset()
	}
	for _, p := range out.Pieces {
		m := mark(p)
		if p.Image != "" {
			flush()
			data, n, err := src.ImageData(p.Image, min(int64(out.Left), maxImageBytes))
			if err != nil {
				return err
			}
			if len(data) == 0 || n > int64(out.Left) {
				return fmt.Errorf("XPS 图片为空或超限")
			}
			uri := media.DataURI(src.Image(p.Image).MIME, data, maxImageBytes)
			out.Left -= len(uri)
			if uri == "" || out.Left < 0 {
				return fmt.Errorf("XPS 图片超限")
			}
			add(layout.Block{Type: layout.BlockImage, URI: uri}, p.Box, p.Hidden)
			if p.Text != "" {
				add(layout.Block{Type: layout.BlockCaption, Text: p.Text, TargetID: doc.Blocks[len(doc.Blocks)-1].ID}, p.Box, p.Hidden)
			}
			continue
		}
		if m.Cell >= 0 {
			flush()
			c := marks.Cells[m.Cell]
			t := tables[c.Table]
			if t == nil {
				g := marks.Tables[c.Table]
				cost := int64(g.Rows) * (24 + 16*int64(g.Cols))
				if cost > int64(out.Left) || g.Cols < 1 || g.Rows < 1 {
					return fmt.Errorf("XPS 表格超限")
				}
				out.Left -= int(cost)
				t = &layout.Table{Rows: make([][]string, g.Rows)}
				for i := range t.Rows {
					t.Rows[i] = make([]string, g.Cols)
				}
				tables[c.Table] = t
				add(layout.Block{Type: layout.BlockTable, Table: t}, [4]float64{}, false)
			}
			v := cells[m.Cell]
			if v == nil {
				v = &strings.Builder{}
				cells[m.Cell] = v
			}
			if v.Len()+len(p.Text) > 1<<20 {
				return fmt.Errorf("XPS 单元格过长")
			}
			if v.Len() != 0 && !strings.HasSuffix(v.String(), " ") && !strings.HasPrefix(p.Text, " ") {
				v.WriteByte(' ')
			}
			v.WriteString(p.Text)
			t.Rows[c.Row][c.Col] = v.String()
			continue
		}
		k := layout.BlockText
		switch {
		case m.Kind == xps.FragmentHeader:
			k = layout.BlockHeader
		case m.Kind == xps.FragmentFooter:
			k = layout.BlockFooter
		case m.Item > 0:
			k = layout.BlockList
		}
		// 同行相邻字形可能因字体切换被拆开，重叠或分栏时保留各自的块。
		b := p.Box
		h := b[3] - b[1]
		gap := b[0] - box[2]
		previous := mark(last)
		sameGroup := kind == k && p.Hidden == last.Hidden && previous.Para == m.Para && previous.Item == m.Item
		sameLine := h > 0 && math.Abs(b[3]-box[3]) <= 0.2*h && gap >= -0.1*h && gap <= 1.5*h
		if line.Len() > 0 && (!sameGroup || !sameLine) {
			flush()
		}
		if line.Len() == 0 {
			box = b
			kind = k
		} else {
			if gap > 0.16*h && !strings.HasSuffix(line.String(), " ") && !strings.HasPrefix(p.Text, " ") {
				line.WriteByte(' ')
			}
			box = [4]float64{min(box[0], b[0]), min(box[1], b[1]), max(box[2], b[2]), max(box[3], b[3])}
		}
		line.WriteString(p.Text)
		last = p
	}
	flush()
	if marks != nil {
		for _, c := range marks.Cells {
			if t := tables[c.Table]; t != nil && (c.Rows > 1 || c.Cols > 1) && !layout.AddMerge(t, int(c.Row), int(c.Col), int(c.Rows), int(c.Cols)) {
				return fmt.Errorf("XPS 合并范围越界")
			}
		}
	}
	return nil
}
