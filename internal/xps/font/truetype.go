package font

import (
	"bytes"
	"encoding/binary"
	"unicode/utf8"
)

const maxCMapChars = 1 << 20
const maxProgramBytes = 32 << 20

func sfntTables(data []byte) map[string][]byte {
	if len(data) < 12 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(data[4:]))
	out := map[string][]byte{}
	for i := 0; i < n && i < 256; i++ {
		rec := 12 + 16*i
		if rec+16 > len(data) {
			break
		}
		off := int(binary.BigEndian.Uint32(data[rec+8:]) & 0x7FFFFFFF)
		length := int(binary.BigEndian.Uint32(data[rec+12:]) & 0x7FFFFFFF)
		if off >= len(data) {
			continue
		}
		// The length is cut to what there is before it is added: on a
		// system of 32 bits the sum can be more than an int holds.
		out[string(data[rec:rec+4])] = data[off : off+min(length, len(data)-off)]
	}
	return out
}

// cmapSubtable returns the subtable of a cmap table for a platform and
// an encoding; nil for none.
func cmapSubtable(table []byte, platform, encoding int) []byte {
	if len(table) < 4 {
		return nil
	}
	count := int(binary.BigEndian.Uint16(table[2:]))
	for i := 0; i < count && i < 256; i++ {
		rec := 4 + 8*i
		if rec+8 > len(table) {
			break
		}
		if int(binary.BigEndian.Uint16(table[rec:])) == platform && int(binary.BigEndian.Uint16(table[rec+2:])) == encoding {
			if off := int(binary.BigEndian.Uint32(table[rec+4:]) & 0x7FFFFFFF); off < len(table) {
				return table[off:]
			}
		}
	}
	return nil
}

// maxGroups is the most groups a cmap subtable of format 12 can have:
// they are ranges of characters, in order and apart, so one for each
// character at most (U+0000 to U+10FFFF).
const maxGroups = 0x110000

// keptSubtable returns a copy of a cmap subtable as far as its own
// numbers reach: all of it that lookupGlyph and eachMapping can read.
// nil stays nil. A subtable of format 12 that says it has more than
// maxGroups groups breaks the format: the copy has the first maxGroups,
// and says so, and cut is set.
func keptSubtable(sub []byte) (kept []byte, cut bool) {
	if sub == nil {
		return nil, false
	}
	kept = bytes.Clone(sub[:min(len(sub), subtableExtent(sub))])
	if len(kept) >= 16 && binary.BigEndian.Uint16(kept) == 12 && binary.BigEndian.Uint32(kept[12:])&0x7FFFFFFF > maxGroups {
		binary.BigEndian.PutUint32(kept[12:], maxGroups)
		cut = true
	}
	return kept, cut
}

// subtableExtent returns how far into a cmap subtable lookupGlyph and
// eachMapping read, at most: by its format and the counts it gives. A
// subtable of a format they do not read keeps its format alone.
func subtableExtent(sub []byte) int {
	u16 := func(i int) int {
		if i < 0 || i+2 > len(sub) {
			return -1
		}
		return int(binary.BigEndian.Uint16(sub[i:]))
	}
	switch u16(0) {
	case 0:
		return 6 + 256
	case 4:
		segX2 := u16(6)
		if segX2 < 0 {
			return len(sub)
		}
		ends, starts, ranges := 14, 16+segX2, 16+3*segX2
		most := 16 + 4*segX2
		// The glyphs a segment reads through its idRangeOffset: from its
		// first character to its last.
		for s := 0; s < segX2/2; s++ {
			end, start, ro := u16(ends+2*s), u16(starts+2*s), u16(ranges+2*s)
			if end < 0 || start < 0 || ro <= 0 || start > end {
				continue
			}
			most = max(most, ranges+2*s+ro+2*(end-start)+2)
		}
		return most
	case 6:
		if n := u16(8); n >= 0 {
			return 10 + 2*n
		}
		return len(sub)
	case 12:
		if len(sub) < 16 {
			return len(sub)
		}
		groups := min(int64(binary.BigEndian.Uint32(sub[12:])&0x7FFFFFFF), maxGroups)
		return int(min(16+12*groups, int64(len(sub))))
	}
	return 2
}

// unicodeSubtable returns the subtable of a cmap table that says the
// most about Unicode; nil for none.
func unicodeSubtable(table []byte) []byte {
	for _, pe := range [][2]int{{3, 10}, {0, 6}, {0, 4}, {3, 1}, {0, 3}, {0, 2}, {0, 1}, {0, 0}} {
		if sub := cmapSubtable(table, pe[0], pe[1]); sub != nil {
			return sub
		}
	}
	return nil
}

