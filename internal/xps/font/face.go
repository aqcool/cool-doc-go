package font

import (
	"bytes"
	"encoding/binary"
	"slices"
	"unicode/utf16"
	"unsafe"
)

// A Face is a TrueType or OpenType program read by itself: the font of
// an XPS document, which has nothing but the program. A PDF says the
// advance of each glyph itself; here it is the program's (hmtx, vmtx),
// and so is which glyph a character has when the document does not say
// (cmap), what the font is called (name) and whether it is bold or
// italic (OS/2, head).
//
// A Face is safe for several goroutines.
type Face struct {
	// Name is the full name of the font, "" when the program has none.
	Name string
	// Bold and Italic are what the program says of itself.
	Bold, Italic bool

	units      float64
	hmtx, vmtx []byte
	nH, nV     int
	glyphs     int
	height     float64     // ascender less descender, a fraction of the em
	uni, sym   []byte      // cmap subtables: Unicode, and a symbol font's own
	latin      [256]uint16 // the glyphs of U+0000 to U+00FF
	chars      []rune      // by glyph

	cmapCut bool
}

// CmapCut reports whether a cmap subtable of the face says it has more
// groups than one can have (format 12, past one for each character):
// those past them are not read.
func (f *Face) CmapCut() bool { return f.cmapCut }

// MaxCmapGroups is the most groups of a cmap subtable of format 12 that
// a face reads.
const MaxCmapGroups = maxGroups

const faceOverhead = int64(unsafe.Sizeof(Face{}))

// Bytes accounts for the face and the font tables it keeps.
func (f *Face) Bytes() int64 {
	return int64(len(f.hmtx)+len(f.vmtx)+len(f.uni)+len(f.sym)+4*cap(f.chars)+len(f.Name)) + faceOverhead
}

// maxFaceBytes bounds the font program of an XPS document.
const maxFaceBytes = maxProgramBytes

// MaxFaceBytes is the longest font program NewFace reads.
const MaxFaceBytes = maxFaceBytes

// NewFace reads the program data, the face index of it when it is a
// collection. It returns nil when data is no program with the tables
// that say how wide its glyphs are. data is not kept.
func NewFace(data []byte, index int) *Face {
	f, _ := NewFaceOf(data, index, false)
	return f
}

// faceTables are the tables a face reads.
var faceTables = [...]string{"head", "hhea", "maxp", "hmtx", "vhea", "vmtx", "cmap", "name", "OS/2"}

