package cooldoc

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/msbin"
	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

// ParseRTF 读取富文本中的段落、列表、表格及图片。
func ParseRTF(data []byte) (*Document, error) { return parseDefault("rtf", data) }

// ParseVisio 读取 Visio 2013 及更高版本的绘图、模板与模具。
func ParseVisio(data []byte) (*Document, error) { return parseDefault("vsdx", data) }

// ParseDOC 读取二进制 Word 正文。没有可靠分页时不生成页码。
func ParseDOC(data []byte) (*Document, error) { return parseDefault("doc", data) }

// ParseXLS 读取 BIFF5/8 工作表、合并范围及公式缓存值。
func ParseXLS(data []byte) (*Document, error) { return parseDefault("xls", data) }

// ParsePPT 按放映顺序读取二进制 PowerPoint，包括空白页和讲者备注。
func ParsePPT(data []byte) (*Document, error) { return parseDefault("ppt", data) }

func (options ParseOptions) parseMSBin(data []byte, format string) (*Document, error) {
	name := strings.ToUpper(format)
	if len(data) == 0 {
		return nil, fmt.Errorf("cooldoc: %s 文件为空", name)
	}
	doc := NewDocument()
	if format == "xls" {
		doc.hints = &renderHints{sheets: true}
	}
	// 同一图片只在首次出现时携带字节，后续各页按 ID 复用 URI。
	images := make(map[string]string)
	maxImageBytes := imageByteLimit(options.MaxImageBytes)
	remainingURIBytes := 256 << 20
	err := msbin.Read(data, format, options.OfficePassword, options.MaxDecodedBytes, options.MaxPartBytes, func(part *core.Part) error {
		var page Page
		if part.Kind == core.PartSlide || part.Kind == core.PartPage || part.Kind == core.PartSheet {
			page = Page{Name: part.Name, Width: part.Width, Height: part.Height}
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
				b.Regions = []Region{{Page: part.Number, Box: normalizedBox(page, box.X0, box.Y0, box.X1, box.Y1)}}
			} else if part.Kind == core.PartSheet {
				b.Regions = []Region{{Page: part.Number, Range: src.Loc.Range}}
			}
			if img := src.Image; img != nil {
				if int64(len(img.Data)) > maxImageBytes {
					return fmt.Errorf("图片 %s 超过 %d 字节限制", img.ID, maxImageBytes)
				}
				if len(img.Data) > 0 {
					b.URI = mediaDataURI(img.MIME, img.Data, maxImageBytes)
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
			doc.add(b)
			added := &doc.Blocks[len(doc.Blocks)-1]
			doc.setStyle(added.ID, style)
			// 原生图表的标题紧挨着图表数据，表内普通标题不推测关联。
			if b.Type == BlockChart && len(doc.Blocks) > start+1 {
				prev := &doc.Blocks[len(doc.Blocks)-2]
				if prev.Type == BlockCaption && prev.TargetID == "" {
					prev.TargetID = added.ID
				}
			}
			if b.Type == BlockImage && b.Text != "" {
				added.Text = ""
				doc.add(Block{Type: BlockCaption, Text: b.Text, TargetID: added.ID, Regions: b.Regions})
				doc.setStyle(doc.Blocks[len(doc.Blocks)-1].ID, style)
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

func officeBlock(src *core.Block) (Block, blockStyle, error) {
	b := Block{Text: src.Text}
	var style blockStyle
	if src.DisplayWhole() != 0 {
		style.layer = LayerInvisible
	}
	switch src.Kind {
	case core.KindHeading:
		b.Type, b.Level = BlockHeading, max(1, int(src.Level))
		if depth, err := strconv.Atoi(src.Attrs[core.AttrLevel]); err == nil && depth > 6 {
			b.Level = depth
		}
	case core.KindListItem:
		b.Type, b.Level = BlockList, max(1, int(src.Level))
		if src.Ordered {
			style.marker = src.Marker
		}
	case core.KindTable:
		b.Type = BlockTable
		if src.Attrs[core.AttrRole] == core.RoleChart {
			b.Type = BlockChart
		}
		t := src.Table
		if t == nil || t.HeaderRows < 0 || t.HeaderRows > len(t.Rows) {
			return b, style, fmt.Errorf("无效表格: %w", core.ErrMalformed)
		}
		b.Table = &Table{Rows: t.Rows, HeaderRows: t.HeaderRows}
		for _, m := range t.Merges {
			if !b.Table.addMerge(m.Row, m.Col, m.RowSpan, m.ColSpan) {
				return b, style, fmt.Errorf("合并范围越界: %w", core.ErrMalformed)
			}
		}
	case core.KindImage:
		b.Type = BlockImage
	case core.KindCode:
		b.Type, style.lang = BlockCode, src.Language
	case core.KindFormula:
		b.Type = BlockFormula
	case core.KindCaption:
		b.Type = BlockCaption
	case core.KindFootnote:
		b.Type = BlockFootnote
	case core.KindNote:
		b.Type = BlockNote
	case core.KindHeader:
		b.Type = BlockHeader
	case core.KindFooter:
		b.Type = BlockFooter
	case core.KindThematicBreak:
		return b, style, nil
	default:
		b.Type = BlockText
	}
	if src.Marker != "" && b.Type != BlockList && b.Type != BlockFormula {
		b.Text = src.Marker + " " + b.Text
	}
	return b, style, nil
}
