// Package charset decodes Office text by Windows code page or font character set.
package charset

import "unicode/utf8"

// Encoding is one of the encodings this package decodes.
type Encoding uint8

const (
	UTF8 Encoding = iota
	UTF16LE
	UTF16BE
	Windows1252
	Windows874
	Windows1250
	Windows1251
	Windows1253
	Windows1254
	Windows1255
	Windows1256
	Windows1257
	Windows1258
	Macintosh
	ShiftJIS // code page 932
	GBK      // code page 936
	EUCKR    // code page 949
	Big5     // code page 950
	IBM866
	ISO8859_2
	ISO8859_3
	ISO8859_4
	ISO8859_5
	ISO8859_6
	ISO8859_7
	ISO8859_8
	ISO8859_10
	ISO8859_13
	ISO8859_14
	ISO8859_15
	ISO8859_16
	KOI8R
	KOI8U
	MacCyrillic
	EUCJP
	GB18030
	ISO2022JP
	IBM437 // code page 437, OEM United States (DOS)
	IBM850 // code page 850, OEM Multilingual Latin 1 (DOS)
)

var names = [...]string{
	UTF8: "utf-8", UTF16LE: "utf-16le", UTF16BE: "utf-16be", Windows1252: "windows-1252",
	Windows874: "windows-874", Windows1250: "windows-1250", Windows1251: "windows-1251",
	Windows1253: "windows-1253", Windows1254: "windows-1254", Windows1255: "windows-1255",
	Windows1256: "windows-1256", Windows1257: "windows-1257", Windows1258: "windows-1258",
	Macintosh: "macintosh", ShiftJIS: "shift_jis", GBK: "gbk", EUCKR: "euc-kr", Big5: "big5",
	IBM866: "ibm866", ISO8859_2: "iso-8859-2", ISO8859_3: "iso-8859-3", ISO8859_4: "iso-8859-4",
	ISO8859_5: "iso-8859-5", ISO8859_6: "iso-8859-6", ISO8859_7: "iso-8859-7", ISO8859_8: "iso-8859-8",
	ISO8859_10: "iso-8859-10", ISO8859_13: "iso-8859-13", ISO8859_14: "iso-8859-14", ISO8859_15: "iso-8859-15",
	ISO8859_16: "iso-8859-16", KOI8R: "koi8-r", KOI8U: "koi8-u", MacCyrillic: "x-mac-cyrillic",
	EUCJP: "euc-jp", GB18030: "gb18030", ISO2022JP: "iso-2022-jp",
	IBM437: "ibm437", IBM850: "ibm850",
}

func (e Encoding) String() string {
	if int(e) < len(names) {
		return names[e]
	}
	return "utf-8"
}

// single returns the upper half of a single-byte table encoding, or nil.
func (e Encoding) single() *[128]uint16 {
	switch e {
	case Windows874:
		return &cp874
	case Windows1250:
		return &cp1250
	case Windows1251:
		return &cp1251
	case Windows1253:
		return &cp1253
	case Windows1254:
		return &cp1254
	case Windows1255:
		return &cp1255
	case Windows1256:
		return &cp1256
	case Windows1257:
		return &cp1257
	case Windows1258:
		return &cp1258
	case Macintosh:
		return &macRoman
	case IBM866:
		return &ibm866
	case ISO8859_2:
		return &iso8859_2
	case ISO8859_3:
		return &iso8859_3
	case ISO8859_4:
		return &iso8859_4
	case ISO8859_5:
		return &iso8859_5
	case ISO8859_6:
		return &iso8859_6
	case ISO8859_7:
		return &iso8859_7
	case ISO8859_8:
		return &iso8859_8
	case ISO8859_10:
		return &iso8859_10
	case ISO8859_13:
		return &iso8859_13
	case ISO8859_14:
		return &iso8859_14
	case ISO8859_15:
		return &iso8859_15
	case ISO8859_16:
		return &iso8859_16
	case KOI8R:
		return &koi8r
	case KOI8U:
		return &koi8u
	case MacCyrillic:
		return &macCyrillic
	case IBM437:
		return &cp437
	case IBM850:
		return &cp850
	}
	return nil
}

