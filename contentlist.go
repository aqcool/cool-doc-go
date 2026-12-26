package cooldoc

const SourceGolight = "golight"

type headingPath struct {
	levels []int
	titles []string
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
	if doc == nil {
		return nil
	}
	var out []Item
	caps := doc.captions()
	var path headingPath
	page := 0
	emit := func(it Item) {
		if it.Text == "" && it.TableBody == "" && it.ImageCaption == "" && it.ImgPath == "" && it.LaTeX == "" {
			return
		}
		it.Source = source
		it.OrderIndex = int64(len(out))
		out = append(out, it)
	}
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if b.Type == BlockCaption && b.TargetID != "" || s.layer == LayerFurniture && b.Type != BlockHeader && b.Type != BlockFooter {
			continue
		}
		it := Item{Type: ItemTypeText, Text: b.Text}
		if len(b.Regions) > 0 {
			r := b.Regions[0]
			it.PageIdx = int64(r.Page - 1)
			if r.Page > 0 && r.Page <= len(doc.Pages) && doc.Pages[r.Page-1].Name != "" {
				if r.Page != page {
					path = headingPath{}
					page = r.Page
				}
				it.SectionPath = []string{doc.Pages[r.Page-1].Name}
			}
			if box := r.Box; box != nil {
				it.BBox = &BBox{Left: float64(box[0]), Top: float64(box[1]), Right: float64(box[2]), Bottom: float64(box[3])}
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
			it.TableBody = tableMarkdown(b.Table)
			it.TableCaption = captionText(caps[b.ID])
			if it.TableCaption == "" {
				it.TableCaption = b.Text
			}
			it.Text = ""
		case BlockImage, BlockChart, BlockSeal:
			it.Type = ItemTypeImage
			it.ImgPath = b.URI
			it.ImageCaption = captionText(caps[b.ID])
			if it.ImageCaption == "" {
				it.ImageCaption = b.Text
			}
			it.Text = ""
		}
		if s.index {
			it.Label = "document_index"
		}
		it.SectionPath = append(it.SectionPath, path.titles...)
		emit(it)
		if b.Type == BlockChart && b.Table != nil {
			it.Type = ItemTypeTable
			it.TableCaption = it.ImageCaption
			it.ImageCaption, it.ImgPath = "", ""
			it.TableBody = tableMarkdown(b.Table)
			emit(it)
		}
	}
	return out
}
