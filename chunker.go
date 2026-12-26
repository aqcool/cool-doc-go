package cooldoc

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
	lastList := false
	page := 0
	for _, b := range doc.Blocks {
		s := doc.style(b)
		if s.layer != LayerBody || b.Type == BlockCaption && b.TargetID != "" {
			continue
		}
		if n := b.page(); n != page && n > 0 && n <= len(doc.Pages) && doc.Pages[n-1].Name != "" {
			path = headingPath{}
			lastList = false
			page = n
		}
		if b.Type == BlockHeading || b.Type == BlockTitle {
			path.push(b)
			lastList = false
			continue
		}
		text := b.Text
		switch b.Type {
		case BlockList:
			text = listLine(b, s)
		case BlockCode:
			text = codeFence(text, s.lang)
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
		meta := DocChunkMeta{Headings: append([]string(nil), path.titles...)}
		for _, cap := range caps[b.ID] {
			meta.BlockIDs = append(meta.BlockIDs, cap.ID)
			meta.Regions = append(meta.Regions, cloneRegions(cap.Regions)...)
		}
		if title := captionText(caps[b.ID]); title != "" {
			text = strings.TrimSpace(title + "\n\n" + text)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		meta.BlockIDs = append(meta.BlockIDs, b.ID)
		meta.Regions = append(meta.Regions, cloneRegions(b.Regions)...)
		if b.Type == BlockList && lastList {
			prev := &out[len(out)-1]
			prev.Text += "\n" + text
			prev.Meta.BlockIDs = append(prev.Meta.BlockIDs, meta.BlockIDs...)
			prev.Meta.Regions = append(prev.Meta.Regions, meta.Regions...)
		} else {
			out = append(out, DocChunk{Text: text, Meta: meta})
		}
		lastList = b.Type == BlockList
	}
	return out
}
