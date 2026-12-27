package bitstream

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestReadRDOffsets(t *testing.T) {
	data := []byte{13, 25, 63, 255, 8, 6, 7, 128, 99}
	for offset := range uint64(8) {
		r := NewBitStream(data)
		r.SetBitPos(offset)
		var want [8]byte
		for i := range want {
			want[i] = data[i]<<offset | data[i+1]>>(8-offset)
		}
		v, err := r.ReadRD()
		if err != nil || math.Float64bits(v) != binary.LittleEndian.Uint64(want[:]) || r.TellBits() != offset+64 {
			t.Fatalf("位偏移 %d: %v %v, 位置 %d", offset, v, err, r.TellBits())
		}
		if _, err := r.ReadRD(); err != ErrUnexpectedEOF {
			t.Fatalf("截断数据: %v", err)
		}
	}
}
