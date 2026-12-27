package cooldoc

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/xuri/excelize/v2"
)

// NewDocument 返回可直接写入布局块的空文档。
func NewDocument() *Document { return &Document{Blocks: []Block{}} }

func (d *Document) add(b Block) {
	if b.ID == "" {
		b.ID = "b" + strconv.Itoa(len(d.Blocks)+1)
	}
	d.Blocks = append(d.Blocks, b)
}

// Text 按阅读顺序拼接可检索的文字。
func (d *Document) Text() string { return JoinItemTexts(ToContentList(d, "")) }

// ParseDocument 只读统一布局，拒绝把其他 JSON 静默读成空文档。
func ParseDocument(data []byte) (*Document, error) {
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// UnmarshalJSON 校验布局块和关联关系，失败时保留原文档。
func (d *Document) UnmarshalJSON(data []byte) error {
	type layout Document
	var v layout
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&v); err != nil {
		return err
	}
	if v.Blocks == nil {
		return fmt.Errorf("document: blocks 必须为数组")
	}
	ids := make(map[string]bool, len(v.Blocks))
	for i, b := range v.Blocks {
		if b.ID == "" || ids[b.ID] || b.Type == "" {
			return fmt.Errorf("blocks[%d]: 缺少类型或 ID 无效", i)
		}
		if err := b.validate(len(v.Pages)); err != nil {
			return err
		}
		ids[b.ID] = true
	}
	for _, b := range v.Blocks {
		for _, id := range []string{b.TargetID, b.ContinuedFrom} {
			if id != "" && (!ids[id] || id == b.ID) {
				return fmt.Errorf("block %s: 无效关联 %s", b.ID, id)
			}
		}
	}
	*d = Document(v)
	return nil
}

func (b Block) validate(pageCount int) error {
	switch b.Type {
	case BlockTitle, BlockHeading, BlockText, BlockList, BlockTable, BlockImage, BlockChart, BlockCaption,
		BlockFormula, BlockCode, BlockHeader, BlockFooter, BlockFootnote, BlockPageNumber, BlockNote, BlockSeal:
	default:
		return fmt.Errorf("block %s: 未知类型 %q", b.ID, b.Type)
	}
	if b.Confidence != nil && (*b.Confidence < 0 || *b.Confidence > 1) {
		return fmt.Errorf("block %s: confidence 越界", b.ID)
	}
	for _, r := range b.Regions {
		if r.Page < 1 || pageCount > 0 && r.Page > pageCount {
			return fmt.Errorf("block %s: 页码越界", b.ID)
		}
		if box := r.Box; box != nil && (box[0] < 0 || box[1] < 0 || box[0] > box[2] || box[1] > box[3] || box[2] > 1 || box[3] > 1) {
			return fmt.Errorf("block %s: box 越界", b.ID)
		}
	}
	if t := b.Table; t != nil {
		if t.HeaderRows < 0 || t.HeaderRows > len(t.Rows) {
			return fmt.Errorf("block %s: 表头行数无效", b.ID)
		}
		for _, m := range t.Merges {
			r, c, h, w := m[0], m[1], m[2], m[3]
			if r < 0 || c < 0 || h < 1 || w < 1 || r > len(t.Rows)-h || c > len(t.Rows[r])-w {
				return fmt.Errorf("block %s: 合并范围越界", b.ID)
			}
		}
	}
	return nil
}

// appendSection 直接拼接电子书章节，重排局部 ID，保留表格、图片和说明。
func (d *Document) appendSection(part *Document) {
	ids := make(map[string]string, len(part.Blocks))
	for i, b := range part.Blocks {
		ids[b.ID] = "b" + strconv.Itoa(len(d.Blocks)+i+1)
	}
	for _, b := range part.Blocks {
		style := part.style(b)
		b.ID, b.TargetID, b.ContinuedFrom = ids[b.ID], ids[b.TargetID], ids[b.ContinuedFrom]
		d.add(b)
		d.setStyle(b.ID, style)
	}
}

func finishLayout(src *layoutBuilder, err error) (*Document, error) {
	if err != nil {
		return nil, err
	}
	return src.document(), nil
}

func sheetRange(l, t, r, b int) string {
	if l < 0 || t < 0 || r <= l || b <= t {
		return ""
	}
	start, err := excelize.CoordinatesToCellName(l+1, t+1)
	if err != nil {
		return ""
	}
	end, err := excelize.CoordinatesToCellName(r, b)
	if err != nil {
		return ""
	}
	if start == end {
		return start
	}
	return start + ":" + end
}

