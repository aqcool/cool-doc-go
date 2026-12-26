package charset

import (
	"strings"
	"unicode/utf8"
)

var labels = map[string]Encoding{
	"unicode-1-1-utf-8": UTF8, "unicode11utf8": UTF8, "unicode20utf8": UTF8,
	"utf-8": UTF8, "utf8": UTF8, "x-unicode20utf8": UTF8,

	"csunicode": UTF16LE, "iso-10646-ucs-2": UTF16LE, "ucs-2": UTF16LE,
	"unicode": UTF16LE, "unicodefeff": UTF16LE, "utf-16": UTF16LE, "utf-16le": UTF16LE,
	"unicodefffe": UTF16BE, "utf-16be": UTF16BE,

	"ansi_x3.4-1968": Windows1252, "ascii": Windows1252, "cp1252": Windows1252,
	"cp819": Windows1252, "csisolatin1": Windows1252, "ibm819": Windows1252,
	"iso-8859-1": Windows1252, "iso-ir-100": Windows1252, "iso8859-1": Windows1252,
	"iso88591": Windows1252, "iso_8859-1": Windows1252, "iso_8859-1:1987": Windows1252,
	"l1": Windows1252, "latin1": Windows1252, "us-ascii": Windows1252,
	"windows-1252": Windows1252, "x-cp1252": Windows1252, "x-user-defined": Windows1252,

	"dos-874": Windows874, "iso-8859-11": Windows874, "iso8859-11": Windows874,
	"iso885911": Windows874, "tis-620": Windows874, "windows-874": Windows874,

	"cp1250": Windows1250, "windows-1250": Windows1250, "x-cp1250": Windows1250,
	"cp1251": Windows1251, "windows-1251": Windows1251, "x-cp1251": Windows1251,
	"cp1253": Windows1253, "windows-1253": Windows1253, "x-cp1253": Windows1253,
	"cp1254": Windows1254, "csisolatin5": Windows1254, "iso-8859-9": Windows1254,
	"iso-ir-148": Windows1254, "iso8859-9": Windows1254, "iso88599": Windows1254,
	"iso_8859-9": Windows1254, "iso_8859-9:1989": Windows1254, "l5": Windows1254,
	"latin5": Windows1254, "windows-1254": Windows1254, "x-cp1254": Windows1254,
	"cp1255": Windows1255, "windows-1255": Windows1255, "x-cp1255": Windows1255,
	"cp1256": Windows1256, "windows-1256": Windows1256, "x-cp1256": Windows1256,
	"cp1257": Windows1257, "windows-1257": Windows1257, "x-cp1257": Windows1257,
	"cp1258": Windows1258, "windows-1258": Windows1258, "x-cp1258": Windows1258,

	"csmacintosh": Macintosh, "mac": Macintosh, "macintosh": Macintosh, "x-mac-roman": Macintosh,

	"csshiftjis": ShiftJIS, "ms932": ShiftJIS, "ms_kanji": ShiftJIS, "shift-jis": ShiftJIS,
	"shift_jis": ShiftJIS, "sjis": ShiftJIS, "windows-31j": ShiftJIS, "x-sjis": ShiftJIS,

	"chinese": GBK, "csgb2312": GBK, "csiso58gb231280": GBK, "gb2312": GBK, "gb_2312": GBK,
	"gb_2312-80": GBK, "gbk": GBK, "iso-ir-58": GBK, "x-gbk": GBK,

	"cseuckr": EUCKR, "csksc56011987": EUCKR, "euc-kr": EUCKR, "iso-ir-149": EUCKR,
	"korean": EUCKR, "ks_c_5601-1987": EUCKR, "ks_c_5601-1989": EUCKR, "ksc5601": EUCKR,
	"ksc_5601": EUCKR, "windows-949": EUCKR,

	"big5": Big5, "big5-hkscs": Big5, "cn-big5": Big5, "csbig5": Big5, "x-x-big5": Big5,
}

// Lookup returns the encoding a label names, if it is one decoded here.
// The label is matched after trimming ASCII whitespace and lowercasing.
func Lookup(label string) (Encoding, bool) {
	e, ok := labels[strings.ToLower(strings.Trim(label, "\t\n\f\r "))]
	return e, ok
}

// extraLabels are names in use that the Encoding Standard does not list:
// those of Windows code pages that mail programs and XML declarations
// write, ISO-2022-JP's, whose decoder the standard defines, and the IANA
// names and aliases of the DOS code pages 437 and 850, which the standard
// does not have.
var extraLabels = map[string]Encoding{
	"cp874": Windows874, "x-cp874": Windows874,
	"cp932": ShiftJIS, "cp936": GBK, "windows-936": GBK,
	"cp949": EUCKR, "cp950": Big5, "windows-950": Big5,
	"cp10000": Macintosh,
	"latin9":  ISO8859_15, "latin-9": ISO8859_15,
	"iso-2022-jp": ISO2022JP, "csiso2022jp": ISO2022JP,
	"ibm437": IBM437, "cp437": IBM437, "437": IBM437, "cspc8codepage437": IBM437,
	"ibm850": IBM850, "cp850": IBM850, "850": IBM850, "cspc850multilingual": IBM850,
}

// The labels of singlebyte.go and the extra ones are looked up with the
// others.
func init() {
	for l, e := range singleLabels {
		labels[l] = e
	}
	for l, e := range extraLabels {
		labels[l] = e
	}
}
func (st *state) step(src []byte, s int, enc Encoding) (dec, n int) {
	r, mark, n, _ := st.next(src, s, enc)
	return runeLen(r) + markLen(mark), n
}

// runeLen is the length utf8.AppendRune gives r: none for noRune, U+FFFD's
// for any other rune it cannot encode.
func runeLen(r rune) int {
	if r == noRune {
		return 0
	}
	if n := utf8.RuneLen(r); n > 0 {
		return n
	}
	return 3
}

// markLen is the length of a second character, 0 for none.
func markLen(mark rune) int {
	if mark == 0 {
		return 0
	}
	return runeLen(mark)
}

// appendRune appends r and mark, which may be noRune or 0 for none.
func appendRune(dst []byte, r, mark rune) []byte {
	if r != noRune {
		dst = utf8.AppendRune(dst, r)
	}
	if mark != 0 {
		dst = utf8.AppendRune(dst, mark)
	}
	return dst
}
