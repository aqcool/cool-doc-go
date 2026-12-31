package cad

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
)

// 只对能精确表示全部颜色的页面用索引色。
func encodePNG(img *canvas) ([]byte, error) {
	var out bytes.Buffer
	palette, indices := indexCanvas(img)
	if indices != nil {
		if err := writeIndexed(&out, img, palette, indices); err != nil {
			return nil, err
		}
	} else if err := writeRGB(&out, img); err != nil {
		return nil, err
	}
	writeChunk(&out, "IEND", nil)
	return out.Bytes(), nil
}

func (c *canvas) rowTiles(y int) []*tile {
	start := y / tileSize * c.cols
	return c.tiles[start : start+c.cols]
}

// 第一遍只统计颜色。确认能无损表示后再写索引，空白块只需查一次白色。
func indexCanvas(img *canvas) ([]byte, map[rgb]byte) {
	indices := make(map[rgb]byte)
	var palette []byte
	var last rgb
	for y := range img.height {
		for i, t := range img.rowTiles(y) {
			n := min(tileSize, img.width-i*tileSize)
			if t == nil {
				t, n = &whiteTile, 1
			}
			for _, v := range t[y%tileSize][:n] {
				if len(palette) > 0 && v == last {
					continue
				}
				last = v
				if _, ok := indices[v]; ok {
					continue
				}
				if len(indices) == 256 {
					return nil, nil
				}
				indices[v] = byte(len(indices))
				palette = append(palette, v.r, v.g, v.b)
			}
		}
	}
	return palette, indices
}

func writeHeader(out *bytes.Buffer, img *canvas, depth, mode byte) {
	out.WriteString("\x89PNG\r\n\x1a\n")
	var hdr [13]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(img.width))
	binary.BigEndian.PutUint32(hdr[4:8], uint32(img.height))
	hdr[8], hdr[9] = depth, mode
	writeChunk(out, "IHDR", hdr[:])
}

type idatWriter struct{ out *bytes.Buffer }

func (w idatWriter) Write(data []byte) (int, error) {
	writeChunk(w.out, "IDAT", data)
	return len(data), nil
}

func writeIndexed(out *bytes.Buffer, img *canvas, palette []byte, indices map[rgb]byte) error {
	depth := 1
	for 1<<depth < len(indices) {
		depth *= 2
	}
	writeHeader(out, img, byte(depth), 3)
	writeChunk(out, "PLTE", palette)
	// 与 image/png 一样，按 32 KiB 分块写入压缩数据。
	chunks := bufio.NewWriterSize(idatWriter{out}, 1<<15)
	z := zlib.NewWriter(chunks)
	row := make([]byte, 1+(img.width*depth+7)/8) // 首字节为 PNG 无过滤标记
	white := indices[whiteTile[0][0]]
	for y := range img.height {
		clear(row)
		for i, t := range img.rowTiles(y) {
			if t == nil {
				if white == 0 {
					continue
				}
				t = &whiteTile
			}
			start := i * tileSize
			var last rgb
			var index byte
			for x, v := range t[y%tileSize][:min(tileSize, img.width-start)] {
				if x == 0 || v != last {
					index = indices[v]
					last = v
				}
				if depth == 8 {
					row[1+start+x] = index
				} else {
					// 低位深索引从高位开始打包，行尾低位保持为零。
					bit := (start + x) * depth
					row[1+bit/8] |= index << (8 - depth - bit%8)
				}
			}
		}
		if _, err := z.Write(row); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return chunks.Flush()
}

// 大幅图纸常有连续空白和竖线。固定使用 PNG Up 过滤器，省去每行尝试五种过滤器的开销。
func writeRGB(out *bytes.Buffer, img *canvas) error {
	writeHeader(out, img, 8, 2)
	w, h := img.width, img.height
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	prev, pix := make([]rgb, w), make([]rgb, w)
	row := make([]byte, 1+3*w)
	row[0] = 2
	for y := 0; y < h; y++ {
		for i, t := range img.rowTiles(y) {
			if t == nil {
				t = &whiteTile
			}
			copy(pix[i*tileSize:], t[y%tileSize][:])
		}
		for i, v := range pix {
			row[3*i+1] = v.r - prev[i].r
			row[3*i+2] = v.g - prev[i].g
			row[3*i+3] = v.b - prev[i].b
		}
		if _, err := z.Write(row); err != nil {
			return err
		}
		prev, pix = pix, prev
	}
	if err := z.Close(); err != nil {
		return err
	}
	writeChunk(out, "IDAT", compressed.Bytes())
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
