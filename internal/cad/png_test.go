package cad

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestPNGExactColors(t *testing.T) {
	for _, colors := range []int{1, 2, 3, 16, 17, 256, 257, 1025} {
		t.Run(fmt.Sprint(colors), func(t *testing.T) {
			// 奇数宽度覆盖索引色的行尾填充。相邻行错位以验证真彩色的 Up 过滤。
			img := image.NewRGBA(image.Rect(0, 0, 137, 13))
			for y := range 13 {
				for x := range 137 {
					i := (y*137 + x) % colors
					img.SetRGBA(x, y, color.RGBA{R: byte(i), G: byte(i >> 8), B: byte(17 * i), A: 255})
				}
			}
			want := *img
			want.Pix = bytes.Clone(img.Pix)
			data, err := encodePNG(img)
			if err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			_, indexed := got.(*image.Paletted)
			if indexed != (colors <= 256) || got.Bounds() != want.Bounds() {
				t.Fatalf("PNG 颜色模式或尺寸异常: %T %v", got, got.Bounds())
			}
			for y := range 13 {
				for x := range 137 {
					if got.At(x, y) != want.At(x, y) {
						t.Fatalf("像素 (%d,%d) 变化: %v != %v", x, y, got.At(x, y), want.At(x, y))
					}
				}
			}
		})
	}
}
