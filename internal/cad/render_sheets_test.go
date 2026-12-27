package cad

import (
	"testing"

	"github.com/aqcool/cool-doc-go/internal/cad/drawing"
)

func TestPageSizePixelLimit(t *testing.T) {
	// 极小的文字触发放大。只测尺寸选择，无需分配数亿像素的画布。
	label := drawing.Label{Tx: &drawing.GlyphTextInfo{Ux: 1, HWorld: 0.001}}
	sp := sheetPipeline{prims: []drawing.Primitive{{Kind: 1, Lb: label}}}
	vp := drawing.Box2{MaxX: 32768, MaxY: 15000.4}
	for _, tc := range []struct {
		limit         int64
		width, height int
	}{
		{16384*7500 - 1, 0, 0},
		{400_000_000, 16384, 7500},
		{32768 * 15000, 32768, 15000},
	} {
		w, h := sp.pageSize(vp, 16384, tc.limit)
		if w != tc.width || h != tc.height {
			t.Errorf("limit %d: got %dx%d, want %dx%d", tc.limit, w, h, tc.width, tc.height)
		}
	}
}
