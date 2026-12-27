package cad

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
)

// 画布是紧密排列的白底 RGBA，编码后不再使用。只对能精确表示全部颜色的页面用索引色。
func encodePNG(img *image.RGBA) ([]byte, error) {
	var out bytes.Buffer
	if indexed := indexCanvas(img); indexed != nil {
		if err := png.Encode(&out, indexed); err != nil {
			return nil, err
		}
	} else if err := writeRGB(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// 先确认颜色数，再复用画布前 1/4 存放索引。按连续同色段查表，避免空白区逐像素访问 map。
func indexCanvas(img *image.RGBA) *image.Paletted {
	indices := make(map[uint32]byte)
	var palette color.Palette
	pix := img.Pix
	var last uint32
	for i := 0; i < len(pix); i += 4 {
		v := binary.BigEndian.Uint32(pix[i:])
		if i > 0 && v == last {
			continue
		}
		last = v
		if _, ok := indices[v]; ok {
			continue
		}
		if len(palette) == 256 {
			return nil
		}
		indices[v] = byte(len(palette))
		palette = append(palette, color.RGBA{pix[i], pix[i+1], pix[i+2], 255})
	}
	dst := pix[:len(pix)/4]
	var index byte
	for i := range dst {
		v := binary.BigEndian.Uint32(pix[i*4:])
		if i == 0 || v != last {
			index = indices[v]
			last = v
		}
		dst[i] = index
	}
	return &image.Paletted{Pix: dst, Stride: img.Rect.Dx(), Rect: img.Rect, Palette: palette}
}

// 大幅图纸常有连续空白和竖线。固定使用 PNG Up 过滤器，省去每行尝试五种过滤器的开销。
func writeRGB(out *bytes.Buffer, img *image.RGBA) error {
	out.WriteString("\x89PNG\r\n\x1a\n")
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var hdr [13]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(w))
	binary.BigEndian.PutUint32(hdr[4:8], uint32(h))
	hdr[8], hdr[9] = 8, 2 // 8 位真彩色
	writeChunk(out, "IHDR", hdr[:])
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	prev := make([]byte, img.Stride)
	row := make([]byte, 1+3*w)
	row[0] = 2
	for y := 0; y < h; y++ {
		pix := img.Pix[y*img.Stride:][:img.Stride]
		for i, j := 0, 1; i < len(pix); i, j = i+4, j+3 {
			row[j] = pix[i] - prev[i]
			row[j+1] = pix[i+1] - prev[i+1]
			row[j+2] = pix[i+2] - prev[i+2]
		}
		if _, err := z.Write(row); err != nil {
			return err
		}
		prev = pix
	}
	if err := z.Close(); err != nil {
		return err
	}
	writeChunk(out, "IDAT", compressed.Bytes())
	writeChunk(out, "IEND", nil)
	return nil
}

func writeChunk(out *bytes.Buffer, kind string, data []byte) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(len(data)))
	out.Write(buf[:])
	start := out.Len()
	out.WriteString(kind)
	out.Write(data)
	binary.BigEndian.PutUint32(buf[:], crc32.ChecksumIEEE(out.Bytes()[start:]))
	out.Write(buf[:])
}
