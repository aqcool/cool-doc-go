package office

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/media"
	"github.com/aqcool/cool-doc-go/internal/msbin"
	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

func (options Options) ParseMSBin(data []byte, format string) (*layout.Document, error) {
	name := strings.ToUpper(format)
	if len(data) == 0 {
		return nil, fmt.Errorf("cooldoc: %s 文件为空", name)
	}
	doc := layout.NewDocument()
	if format == "xls" {
		layout.MarkWorkbook(doc)
	}
	// 同一图片只在首次出现时携带字节，后续各页按 ID 复用 URI。
	images := make(map[string]string)
	maxImageBytes := media.ImageByteLimit(options.MaxImageBytes)
	remainingURIBytes := 256 << 20
	err := msbin.Read(data, format, options.OfficePassword, options.MaxDecodedBytes, options.MaxPartBytes, func(part *core.Part) error {
		var page layout.Page
		if part.Kind == core.PartSlide || part.Kind == core.PartPage || part.Kind == core.PartSheet {
			page = layout.Page{Name: part.Name, Width: part.Width, Height: part.Height}
			page.Hidden = part.Kind == core.PartSheet && part.Display&core.DisplayHidden != 0
			doc.Pages = append(doc.Pages, page)
		}
		start := len(doc.Blocks)
		for i := range part.Blocks {
			src := &part.Blocks[i]
			b, style, err := officeBlock(src)
			if err != nil {
				return err
			}
			if b.Type == "" {
				continue
			}
			if part.Kind == core.PartSlide || part.Kind == core.PartPage {
				box := src.Loc.BBox
				b.Regions = []layout.Region{{Page: part.Number, Box: layout.NormalizedBox(page, box.X0, box.Y0, box.X1, box.Y1)}}
			} else if part.Kind == core.PartSheet {
				b.Regions = []layout.Region{{Page: part.Number, Range: src.Loc.Range}}
			}
			if img := src.Image; img != nil {
				if int64(len(img.Data)) > maxImageBytes {
					return fmt.Errorf("图片 %s 超过 %d 字节限制", img.ID, maxImageBytes)
				}
				if len(img.Data) > 0 {
					b.URI = media.DataURI(img.MIME, img.Data, maxImageBytes)
					if img.ID != "" {
						images[img.ID] = b.URI
					}
				} else if uri := images[img.ID]; uri != "" {
					b.URI = uri
				} else {
					b.URI = img.Address()
				}
				// JSON 中同一图片每次出现都会完整写入。
				remainingURIBytes -= len(b.URI)
				if remainingURIBytes < 0 {
					return fmt.Errorf("图片 URI 总大小超限: %w", core.ErrLimitExceeded)
				}
			}
			layout.Add(doc, b)
			added := &doc.Blocks[len(doc.Blocks)-1]
			layout.SetStyle(doc, added.ID, style)
			// 原生图表的标题紧挨着图表数据，表内普通标题不推测关联。
			if b.Type == layout.BlockChart && len(doc.Blocks) > start+1 {
				prev := &doc.Blocks[len(doc.Blocks)-2]
				if prev.Type == layout.BlockCaption && prev.TargetID == "" {
					prev.TargetID = added.ID
				}
			}
			if b.Type == layout.BlockImage && b.Text != "" {
				added.Text = ""
				layout.Add(doc, layout.Block{Type: layout.BlockCaption, Text: b.Text, TargetID: added.ID, Regions: b.Regions})
				layout.SetStyle(doc, doc.Blocks[len(doc.Blocks)-1].ID, style)
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, core.ErrPasswordRequired) || errors.Is(err, core.ErrWrongPassword) {
			return nil, fmt.Errorf("cooldoc: 加密 %s 需要正确密码: %w", name, err)
		}
		return nil, fmt.Errorf("cooldoc: 解析 %s 失败: %w", name, err)
	}
	return doc, nil
}

func officeBlock(src *core.Block) (layout.Block, layout.BlockStyle, error) {
	b := layout.Block{Text: src.Text}
	var style layout.BlockStyle
	if src.DisplayWhole() != 0 {
		style.Layer = layout.LayerInvisible
	}
	switch src.Kind {
	case core.KindHeading:
		b.Type, b.Level = layout.BlockHeading, max(1, int(src.Level))
		if depth, err := strconv.Atoi(src.Attrs[core.AttrLevel]); err == nil && depth > 6 {
			b.Level = depth
		}
	case core.KindListItem:
		b.Type, b.Level = layout.BlockList, max(1, int(src.Level))
		if src.Ordered {
			style.Marker = src.Marker
		}
	case core.KindTable:
		b.Type = layout.BlockTable
		if src.Attrs[core.AttrRole] == core.RoleChart {
			b.Type = layout.BlockChart
		}
		t := src.Table
		if t == nil || t.HeaderRows < 0 || t.HeaderRows > len(t.Rows) {
			return b, style, fmt.Errorf("无效表格: %w", core.ErrMalformed)
		}
		b.Table = &layout.Table{Rows: t.Rows, HeaderRows: t.HeaderRows}
		for _, m := range t.Merges {
			if !layout.AddMerge(b.Table, m.Row, m.Col, m.RowSpan, m.ColSpan) {
				return b, style, fmt.Errorf("合并范围越界: %w", core.ErrMalformed)
			}
		}
	case core.KindImage:
		b.Type = layout.BlockImage
	case core.KindCode:
		b.Type, style.Lang = layout.BlockCode, src.Language
	case core.KindFormula:
		b.Type = layout.BlockFormula
	case core.KindCaption:
		b.Type = layout.BlockCaption
	case core.KindFootnote:
		b.Type = layout.BlockFootnote
	case core.KindNote:
		b.Type = layout.BlockNote
	case core.KindHeader:
		b.Type = layout.BlockHeader
	case core.KindFooter:
		b.Type = layout.BlockFooter
	case core.KindThematicBreak:
		return b, style, nil
	default:
		b.Type = layout.BlockText
	}
	if src.Marker != "" && b.Type != layout.BlockList && b.Type != layout.BlockFormula {
		b.Text = src.Marker + " " + b.Text
	}
	return b, style, nil
}
