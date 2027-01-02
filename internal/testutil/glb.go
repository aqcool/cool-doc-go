package testutil

import "encoding/binary"

// GLB 将给定 JSON 包装为仅含元数据块的 GLB 2.0 测试容器。
func GLB(metadata string) []byte {
	payload := []byte(metadata)
	for len(payload)%4 != 0 {
		payload = append(payload, ' ')
	}
	data := make([]byte, 20+len(payload))
	copy(data, "glTF")
	binary.LittleEndian.PutUint32(data[4:8], 2)
	binary.LittleEndian.PutUint32(data[8:12], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[12:16], uint32(len(payload)))
	binary.LittleEndian.PutUint32(data[16:20], 0x4E4F534A)
	copy(data[20:], payload)
	return data
}
