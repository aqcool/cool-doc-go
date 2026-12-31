package cooldoc

import (
	"cmp"
	"strings"
)

const SourceGolight = "golight"

// ItemType 区分检索条目的内容类型。
type ItemType string

const (
	ItemTypeText     ItemType = "text"
	ItemTypeImage    ItemType = "image"
	ItemTypeTable    ItemType = "table"
	ItemTypeEquation ItemType = "equation"
	ItemTypeGeneric  ItemType = "generic"
)

// BBox 表示元素在页面内的边界框（left/top/right/bottom）。
type BBox struct {
	Left   float64 `json:"l"`
	Top    float64 `json:"t"`
	Right  float64 `json:"r"`
	Bottom float64 `json:"b"`
}

// Item 是从文档块生成的检索条目，字段按内容类型填充。
type Item struct {
	Type          ItemType `json:"type"`
	PageIdx       int64    `json:"page_idx,omitempty"` // 从 0 开始的页码
	HasPage       bool     `json:"-"`                  // 区分首页和无页码的布局块
	Text          string   `json:"text,omitempty"`
	TextLevel     int64    `json:"text_level,omitempty"` // 正文为 0，标题从 1 开始
	Label         string   `json:"label,omitempty"`      // 用于过滤页眉、页脚、目录等内容
	LaTeX         string   `json:"latex,omitempty"`
	ImgPath       string   `json:"img_path,omitempty"` // 图片 URI 或路径
	ImageCaption  string   `json:"image_caption,omitempty"`
	ImageFootnote string   `json:"image_footnote,omitempty"`
	TableBody     string   `json:"table_body,omitempty"` // Markdown 表格
	TableCaption  string   `json:"table_caption,omitempty"`
	TableFootnote string   `json:"table_footnote,omitempty"`
	SectionPath   []string `json:"_section_path,omitempty"` // 从顶层到当前标题的路径
	BBox          *BBox    `json:"_bbox,omitempty"`
	OrderIndex    int64    `json:"_order_index,omitempty"` // 从 0 开始的阅读顺序
	Source        string   `json:"source,omitempty"`
}

type headingPath struct {
	page   int
	levels []int
	titles []string
}

// 只有命名页（如工作表）独立维护标题路径，正文跨页时沿用原路径。
func (h *headingPath) enterPage(doc *Document, page int) (name string, changed bool) {
	if page <= 0 || page > len(doc.Pages) {
		return "", false
	}
	name = doc.Pages[page-1].Name
	changed = name != "" && page != h.page
	if changed {
		*h = headingPath{page: page}
	}
	return name, changed
}

func (h *headingPath) push(b Block) {
	level := max(1, b.Level)
	if b.Type == BlockTitle {
		level = 0
	}
	for len(h.levels) > 0 && h.levels[len(h.levels)-1] >= level {
		h.levels = h.levels[:len(h.levels)-1]
		h.titles = h.titles[:len(h.titles)-1]
	}
	h.levels = append(h.levels, level)
	h.titles = append(h.titles, b.Text)
}

// ToContentList 仅在显式请求时从布局派生检索条目。
func ToContentList(doc *Document, source string) []Item {
	return contentItems(doc, source, 0)
}

func contentItems(doc *Document, source string, tableMaxRows int) []Item {
	if doc == nil {
		return nil
	}
	var out []Item
	caps := doc.captions()
	var path headingPath
	var order int64
	emit := func(it Item, table *Table) {
		it.Source = source
		it.OrderIndex = order
		if it.Type == ItemTypeTable {
			bodies := contentTableBodies(table, tableMaxRows)
			if bodies[0] == "" {
				return
			}
			for _, body := range bodies {
				it.TableBody = body
				out = append(out, it)
			}
		} else {
			if it.Text == "" && it.ImageCaption == "" && it.ImgPath == "" && it.LaTeX == "" {
				return
			}
			out = append(out, it)
		}
		order++
	}
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if s.layer == LayerInvisible || b.isLinkedCaption() {
			continue
		}
		if s.layer == LayerFurniture && b.Type != BlockHeader && b.Type != BlockFooter {
			continue
		}
		it := Item{Type: ItemTypeText, Text: b.Text}
		if len(b.Regions) > 0 {
			r := b.Regions[0]
			it.HasPage = r.Page > 0
			it.PageIdx = int64(r.Page - 1)
			if name, _ := path.enterPage(doc, r.Page); name != "" {
				it.SectionPath = []string{name}
			}
			if box := r.Box; box != nil {
				it.BBox = &BBox{
					Left: float64(box[0]), Top: float64(box[1]),
					Right: float64(box[2]), Bottom: float64(box[3]),
				}
			}
		}
		switch b.Type {
		case BlockTitle, BlockHeading:
			path.push(b)
			it.TextLevel = int64(max(1, b.Level))
			if s.flat {
				it.TextLevel++
			}
		case BlockCode:
			it.Label = "code"
			it.Text = codeFence(b.Text, s.lang)
		case BlockList:
			it.Label = "list_item"
		case BlockHeader:
			it.Label = "page_header"
		case BlockFooter:
			it.Label = "page_footer"
		case BlockFormula:
			it.Type = ItemTypeEquation
			it.LaTeX = b.Text
		case BlockCaption, BlockFootnote, BlockNote, BlockPageNumber:
			it.Label = string(b.Type)
		case BlockTable:
			it.Type = ItemTypeTable
			it.TableCaption = cmp.Or(captionText(caps[b.ID]), b.Text)
			it.Text = ""
		case BlockImage, BlockChart, BlockSeal:
			it.Type = ItemTypeImage
			it.ImgPath = b.URI
			it.ImageCaption = cmp.Or(captionText(caps[b.ID]), b.Text)
			it.Text = ""
		}
		if s.index {
			it.Label = "document_index"
		}
		it.SectionPath = append(it.SectionPath, path.titles...)
		emit(it, b.Table)
		if b.Type == BlockChart && b.Table != nil {
			it.Type = ItemTypeTable
			it.TableCaption = it.ImageCaption
			it.ImageCaption, it.ImgPath = "", ""
			emit(it, b.Table)
		}
	}
	return out
}

// ItemToText 按说明、正文、脚注的顺序组合检索文本。
func ItemToText(item Item) string {
	switch item.Type {
	case ItemTypeImage:
		return joinItemParts(item.ImageCaption, item.Text, item.ImageFootnote)
	case ItemTypeTable:
		return joinItemParts(item.TableCaption, item.TableBody, item.TableFootnote)
	case ItemTypeEquation:
		return cmp.Or(item.LaTeX, item.Text)
	default:
		return item.Text
	}
}

func joinItemParts(caption, body, footnote string) string {
	var parts []string
	for _, part := range []string{caption, body, footnote} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n")
}

// JoinItemTexts 把多个元素文本按阅读顺序拼接，用换行分隔。
func JoinItemTexts(items []Item) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text := ItemToText(item)
		if strings.TrimSpace(text) == "" {
			continue
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

// ItemHeadingPath 把元素的章节路径拼接成字符串（"A > B" 形式）。
func ItemHeadingPath(item Item) string {
	return strings.Join(item.SectionPath, " > ")
}