// NewFaceOf is NewFace for data that is the program whole, or, with cut,
// its first bytes only: a program longer than MaxFaceBytes, read as far
// as that. A face is read from the first bytes of a program only when
// every table it reads lies in them, so that it is the face of the whole
// program; past is set when one does not, and the face is nil.
//
// The face keeps a copy of what it reads of the tables, and no more:
// the advances of the glyphs (hmtx, vmtx) as far as the program says it
// has them, and the two subtables of the cmap it looks characters up in,
// as far as their own numbers reach. A program whose tables overlap, or
// are longer than they say, makes no larger a face (Bytes).
func NewFaceOf(data []byte, index int, cut bool) (f *Face, past bool) {
	if len(data) > maxFaceBytes {
		data, cut = data[:maxFaceBytes], true
	}
	at := 0
	if len(data) >= 12 && string(data[:4]) == "ttcf" {
		n := int(binary.BigEndian.Uint32(data[8:]) & 0x7FFFFFFF)
		if index < 0 || index >= n || 12+4*index+4 > len(data) {
			return nil, false
		}
		at = int(binary.BigEndian.Uint32(data[12+4*index:]) & 0x7FFFFFFF)
	}
	if cut && tablesPast(data, at) {
		return nil, true
	}
	tables := sfntTablesAt(data, at)
	head, hhea := tables["head"], tables["hhea"]
	if len(head) < 54 || len(hhea) < 36 {
		return nil, false
	}
	f = &Face{units: float64(binary.BigEndian.Uint16(head[18:]))}
	if f.units <= 0 {
		return nil, false
	}
	// What is kept of the tables is copied: the program, with the
	// outlines of its glyphs, is not held for them.
	hmtx := tables["hmtx"]
	f.nH = int(binary.BigEndian.Uint16(hhea[34:]))
	if maxp := tables["maxp"]; len(maxp) >= 6 {
		f.glyphs = int(binary.BigEndian.Uint16(maxp[4:]))
	}
	if f.nH == 0 || len(hmtx) < 4 {
		return nil, false
	}
	f.nH = min(f.nH, len(hmtx)/4)
	f.hmtx = bytes.Clone(hmtx[:4*f.nH])
	ascent, descent := int16(binary.BigEndian.Uint16(hhea[4:])), int16(binary.BigEndian.Uint16(hhea[6:]))
	f.height = float64(int(ascent)-int(descent)) / f.units
	if vhea := tables["vhea"]; len(vhea) >= 36 {
		vmtx := tables["vmtx"]
		f.nV = min(int(binary.BigEndian.Uint16(vhea[34:])), len(vmtx)/4)
		f.vmtx = bytes.Clone(vmtx[:4*f.nV])
	}
	cmap := tables["cmap"]
	var uniCut, symCut bool
	f.uni, uniCut = keptSubtable(unicodeSubtable(cmap))
	f.sym, symCut = keptSubtable(cmapSubtable(cmap, 3, 0))
	f.cmapCut = uniCut || symCut
	f.chars = subtableChars(f.uni)
	if f.chars == nil && f.sym != nil {
		// A symbol font: its codes are its own, U+F000 and on.
		eachMapping(f.sym, func(c, gid int) {
			if gid <= 0 || gid > 0xFFFF || c < 0xF020 || c > 0xF0FF {
				return
			}
			for len(f.chars) <= gid {
				f.chars = append(f.chars, 0)
			}
			if f.chars[gid] == 0 {
				f.chars[gid] = rune(c - 0xF000)
			}
		})
	}
	if cap(f.chars) > len(f.chars) {
		f.chars = append(make([]rune, 0, len(f.chars)), f.chars...)
	}
	for c := range f.latin {
		f.latin[c] = uint16(f.lookup(rune(c)))
	}
	f.Name = sfntName(tables["name"])
	f.Bold, f.Italic = binary.BigEndian.Uint16(head[44:])&1 != 0, binary.BigEndian.Uint16(head[44:])&2 != 0
	if os2 := tables["OS/2"]; len(os2) >= 64 {
		sel := binary.BigEndian.Uint16(os2[62:])
		f.Bold, f.Italic = sel&0x20 != 0, sel&0x01 != 0
	}
	return f, false
}

// tablesPast reports whether a table that a face reads, of the face
// whose table directory is at offset at, is said to reach past the end
// of data: data is then the first bytes of a longer program, and the
// table is cut short.
func tablesPast(data []byte, at int) bool {
	if at < 0 || at > len(data)-12 {
		return false
	}
	n := int(binary.BigEndian.Uint16(data[at+4:]))
	for i := 0; i < n && i < 256; i++ {
		rec := at + 12 + 16*i
		if rec+16 > len(data) {
			// The directory itself is cut short.
			return true
		}
		if !slices.Contains(faceTables[:], string(data[rec:rec+4])) {
			continue
		}
		off := int64(binary.BigEndian.Uint32(data[rec+8:]) & 0x7FFFFFFF)
		length := int64(binary.BigEndian.Uint32(data[rec+12:]) & 0x7FFFFFFF)
		if off+length > int64(len(data)) {
			return true
		}
	}
	return false
}

