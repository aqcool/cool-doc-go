package layout

import "strings"

type DocChunk struct {
	Text string       `json:"text"`
	Meta DocChunkMeta `json:"meta"`
}

// DocChunkMeta 只记录来源 ID 和位置，不复制原始块及其资源。
type DocChunkMeta struct {
	BlockIDs []string `json:"block_ids"`
	Headings []string `json:"headings,omitempty"`
	Regions  []Region `json:"regions,omitempty"`
}

func cloneRegions(in []Region) []Region {
	out := append([]Region(nil), in...)
	for i, r := range out {
		if r.Box != nil {
			box := *r.Box
			out[i].Box = &box
		}
	}
	return out
}

// HierarchicalChunks 按阅读顺序维护标题路径，合并连续列表项和表格说明。
func HierarchicalChunks(doc *Document) []DocChunk {
	if doc == nil {
		return nil
	}
	var out []DocChunk
	var path headingPath
	caps := doc.captions()
	var list strings.Builder
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if s.Layer != LayerBody || b.isLinkedCaption() {
			continue
		}
		if _, changed := path.enterPage(doc, PageNumber(b)); changed {
			list.Reset()
		}
		if b.Type == BlockHeading || b.Type == BlockTitle {
			path.push(b)
			list.Reset()
			continue
		}
		text := b.Text
		switch b.Type {
		case BlockList:
			text = listLine(b, s)
		case BlockCode:
			text = codeFence(text, s.Lang)
		case BlockFormula:
			text = "$$" + text + "$$"
		case BlockTable, BlockChart:
			if body := tableMarkdown(b.Table); body != "" {
				if text != "" {
					text += "\n\n"
				}
				text += body
			}
		}
		if title := captionText(caps[b.ID]); title != "" {
			text = strings.TrimSpace(title + "\n\n" + text)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		if b.Type != BlockList || list.Len() == 0 {
			meta := DocChunkMeta{Headings: append([]string(nil), path.titles...)}
			out = append(out, DocChunk{Meta: meta})
		}
		chunk := &out[len(out)-1]
		if b.Type == BlockList {
			if list.Len() > 0 {
				list.WriteByte('\n')
			}
			list.WriteString(text)
			chunk.Text = list.String()
		} else {
			list.Reset()
			chunk.Text = text
		}
		meta := &chunk.Meta
		for _, cap := range caps[b.ID] {
			meta.BlockIDs = append(meta.BlockIDs, cap.ID)
			meta.Regions = append(meta.Regions, cloneRegions(cap.Regions)...)
		}
		meta.BlockIDs = append(meta.BlockIDs, b.ID)
		meta.Regions = append(meta.Regions, cloneRegions(b.Regions)...)
	}
	return out
}
