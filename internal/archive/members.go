// Archive member checks adapted from go-fast. See LICENSE and NOTICE.
package archive

import (
	"archive/tar"
	"archive/zip"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aqcool/cool-doc-go/internal/msbin/core/charset"
)

// overlapping refuses a zip archive whose members overlap, the
// construction of a zip bomb that decompresses one stream many times
// over (a real archive never shares bytes between members).
func overlapping(files []*zip.File) error {
	type span struct{ start, end int64 }
	spans := make([]span, 0, len(files))
	for _, f := range files {
		off, err := f.DataOffset()
		if err != nil {
			continue
		}
		start := off - 30 - int64(len(f.Name)) // the local header, at least
		spans = append(spans, span{max(start, 0), off + int64(min(f.CompressedSize64, math.MaxInt64/2))})
	}
	slices.SortFunc(spans, func(a, b span) int {
		switch {
		case a.start < b.start:
			return -1
		case a.start > b.start:
			return 1
		}
		return 0
	})
	for i := 1; i < len(spans); i++ {
		if spans[i].start < spans[i-1].end {
			return fmt.Errorf("zip: overlapping members")
		}
	}
	return nil
}

// sparse reports whether a tar member is a sparse file, in any of the GNU
// forms: its bytes in the archive are not its content, which has holes
// the archive does not store.
func sparse(h *tar.Header) bool {
	if h.Typeflag == tar.TypeGNUSparse {
		return true
	}
	for k := range h.PAXRecords {
		if strings.HasPrefix(k, "GNU.sparse.") {
			return true
		}
	}
	return false
}

func innerName(outer, header string) string {
	if n, ok := memberPath(path.Base(strings.ReplaceAll(header, `\`, "/"))); ok && header != "" {
		return n
	}
	base := path.Base(strings.ReplaceAll(outer, `\`, "/"))
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(lower, ".tgz"):
		base = base[:len(base)-4] + ".tar"
	case strings.HasSuffix(lower, ".gz"):
		base = base[:len(base)-3]
	}
	if n, ok := memberPath(base); ok {
		return n
	}
	return "data"
}

func memberPath(name string) (string, bool) {
	name = strings.ReplaceAll(name, `\`, "/")
	if len(name) > 4096 || strings.HasPrefix(name, "/") || len(name) >= 2 && name[1] == ':' || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) {
		return "", false
	}
	var out []string
	for _, el := range strings.Split(name, "/") {
		switch el {
		case "", ".":
			continue
		case "..":
			return "", false
		}
		out = append(out, el)
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, "/"), true
}

// unicodePathID is the Info-ZIP Unicode Path extra field of a zip
// member: a version byte (1), the CRC-32 of the name in the header, and
// the name in UTF-8.
const unicodePathID = 0x7075

// zipName is a zip member's name as text. A name that is valid UTF-8 is
// itself, whether the archive flags it as UTF-8 or not (macOS writes
// UTF-8 names without the flag). One that is not (a zip written in the
// writer's OEM code page) is the name its Unicode Path field gives
// (extra: the member's extra fields), when there is one and its checksum
// is that of the name; and otherwise the name read as code page 437,
// which the zip format gives for a name without the UTF-8 flag.
func zipName(raw string, extra []byte) string {
	if utf8.ValidString(raw) {
		return raw
	}
	for len(extra) >= 4 {
		id, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		if n > len(extra)-4 {
			break
		}
		field := extra[4 : 4+n]
		extra = extra[4+n:]
		if id != unicodePathID || len(field) < 6 || field[0] != 1 {
			continue
		}
		if u := string(field[5:]); binary.LittleEndian.Uint32(field[1:]) == crc32.ChecksumIEEE([]byte(raw)) && utf8.ValidString(u) {
			return u
		}
	}
	s, _ := charset.DecodeCodePage(437, []byte(raw))
	return s
}