// sfntTablesAt is sfntTables for the face whose table directory is at
// offset at of data: that of a collection.
func sfntTablesAt(data []byte, at int) map[string][]byte {
	if at == 0 {
		return sfntTables(data)
	}
	if at < 0 || at > len(data)-12 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(data[at+4:]))
	out := map[string][]byte{}
	for i := 0; i < n && i < 256; i++ {
		rec := at + 12 + 16*i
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

// sfntName returns the full name of a font by its name table, or its
// family and style; "" for none. The names for Windows in English are
// preferred, then any for Windows, then those for the Macintosh.
func sfntName(table []byte) string {
	if len(table) < 6 {
		return ""
	}
	count, strings := int(binary.BigEndian.Uint16(table[2:])), int(binary.BigEndian.Uint16(table[4:]))
	var best [5]string // by name identifier
	var rank [5]int
	for i := 0; i < count && i < 1024; i++ {
		rec := 6 + 12*i
		if rec+12 > len(table) {
			break
		}
		u16 := func(k int) int { return int(binary.BigEndian.Uint16(table[rec+k:])) }
		platform, encoding, language, id, length, off := u16(0), u16(2), u16(4), u16(6), u16(8), u16(10)
		if id != 1 && id != 2 && id != 4 || length == 0 || length > 512 || strings+off+length > len(table) {
			continue
		}
		raw := table[strings+off : strings+off+length]
		var r int
		var s string
		switch {
		case platform == 3 && (encoding == 1 || encoding == 0 || encoding == 10), platform == 0:
			r = 2
			if platform == 3 && language == 0x409 {
				r = 3
			}
			units := make([]uint16, len(raw)/2)
			for k := range units {
				units[k] = binary.BigEndian.Uint16(raw[2*k:])
			}
			s = string(utf16.Decode(units))
		case platform == 1 && encoding == 0:
			r = 1
			b := make([]rune, len(raw))
			for k, c := range raw {
				b[k] = rune(c)
				if c >= 0x80 {
					b[k] = '?'
				}
			}
			s = string(b)
		}
		if r > rank[id] {
			rank[id], best[id] = r, s
		}
	}
	if best[4] != "" {
		return best[4]
	}
	if best[1] != "" && best[2] != "" && best[2] != "Regular" {
		return best[1] + " " + best[2]
	}
	return best[1]
}

func (f *Face) lookup(r rune) int {
	g := 0
	if f.uni != nil {
		g = lookupGlyph(f.uni, int(r))
	}
	if g <= 0 && f.sym != nil {
		// A symbol font has its glyphs at U+F000 and on, and is written
		// with those codes or with the low byte alone.
		if g = lookupGlyph(f.sym, int(r)); g <= 0 && r < 0x100 {
			g = lookupGlyph(f.sym, int(r)|0xF000)
		}
	}
	if g < 0 || g > 0xFFFF {
		return 0
	}
	return g
}

// Glyph returns the glyph of a character by the program's cmap, 0 for
// none.
func (f *Face) Glyph(r rune) int {
	if r >= 0 && r < 0x100 {
		return int(f.latin[r])
	}
	return f.lookup(r)
}

// Advance returns how far glyph g advances along the line, as a
// fraction of the font size.
func (f *Face) Advance(g int) float64 {
	if g < 0 {
		g = 0
	}
	if g >= f.nH {
		g = f.nH - 1
	}
	return float64(binary.BigEndian.Uint16(f.hmtx[4*g:])) / f.units
}

// Height returns how far glyph g advances when it is set sideways: its
// advance height, or the height of the font's line when the program has
// no vertical metrics.
func (f *Face) Height(g int) float64 {
	if f.nV == 0 {
		return f.height
	}
	if g < 0 {
		g = 0
	}
	if g >= f.nV {
		g = f.nV - 1
	}
	return float64(binary.BigEndian.Uint16(f.vmtx[4*g:])) / f.units
}

// Rune returns the character glyph g shows by the program's cmap turned
// round, 0 for none.
func (f *Face) Rune(g int) rune {
	if g <= 0 || g >= len(f.chars) {
		return 0
	}
	return f.chars[g]
}
