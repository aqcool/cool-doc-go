package office

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/grid"
)

const odOffice = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"

type odReader struct {
	inObject             bool
	doc                  *layout.Document
	pkg                  *xmlPackage
	room                 *core.TextBudget
	page, cells          int
	media, maxImageBytes int64
}

func (options Options) ParseODF(data []byte, want string) (*layout.Document, error) {
	d := &odReader{doc: layout.NewDocument(), media: 64 << 20, maxImageBytes: media.ImageByteLimit(options.MaxImageBytes)}
	_, d.room = core.WithTextBudgetFor(context.Background(), core.Limits{MaxTextBytes: 64 << 20}, int64(len(data)))
	defer d.room.Close()
	if bytes.HasPrefix(data, []byte("PK")) {
		pkg, err := openXMLPackage(data, cmp.Or(options.MaxDecodedBytes, 128<<20), options.MaxPartBytes)
		if err != nil {
			return nil, err
		}
		d.pkg = pkg
		data, err = pkg.read("content.xml", cmp.Or(options.MaxPartBytes, 48<<20))
		if err != nil {
			return nil, err
		}
	}
	root, err := readXML(data)
	if err != nil {
		return nil, err
	}
	body := root.child("body")
	if root.space != odOffice || (root.name != "document-content" && root.name != "document") || body == nil || body.space != odOffice {
		return nil, fmt.Errorf("cooldoc: 缺少 OpenDocument 正文")
	}
	for _, e := range body.children {
		if e.space != odOffice {
			continue
		}
		if want != "" && e.name != want {
			return nil, fmt.Errorf("cooldoc: OpenDocument 内容类型 %q 与扩展名不符", e.name)
		}
		switch e.name {
		case "text":
			if err := d.walk(e, 0, ""); err != nil {
				return nil, err
			}
		case "spreadsheet", "presentation", "drawing":
			sheet := e.name == "spreadsheet"
			hidden := make(map[string]bool)
			if sheet {
				layout.MarkWorkbook(d.doc)
				if styles := root.child("automatic-styles"); styles != nil {
					for _, style := range styles.children {
						if props := style.child("table-properties"); props != nil {
							display := props.attr("display")
							hidden[style.attr("name")] = display == "false" || display == "0"
						}
					}
				}
			}
			for _, p := range e.children {
				if (sheet && p.name != "table") || (!sheet && p.name != "page") {
					continue
				}
				d.page++
				if d.page > 4096 {
					return nil, fmt.Errorf("cooldoc: OpenDocument 页数超限")
				}
				d.doc.Pages = append(d.doc.Pages, layout.Page{Name: p.attr("name"), Hidden: hidden[p.attr("style-name")]})
				if sheet {
					if err := d.table(p, true, layout.BlockTable); err != nil {
						return nil, err
					}
				} else if err := d.walk(p, 0, ""); err != nil {
					return nil, err
				}
			}
		default:
			continue
		}
		return d.doc, nil
	}
	return nil, fmt.Errorf("cooldoc: 不支持的 OpenDocument 正文")
}

func (d *odReader) add(b layout.Block) {
	if d.page > 0 && len(b.Regions) == 0 {
		b.Regions = []layout.Region{{Page: d.page}}
	}
	layout.Add(d.doc, b)
}

func (d *odReader) walk(e *xmlElement, level int, kind layout.BlockType) error {
	switch e.name {
	case "", "tracked-changes", "deletion", "scripts", "forms", "page-thumbnail", "annotation-end", "event-listeners":
		return nil
	case "list":
		level++
	case "list-header":
		level = 0
	case "notes", "annotation":
		kind = layout.BlockNote
	case "frame", "custom-shape":
		if e.attr("class") == "title" {
			kind = layout.BlockHeading
		}
	case "table":
		if kind == layout.BlockChart {
			return d.table(e, false, layout.BlockChart)
		}
		return d.table(e, false, layout.BlockTable)
	case "chart":
		if table := e.child("table"); table != nil {
			return d.table(table, false, layout.BlockChart)
		}
		kind = layout.BlockChart
	case "image":
		return d.image(e)
	case "document", "document-content":
		if body := e.child("body"); body != nil {
			return d.walk(body, level, kind)
		}
		return nil
	case "object":
		if d.inObject {
			return nil
		}
		d.inObject = true
		defer func() { d.inObject = false }()
		if d.pkg != nil && e.attr("href") != "" {
			ref, err := url.Parse(e.attr("href"))
			if err != nil || ref.IsAbs() || ref.Host != "" {
				return nil
			}
			name := path.Join(ref.Path, "content.xml")
			if d.pkg.files[name] != nil {
				raw, err := d.pkg.read(name, cmp.Or(d.pkg.maxPart, 2<<20))
				if err != nil {
					return err
				}
				obj, err := readXML(raw)
				if err != nil {
					return err
				}
				if body := obj.child("body"); body != nil && body.child("chart") != nil {
					return d.walk(body.child("chart"), 0, layout.BlockChart)
				}
			}
		}
	case "p", "h":
		text, err := odText(e)
		if err != nil {
			return err
		}
		if strings.TrimSpace(text) != "" {
			b := layout.Block{Text: text, Type: kind}
			switch {
			case kind == layout.BlockNote:
			case e.name == "h" || kind == layout.BlockHeading:
				b.Type = layout.BlockHeading
				b.Level = int(max(1, min(64, xmlAttrInt(e.attrs, "outline-level", 1))))
			case level > 0:
				b.Type, b.Level = layout.BlockList, level
			default:
				b.Type = layout.BlockText
			}
			if !d.room.Take(core.BlockCost + len(text)) {
				return fmt.Errorf("cooldoc: OpenDocument 文本超限")
			}
			d.add(b)
		}
		return d.inlineObjects(e)
	}
	if e.name == "frame" {
		if table := e.child("table"); table != nil {
			return d.table(table, false, layout.BlockTable)
		}
		if e.child("image") != nil {
			for _, child := range e.children {
				if child.name == "object" {
					if err := d.walk(child, 0, ""); err != nil {
						return err
					}
				}
			}
			for _, child := range e.children {
				if child.name != "image" {
					continue
				}
				n := len(d.doc.Blocks)
				if err := d.image(child); err != nil {
					return err
				}
				if len(d.doc.Blocks) > n {
					break
				}
			}
			return nil
		}
	}

	for _, c := range e.children {
		if err := d.walk(c, level, kind); err != nil {
			return err
		}
	}
	return nil
}