// eachMapping calls fn with each code of a cmap subtable and its glyph,
// in formats 0, 4, 6 and 12, at most maxCMapChars of them.
func eachMapping(sub []byte, fn func(code, gid int)) {
	u16 := func(i int) (int, bool) {
		if i < 0 || i+2 > len(sub) {
			return 0, false
		}
		return int(binary.BigEndian.Uint16(sub[i:])), true
	}
	u32 := func(i int) (int, bool) {
		if i < 0 || i+4 > len(sub) {
			return 0, false
		}
		return int(binary.BigEndian.Uint32(sub[i:]) & 0x7FFFFFFF), true
	}
	format, _ := u16(0)
	switch format {
	case 0:
		for c := 0; c < 256 && 6+c < len(sub); c++ {
			fn(c, int(sub[6+c]))
		}
	case 4:
		segX2, ok := u16(6)
		if !ok {
			return
		}
		ends, starts, deltas, ranges := 14, 16+segX2, 16+2*segX2, 16+3*segX2
		done := 0
		for s := 0; s < segX2/2; s++ {
			end, ok1 := u16(ends + 2*s)
			start, ok2 := u16(starts + 2*s)
			delta, ok3 := u16(deltas + 2*s)
			ro, ok4 := u16(ranges + 2*s)
			if !ok1 || !ok2 || !ok3 || !ok4 || start > end {
				continue
			}
			for c := start; c <= end && c != 0xFFFF && done < maxCMapChars; c++ {
				done++
				g := c
				if ro != 0 {
					var ok bool
					if g, ok = u16(ranges + 2*s + ro + 2*(c-start)); !ok || g == 0 {
						continue
					}
				}
				fn(c, (g+delta)&0xFFFF)
			}
		}
	case 6:
		first, ok1 := u16(6)
		n, ok2 := u16(8)
		if !ok1 || !ok2 {
			return
		}
		for i := 0; i < n; i++ {
			if g, ok := u16(10 + 2*i); ok {
				fn(first+i, g)
			}
		}
	case 12:
		groups, ok := u32(12)
		if !ok {
			return
		}
		done := 0
		for i := 0; i < groups && done < maxCMapChars; i++ {
			start, ok1 := u32(16 + 12*i)
			end, ok2 := u32(20 + 12*i)
			gid, ok3 := u32(24 + 12*i)
			if !ok1 || !ok2 || !ok3 {
				break
			}
			for c := start; c <= end && done < maxCMapChars; c++ {
				done++
				fn(c, gid+(c-start))
			}
		}
	}
}

// cmapChars reads the cmap table of a TrueType program and returns the
// subtableChars returns the character each glyph shows by a Unicode
// subtable of a cmap table; nil for none.
func subtableChars(sub []byte) []rune {
	if sub == nil {
		return nil
	}
	var chars []rune
	private := func(r rune) bool { return r >= 0xE000 && r <= 0xF8FF }
	eachMapping(sub, func(c, gid int) {
		if gid <= 0 || gid > 0xFFFF || c <= 0 || c > utf8.MaxRune || c >= 0xD800 && c <= 0xDFFF {
			return
		}
		for len(chars) <= gid {
			chars = append(chars, 0)
		}
		if old := chars[gid]; old == 0 || private(old) && !private(rune(c)) {
			chars[gid] = rune(c)
		}
	})
	return chars
}

// lookupGlyph returns the glyph of a code by a cmap subtable of format
// 0, 4, 6 or 12; 0 for none.
func lookupGlyph(sub []byte, code int) int {
	u16 := func(i int) int {
		if i < 0 || i+2 > len(sub) {
			return -1
		}
		return int(binary.BigEndian.Uint16(sub[i:]))
	}
	u32 := func(i int) int {
		if i < 0 || i+4 > len(sub) {
			return -1
		}
		return int(binary.BigEndian.Uint32(sub[i:]) & 0x7FFFFFFF)
	}
	switch u16(0) {
	case 0:
		if code < 256 && 6+code < len(sub) {
			return int(sub[6+code])
		}
	case 4:
		segX2 := u16(6)
		if segX2 <= 0 || code > 0xFFFF {
			return 0
		}
		n := segX2 / 2
		ends, starts, deltas, ranges := 14, 16+segX2, 16+2*segX2, 16+3*segX2
		lo, hi := 0, n
		for lo < hi { // the first segment that ends at or after the code
			mid := (lo + hi) / 2
			if e := u16(ends + 2*mid); e < 0 || e >= code {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		if lo >= n {
			return 0
		}
		start, delta, ro := u16(starts+2*lo), u16(deltas+2*lo), u16(ranges+2*lo)
		if start < 0 || delta < 0 || ro < 0 || code < start {
			return 0
		}
		g := code
		if ro != 0 {
			if g = u16(ranges + 2*lo + ro + 2*(code-start)); g <= 0 {
				return 0
			}
		}
		return (g + delta) & 0xFFFF
	case 6:
		first, n := u16(6), u16(8)
		if first >= 0 && code >= first && code < first+n {
			return max(u16(10+2*(code-first)), 0)
		}
	case 12:
		groups := u32(12)
		lo, hi := 0, max(groups, 0)
		for lo < hi {
			mid := (lo + hi) / 2
			start, end := u32(16+12*mid), u32(20+12*mid)
			switch {
			case start < 0 || end < 0:
				return 0
			case code < start:
				hi = mid
			case code > end:
				lo = mid + 1
			default:
				return max(u32(24+12*mid)+code-start, 0)
			}
		}
	}
	return 0
}