// codePage returns the double-byte code page of e, or 0.
func (e Encoding) codePage() int {
	switch e {
	case ShiftJIS:
		return 932
	case GBK:
		return 936
	case EUCKR:
		return 949
	case Big5:
		return 950
	}
	return 0
}

// state is what decoding carries from one character to the next. Only
// ISO-2022-JP has any: the character set its escape sequences select, and
// whether the last thing read was an escape sequence.
type state struct {
	iso    uint8
	output bool
}

// noRune is the character of bytes that make none: an escape sequence.
const noRune = -1

// next decodes the character at src[s:]. It returns the character (noRune
// for none), a second character the same bytes stand for or 0, the number
// of source bytes taken, and whether the character is a U+FFFD for bytes
// that are not one.
func (st *state) next(src []byte, s int, enc Encoding) (r, mark rune, n int, bad bool) {
	if enc == ISO2022JP {
		r, n, bad = st.iso2022(src, s)
		return r, 0, n, bad
	}
	r, n, bad = decodeAt(src, s, enc)
	return r, markAt(src, s, enc), n, bad
}

// decodeAt decodes the character at src[s:] in enc, returning it, the
// number of source bytes it takes, and whether it was not valid (and is
// U+FFFD).
func decodeAt(src []byte, s int, enc Encoding) (rune, int, bool) {
	b := src[s]
	switch enc {
	case UTF8:
		r, n := utf8.DecodeRune(src[s:])
		if r == utf8.RuneError && n <= 1 {
			return utf8.RuneError, 1, true
		}
		return r, n, false
	case Windows1252:
		return win1252(b), 1, false
	case UTF16LE, UTF16BE:
		r, n := utf16At(src, s, enc == UTF16BE)
		return r, n, r == utf8.RuneError
	case EUCJP:
		if b < 0x80 {
			return rune(b), 1, false
		}
		return eucJPAt(src, s)
	case GB18030:
		if b < 0x80 {
			return rune(b), 1, false
		}
		return gb18030At(src, s)
	}
	if b < 0x80 {
		return rune(b), 1, false
	}
	if t := enc.single(); t != nil {
		if r := t[b-0x80]; r != 0 {
			return rune(r), 1, false
		}
		if b < 0xA0 {
			// The Encoding standard's indexes give the bytes 0x80 to
			// 0x9F a code page leaves undefined as the C1 control of the
			// same value.
			return rune(b), 1, false
		}
		return utf8.RuneError, 1, true
	}
	return dbcsAt(src, s, enc.codePage())
}

// dbcsAt decodes a character of double-byte code page cp at src[s:],
// whose first byte is not ASCII. A lead byte and a trail byte that do not
// make a character are U+FFFD; if the trail byte is ASCII it is read
// again as a character of its own, as the Encoding standard's decoders
// do.
func dbcsAt(src []byte, s int, cp int) (rune, int, bool) {
	t := dbcsTable(cp)
	b := src[s]
	if !isLead(cp, b) {
		if r := t.single[b-0x80]; r != 0 {
			return rune(r), 1, false
		}
		if cp == 932 && b == 0x80 {
			// The Encoding standard's Shift_JIS decoder reads 0x80 as
			// U+0080.
			return 0x80, 1, false
		}
		if cp == 936 && b == 0x80 {
			// Code page 936 and the Encoding standard's GBK decoder read
			// 0x80 as the euro sign; cp936.txt, made from Python's codec,
			// does not have it.
			return 0x20AC, 1, false
		}
		return utf8.RuneError, 1, true
	}
	if s+1 >= len(src) {
		return utf8.RuneError, 1, true
	}
	trail := src[s+1]
	if cp == 950 {
		// The pairs that decode to two code points; markAt gives the
		// second.
		if r, _ := big5Pair(b, trail); r != 0 {
			return r, 2, false
		}
	}
	if r := t.pair(b, trail); r != 0 {
		return r, 2, false
	}
	if r := userDefined(cp, b, trail); r != 0 {
		return r, 2, false
	}
	if trail < 0x80 {
		return utf8.RuneError, 1, true
	}
	return utf8.RuneError, 2, true
}