func normalizedBox(page Page, left, top, right, bottom float64) *[4]float32 {
	if page.Width <= 0 || page.Height <= 0 {
		return nil
	}
	unit := func(x float64) float32 { return float32(max(0, min(1, x))) }
	box := [4]float32{unit(left / page.Width), unit(top / page.Height), unit(right / page.Width), unit(bottom / page.Height)}
	if box[0] < box[2] && box[1] < box[3] {
		return &box
	}
	return nil
}

func (s *layoutBuilder) regions(prov []sourcePosition) []Region {
	var out []Region
	for _, p := range prov {
		if p.PageNo < 1 {
			continue
		}
		r := Region{Page: int(p.PageNo)}
		if box := p.BBox; box != nil && r.Page <= len(s.Pages) {
			page := s.Pages[r.Page-1]
			l, right := min(box.L, box.R), max(box.L, box.R)
			top, bottom := min(box.T, box.B), max(box.T, box.B)
			if s.Name == "xlsx" {
				r.Range = sheetRange(int(l), int(top), int(right), int(bottom))
			} else {
				if box.CoordOrigin == CoordOriginBottomLeft {
					top, bottom = page.Height-bottom, page.Height-top
				}
				r.Box = normalizedBox(page, l, top, right, bottom)
			}
		}
		out = append(out, r)
	}
	return out
}

// 表格只在锚点写一次显示值。坐标覆盖范围单独保存，不生成展开网格。
func tableFromCells(data *TableData) *Table {
	if data == nil || data.NumRows <= 0 || data.NumCols <= 0 {
		return nil
	}
	t := &Table{Rows: make([][]string, data.NumRows)}
	for i := range t.Rows {
		t.Rows[i] = make([]string, data.NumCols)
	}
	for _, cell := range data.TableCells {
		r, c := cell.StartRowOffsetIdx, cell.StartColOffsetIdx
		h, w := min(data.NumRows, cell.EndRowOffsetIdx)-r, min(data.NumCols, cell.EndColOffsetIdx)-c
		if r < 0 || c < 0 || h < 1 || w < 1 {
			continue
		}
		t.Rows[r][c] = cell.Text
		if h > 1 || w > 1 {
			t.Merges = append(t.Merges, [4]int{int(r), int(c), int(h), int(w)})
		}
		if cell.ColumnHeader {
			t.HeaderRows = max(t.HeaderRows, int(r+1))
		}
	}
	return t
}

// block 把文本节点映射为布局块，将仅供本地渲染的信息单独保存。
func (t textNode) block(id string, depth int) (Block, blockStyle) {
	b := Block{ID: id, Text: cmp.Or(t.Text, t.Orig)}
	style := blockStyle{layer: t.ContentLayer, lang: t.CodeLanguage}
	if depth > 0 && t.Label == LabelText {
		t.Label = LabelListItem
	}
	switch t.Label {
	case LabelTitle:
		b.Type = BlockTitle
	case LabelSectionHeader:
		b.Type, b.Level = BlockHeading, max(1, int(t.TextLevel))
		style.flat = t.FlatHeading
	case LabelListItem, LabelCheckboxSelected, LabelCheckboxUnselected:
		b.Type, b.Level = BlockList, max(1, depth)
		if t.Parent != nil && t.Parent.Kind == refGroups {
			style.listGroup = int(t.Parent.Idx) + 1
		}
		if t.Label == LabelCheckboxSelected {
			b.Text = "[x] " + b.Text
		} else if t.Label == LabelCheckboxUnselected {
			b.Text = "[ ] " + b.Text
		}
	case LabelCode:
		b.Type = BlockCode
	case LabelFormula:
		b.Type = BlockFormula
	case LabelCaption:
		b.Type = BlockCaption
	case LabelFootnote:
		b.Type = BlockFootnote
	case LabelPageHeader:
		b.Type = BlockHeader
	case LabelPageFooter:
		b.Type = BlockFooter
	default:
		b.Type = BlockText
		if t.ContentLayer == LayerNotes {
			b.Type = BlockNote
		}
		style.index = t.Label == LabelDocumentIndex
	}
	return b, style
}

