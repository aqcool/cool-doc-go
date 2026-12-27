// Adapted from go-cad by aqcool and contributors. See internal/cad/NOTICE and LICENSE.
package cad

import (
	"math"
	"strings"

	"golang.org/x/image/font/opentype"

	"github.com/aqcool/cool-doc-go/internal/cad/drawing"
)

type SheetText struct {
	Text         string
	X, Y, Height float64
}

type Page struct {
	Sheet
	Width, Height int
	PNG           []byte
	Texts         []SheetText
}

// Render 先提取文字，再过滤绘图用的线段，避免改变图框范围和文字归属。
func Render(doc *drawing.Document, font *opentype.Font, maxPixels int64) ([]Page, []SheetText, error) {
	prims := drawing.NewTessellator(doc).ExpandAll()
	sheets := detectSheets(doc, prims)
	texts := make([][]SheetText, len(sheets)+1)
	whole := len(sheets) == 1 && sheets[0].Name == "整图"
	for i := range prims {
		p := &prims[i]
		if p.Kind != 1 || p.Lb.Tx == nil {
			continue
		}
		text := strings.TrimSpace(p.Lb.Text)
		if text == "" || !drawing.Plausible(p.Lb.X, p.Lb.Y) {
			continue
		}
		// 世界字高与 sheetWidthFor/sheetTitle 同口径：推进基向量模长
		//（含块变换比例）× 局部字高
		h := math.Hypot(p.Lb.Tx.Ux, p.Lb.Tx.Uy) * p.Lb.Tx.HWorld
		page := 1
		if !whole {
			page = sheetIndexOf(sheets, p.Lb.X, p.Lb.Y)
		}
		texts[page] = append(texts[page], SheetText{Text: text, X: p.Lb.X, Y: p.Lb.Y, Height: h})
	}
	sp := prepareSheets(doc, prims)
	pages := make([]Page, len(sheets))
	for i, sheet := range sheets {
		page, err := sp.renderPage(sheet, font, maxPixels)
		if err != nil {
			return nil, nil, err
		}
		page.Texts = texts[i+1]
		pages[i] = page
	}
	return pages, texts[0], nil
}

// sheetIndexOf 插入点落框归属：返回首个包含该点的图框序号（1-based，
// sheets 顺序即 DetectSheets 输出顺序；多框重叠时取序号最小者），框外
// 返回 0。含边界（与图框内容密度判定的闭区间口径一致）。
func sheetIndexOf(sheets []Sheet, x, y float64) int {
	for i := range sheets {
		if pointInBox(x, y, drawing.Box2{MinX: sheets[i].Box[0], MinY: sheets[i].Box[1], MaxX: sheets[i].Box[2], MaxY: sheets[i].Box[3]}) {
			return i + 1
		}
	}
	return 0
}