// userDefined returns the Private Use Area character the Encoding
// standard gives a lead and trail byte in a user-defined area that the
// code page tables leave out, or 0.
func userDefined(cp int, lead, trail byte) rune {
	switch cp {
	case 932:
		// Shift_JIS pointers 8836 to 10715: lead bytes 0xF0 to 0xF9,
		// trail bytes 0x40 to 0x7E and 0x80 to 0xFC, to U+E000 onwards.
		if lead < 0xF0 || lead > 0xF9 || trail < 0x40 || trail == 0x7F || trail > 0xFC {
			return 0
		}
		off := 0x40
		if trail > 0x7F {
			off = 0x41
		}
		return 0xE000 + rune(lead-0xF0)*188 + rune(int(trail)-off)
	case 936:
		// GBK's user-defined areas, as GB 18030 and the Encoding
		// standard's index-gb18030 map them.
		switch {
		case lead >= 0xAA && lead <= 0xAF && trail >= 0xA1 && trail <= 0xFE:
			return 0xE000 + rune(lead-0xAA)*94 + rune(trail-0xA1)
		case lead >= 0xF8 && lead <= 0xFE && trail >= 0xA1 && trail <= 0xFE:
			return 0xE234 + rune(lead-0xF8)*94 + rune(trail-0xA1)
		case lead >= 0xA1 && lead <= 0xA7 && trail >= 0x40 && trail <= 0xA0 && trail != 0x7F:
			off := rune(trail - 0x40)
			if trail > 0x7F {
				off--
			}
			return 0xE4C6 + rune(lead-0xA1)*96 + off
		}
	}
	return 0
}

// isLead reports whether b is a lead byte of double-byte code page cp.
func isLead(cp int, b byte) bool {
	switch cp {
	case 932:
		return b >= 0x81 && b <= 0x9F || b >= 0xE0 && b <= 0xFC
	case 936, 949, 950:
		return b >= 0x81 && b <= 0xFE
	}
	return false
}

// utf16At decodes the UTF-16 code unit, or surrogate pair, at src[s:].
// An unpaired surrogate or an odd final byte is U+FFFD.
func utf16At(src []byte, s int, be bool) (rune, int) {
	unit := func(i int) (rune, bool) {
		if i+1 >= len(src) {
			return 0, false
		}
		if be {
			return rune(src[i])<<8 | rune(src[i+1]), true
		}
		return rune(src[i+1])<<8 | rune(src[i]), true
	}
	u, ok := unit(s)
	if !ok {
		return utf8.RuneError, len(src) - s
	}
	switch {
	case u >= 0xD800 && u < 0xDC00:
		if v, ok := unit(s + 2); ok && v >= 0xDC00 && v < 0xE000 {
			return 0x10000 + (u-0xD800)<<10 + (v - 0xDC00), 4
		}
		return utf8.RuneError, 2
	case u >= 0xDC00 && u < 0xE000:
		return utf8.RuneError, 2
	}
	return u, 2
}

// win1252High is windows-1252 for bytes 0x80 to 0x9F, as the WHATWG
// Encoding standard's index-windows-1252 gives it. The five bytes it
// leaves undefined map to the C1 control of the same value.
var win1252High = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}

func win1252(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		return win1252High[b-0x80]
	}
	return rune(b)
}

// C1 returns the character a numeric character reference to a C1 control
// stands for, as the HTML standard's table gives it (the windows-1252
// character of that byte), and false for any other code point or for one
// of the five C1 values the table leaves alone. Package clean reads
// every such code point in text by it, however the file wrote it (the
// text conventions of the README).
func C1(r rune) (rune, bool) {
	if r < 0x80 || r >= 0xA0 {
		return 0, false
	}
	m := win1252High[r-0x80]
	return m, m != r
}