// document 按阅读顺序展开分组。说明、脚注和批注可能被多处引用，只输出一次。
func (s *layoutBuilder) document() *Document {
	if s == nil {
		return nil
	}
	d := &Document{
		Pages:  s.Pages,
		Blocks: make([]Block, 0, len(s.Texts)+len(s.Tables)+len(s.Pictures)),
		hints:  &renderHints{title: s.Name, sheets: s.Name == "xlsx"},
	}
	if s.Meta != nil && s.Meta.Title != "" {
		d.hints.title = s.Meta.Title
	}
	seen := map[nodeRef]bool{}
	targets := map[nodeRef]string{}
	captionPages := map[nodeRef]int{}
	var walk func([]nodeRef, int, string)
	walk = func(refs []nodeRef, depth int, parent string) {
		number := 0
		for _, ref := range refs {
			if seen[ref] || ref.Idx < 0 {
				continue
			}
			seen[ref] = true
			id := ref.String()
			var children, captions, notes []nodeRef
			var comments []commentRef
			var prov []sourcePosition
			var caption string
			var style blockStyle
			b := Block{ID: id}
			switch ref.Kind {
			case refGroups:
				if ref.Idx >= int64(len(s.Groups)) {
					continue
				}
				g := s.Groups[ref.Idx]
				level := depth
				if g.Label == GroupLabelList {
					level++
				}
				walk(g.Children, level, cmp.Or(targets[ref], parent))
				continue
			case refTexts:
				if ref.Idx >= int64(len(s.Texts)) {
					continue
				}
				t := s.Texts[ref.Idx]
				children, prov = t.Children, t.Prov
				captions, notes, comments = t.Captions, t.Footnotes, t.Comments
				b, style = t.block(id, depth)
				switch b.Type {
				case BlockList:
					if t.Enumerated != nil && *t.Enumerated {
						number++
						style.marker = t.Marker
						if style.marker == "" {
							style.marker = strconv.Itoa(number) + "."
						}
					}
				case BlockCaption:
					b.TargetID = targets[ref]
				case BlockFootnote, BlockNote:
					b.TargetID = cmp.Or(targets[ref], parent)
				}
			case refTables:
				if ref.Idx >= int64(len(s.Tables)) {
					continue
				}
				t := s.Tables[ref.Idx]
				children, prov, style.layer = t.Children, t.Prov, t.ContentLayer
				captions, notes, comments, caption = t.Captions, t.Footnotes, t.Comments, t.Caption
				b.Type, b.Table = BlockTable, t.Table
				if b.Table == nil {
					b.Table = tableFromCells(t.Data)
				}
				if t.Image != nil {
					b.URI = t.Image.URI
				}
			case refPictures:
				if ref.Idx >= int64(len(s.Pictures)) {
					continue
				}
				p := s.Pictures[ref.Idx]
				children, prov, style.layer = p.Children, p.Prov, p.ContentLayer
				captions, notes, comments, caption = p.Captions, p.Footnotes, p.Comments, p.Caption
				b.Type = BlockImage
				if p.Image != nil {
					b.URI = p.Image.URI
				}
				if p.Meta != nil && p.Meta.TabularChart != nil {
					chart := p.Meta.TabularChart
					b.Type, b.Text, b.Table = BlockChart, chart.Title, tableFromCells(chart.ChartData)
				}
			default:
				continue
			}
			b.Regions = s.regions(prov)
			if page := captionPages[ref]; len(b.Regions) == 0 && page > 0 {
				b.Regions = []Region{{Page: page}}
			}
			if len(prov) > 0 {
				b.Confidence = prov[0].Confidence
			}
			d.add(b)
			d.setStyle(id, style)
			for _, c := range comments {
				targets[c.nodeRef] = id
			}
			for _, c := range captions {
				targets[c] = id
				captionPages[c] = b.page()
			}
			for _, n := range notes {
				targets[n] = id
			}
			if caption != "" && len(captions) == 0 {
				d.add(Block{ID: id + "-caption", Type: BlockCaption, Text: caption, TargetID: id, Regions: b.Regions})
			}
			walk(captions, depth, id)
			walk(children, depth, id)
			walk(notes, depth, id)
		}
	}
	walk(s.Body.Children, 0, "")
	walk(s.Furniture.Children, 0, "")
	if len(s.Furniture.Children) > 0 && len(s.Pages) > 0 {
		slices.SortStableFunc(d.Blocks, func(a, b Block) int { return a.page() - b.page() })
	}
	return d
}

func (b Block) page() int {
	if len(b.Regions) == 0 {
		return 0
	}
	return b.Regions[0].Page
}
