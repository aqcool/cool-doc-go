package cad

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"testing"
)

func TestPNGExactColors(t *testing.T) {
	for _, colors := range []int{1, 2, 3, 4, 5, 16, 17, 256, 257, 1025} {
		t.Run(fmt.Sprint(colors), func(t *testing.T) {
			// 奇数宽度覆盖索引色的行尾填充。相邻行错位以验证真彩色的 Up 过滤。
			img := newCanvas(137, tileSize+1)
			want := image.NewRGBA(image.Rect(0, 0, img.width, img.height))
			for y := range img.height {
				for x := range img.width {
					i := (y*img.width + x) % colors
					v := color.RGBA{255, 255, 255, 255}
					if y < 13 && i != colors-1 {
						v = color.RGBA{R: byte(i), G: byte(i >> 8), B: byte(17 * i), A: 255}
						*img.pixel(x, y) = rgb{v.R, v.G, v.B}
					}
					want.SetRGBA(x, y, v)
				}
			}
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
			if img.tiles[img.cols] != nil {
				t.Fatal("空白区域不应分配像素块")
			}
			for y := range img.height {
				for x := range img.width {
					if got.At(x, y) != want.At(x, y) {
						t.Fatalf("像素 (%d,%d) 变化: %v != %v", x, y, got.At(x, y), want.At(x, y))
					}
				}
			}
		})
	}
}

func TestPNGIndexedMatchesStandardEncoder(t *testing.T) {
	// 首行确定调色板顺序，随机像素跨越多个 IDAT 块，最后一行留白。
	img := newCanvas(256, 4*tileSize+1)
	palette := make(color.Palette, 256)
	for i := range palette {
		v := byte(255 - i)
		palette[i] = color.RGBA{v, v, v, 255}
	}
	ref := image.NewPaletted(image.Rect(0, 0, img.width, img.height), palette)
	rng := rand.New(rand.NewPCG(1, 2))
	for y := range img.height - 1 {
		for x := range img.width {
			i := byte(x)
			if y != 0 {
				i = byte(rng.Uint32())
			}
			ref.SetColorIndex(x, y, i)
			*img.pixel(x, y) = rgb{255 - i, 255 - i, 255 - i}
		}
	}
	var want bytes.Buffer
	if err := png.Encode(&want, ref); err != nil {
		t.Fatal(err)
	}
	got, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want.Bytes()) {
		t.Fatal("逐行编码的 PNG 与原整图编码结果不同")
	}
}