func (d *odReader) inlineObjects(e *xmlElement) error {
	for _, c := range e.children {
		switch c.name {
		case "note":
			if body := c.child("note-body"); body != nil {
				if err := d.walk(body, 0, layout.BlockNote); err != nil {
					return err
				}
			}
		case "frame", "image", "annotation":
			if err := d.walk(c, 0, ""); err != nil {
				return err
			}
		case "span", "a":
			if err := d.inlineObjects(c); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *odReader) image(e *xmlElement) error {
	limit := min(d.maxImageBytes, d.media)
	var data []byte
	var err error
	if child := e.child("binary-data"); child != nil {
		s := strings.Join(strings.Fields(child.content()), "")
		// DecodedLen 包含末尾填充，最多多算两个字节。
		if int64(base64.StdEncoding.DecodedLen(len(s))) > limit+2 {
			return fmt.Errorf("cooldoc: 内嵌图片过大")
		}
		data, err = base64.StdEncoding.DecodeString(s)
	} else if d.pkg != nil {
		ref, parseErr := url.Parse(e.attr("href"))
		if parseErr != nil || ref.IsAbs() || ref.Host != "" {
			return nil
		}
		name := path.Clean(ref.Path)
		if d.pkg.files[name] == nil {
			return nil
		}
		data, err = d.pkg.read(name, limit)
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("cooldoc: OpenDocument 图片超限")
	}
	d.media -= int64(len(data))
	mime := http.DetectContentType(data)
	if len(data) >= 44 && string(data[40:44]) == " EMF" {
		mime = "image/emf"
	} else if mime == "application/octet-stream" || strings.HasPrefix(mime, "text/") {
		mime = media.MIME(path.Ext(e.attr("href")))
	}
	d.add(layout.Block{Type: layout.BlockImage, URI: media.DataURI(mime, data, limit)})
	return nil
}

func odCount(e *xmlElement, name string, limit int) (int, error) {
	raw := e.attr(name)
	if raw == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > limit {
		return 0, fmt.Errorf("cooldoc: 无效的 OpenDocument %s", name)
	}
	return n, nil
}

func odText(e *xmlElement) (string, error) {
	var s strings.Builder
	var walk func(*xmlElement) error
	walk = func(n *xmlElement) error {
		switch n.name {
		case "":
			s.WriteString(n.text)
		case "line-break":
			s.WriteByte('\n')
		case "tab":
			s.WriteByte('\t')
		case "s":
			count, err := odCount(n, "c", 65536)
			if err != nil {
				return err
			}
			s.WriteString(strings.Repeat(" ", count))
		case "page-number", "frame", "annotation", "binary-data", "note-body", "image", "deletion":
			return nil
		default:
			for _, c := range n.children {
				if err := walk(c); err != nil {
					return err
				}
			}
		}
		if s.Len() > 8<<20 {
			return fmt.Errorf("cooldoc: OpenDocument 段落过长")
		}
		return nil
	}
	if err := walk(e); err != nil {
		return "", err
	}
	return s.String(), nil
}

func odCell(e *xmlElement) (string, error) {
	var paras []string
	size := 0
	var walk func(*xmlElement) error
	walk = func(n *xmlElement) error {
		switch n.name {
		case "p", "h":
			text, err := odText(n)
			if err != nil {
				return err
			}
			size += len(text) + 1
			if size > 8<<20 {
				return fmt.Errorf("cooldoc: OpenDocument 单元格过长")
			}
			paras = append(paras, text)
		case "list", "list-item", "list-header", "table-cell":
			for _, c := range n.children {
				if err := walk(c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(e); err != nil {
		return "", err
	}
	if text := strings.Join(paras, "\n"); text != "" {
		return text, nil
	}
	for _, key := range []string{"string-value", "date-value", "time-value", "boolean-value", "value"} {
		if v := e.attr(key); v != "" {
			return v, nil
		}
	}
	if f := e.attr("formula"); f != "" {
		if _, v, ok := strings.Cut(f, ":="); ok {
			return "=" + v, nil
		}
		return f, nil
	}
	return "", nil
}

// Calc 会把尾部上百万个空行编码为一个重复项。只展开有内容的单元格。
func (d *odReader) table(root *xmlElement, sheet bool, kind layout.BlockType) error {
	const maxRows = 1 << 20
	g := grid.Sheet{Room: d.room}
	var height, width, headers int
	var expanded int64
	var walk func(*xmlElement, bool) error
	walk = func(e *xmlElement, header bool) error {
		switch e.name {
		case "shapes":
			return d.walk(e, 0, "")
		case "table", "table-row-group", "table-rows", "table-header-rows":
			for _, c := range e.children {
				if err := walk(c, header || e.name == "table-header-rows"); err != nil {
					return err
				}
			}
			return nil
		case "table-row":
		default:
			return nil
		}
		n, err := odCount(e, "number-rows-repeated", maxRows)
		if err != nil {
			return err
		}
		if height+n > maxRows {
			return fmt.Errorf("cooldoc: OpenDocument 行数超限")
		}
		if header {
			headers += n
		}
		col := 0
		for _, cell := range e.children {
			if cell.name != "table-cell" && cell.name != "covered-table-cell" {
				continue
			}
			count, err := odCount(cell, "number-columns-repeated", grid.MaxCols)
			if err != nil {
				return err
			}
			start := col
			col += count
			if col > grid.MaxCols {
				return fmt.Errorf("cooldoc: OpenDocument 列数超限")
			}
			if cell.name == "covered-table-cell" {
				continue
			}
			value, err := odCell(cell)
			if err != nil {
				return err
			}
			h, err := odCount(cell, "number-rows-spanned", maxRows)
			if err != nil {
				return err
			}
			w, err := odCount(cell, "number-columns-spanned", grid.MaxCols)
			if err != nil {
				return err
			}
			if value == "" && (sheet || h == 1 && w == 1) {
				continue
			}
			if height+n+h-1 > maxRows || col+w-1 > grid.MaxCols || (h > 1 && n > 1) || (w > 1 && count > 1) {
				return fmt.Errorf("cooldoc: 无效的 OpenDocument 合并区域")
			}
			if n > (1000000-d.cells)/count {
				return fmt.Errorf("cooldoc: OpenDocument 单元格超限")
			}
			d.cells += count * n
			expanded += int64(len(value)) * int64(count*n)
			if expanded > d.room.Left() {
				return fmt.Errorf("cooldoc: OpenDocument 重复内容超限")
			}
			for y := height; y < height+n; y++ {
				for x := start; x < col; x++ {
					g.Cells = append(g.Cells, grid.Cell{Row: int32(y), Col: int32(x), Text: value})
					if h > 1 || w > 1 {
						g.Merges = append(g.Merges, grid.Rect{R0: int32(y), C0: int32(x), R1: int32(y + h - 1), C1: int32(x + w - 1)})
					}
				}
			}
		}
		width = max(width, col)
		height += n
		return nil
	}
	if err := walk(root, false); err != nil {
		return err
	}
	if len(g.Cells) == 0 {
		return nil
	}
	if !sheet {
		if width == 0 || height > 1000000/width || !d.room.Take(core.BlockCost+height*(core.RowCost+core.CellCost*width)) {
			return fmt.Errorf("cooldoc: OpenDocument 表格过大")
		}
		t := &layout.Table{Rows: make([][]string, height), HeaderRows: headers}
		for i := range t.Rows {
			t.Rows[i] = make([]string, width)
		}
		for _, c := range g.Cells {
			if !d.room.Take(len(c.Text)) {
				return fmt.Errorf("cooldoc: 表格内容超限")
			}
			t.Rows[c.Row][c.Col] = c.Text
		}
		for _, m := range g.Merges {
			if !layout.AddMerge(t, int(m.R0), int(m.C0), int(m.R1-m.R0+1), int(m.C1-m.C0+1)) {
				return fmt.Errorf("cooldoc: 合并范围越界")
			}
		}
		d.add(layout.Block{Type: kind, Table: t})
		return nil
	}
	g.Unsorted = true
	g.Order()
	parts := g.Regions(nil)
	if g.Cut != "" {
		return fmt.Errorf("cooldoc: %s", g.Cut)
	}
	for _, item := range parts {
		b, _, err := officeBlock(&item.Block)
		if err != nil {
			return err
		}
		b.Table.HeaderRows = min(len(b.Table.Rows), max(0, headers-int(item.Row)))
		b.Regions = []layout.Region{{Page: d.page, Range: layout.SheetRange(int(item.Col), int(item.Row), int(item.C1)+1, int(item.R1)+1)}}
		d.add(b)
	}
	return nil
}
