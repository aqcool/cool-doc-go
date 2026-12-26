package charset

import (
	"bytes"
	"strings"
)

// ligatures are the letters of the Latin ligatures U+FB00 to U+FB06.
// Text leaves this library with the letters and never with the ligature
// character, whichever of the two a file states: "fi" is what a reader
// sees and what a search looks for, and the single glyph is how a font
// happens to draw it.
//
// So with the Arabic presentation forms, U+FB50 to U+FDFF and U+FE70 to
// U+FEFF (arabicforms_gen.go): the form of a letter at the start, in the
// middle or at the end of a word is the letter, and a ligature its
// letters. They are the shapes a font draws, which some files give as
// the text of their glyphs.
var ligatures = [...]string{"ff", "fi", "fl", "ffi", "ffl", "st", "st"}

const ligatureFirst, ligatureLast = 0xFB00, 0xFB06

// formLetters returns the letters of a ligature or a presentation form;
// false for any other character.
func formLetters(r rune) (string, bool) {
	switch {
	case r >= ligatureFirst && r <= ligatureLast:
		return ligatures[r-ligatureFirst], true
	case r >= arabicFormsFirst && r <= arabicFormsLast:
		i := r - arabicFormsFirst
		if t := arabicFormText[arabicFormOffs[i]:arabicFormOffs[i+1]]; t != "" {
			return t, true
		}
	}
	return "", false
}

// formAt returns the letters of the ligature or presentation form that
// b starts with. All are three bytes in UTF-8, the first of them 0xEF.
func formAt[T string | []byte](b T) (string, bool) {
	if len(b) < 3 || b[0] != 0xEF || b[1]&0xC0 != 0x80 || b[2]&0xC0 != 0x80 {
		return "", false
	}
	return formLetters(rune(b[1]&0x3F)<<6 | rune(b[2]&0x3F) | 0xF000)
}

// Letters returns s with the ligatures and presentation forms written as
// their letters.
func Letters(s string) string {
	i := 0
	for {
		k := strings.IndexByte(s[i:], 0xEF)
		if k < 0 {
			return s
		}
		i += k
		if _, ok := formAt(s[i:]); ok {
			break
		}
		i++
	}
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	sb.WriteString(s[:i])
	for i < len(s) {
		if t, ok := formAt(s[i:]); ok {
			sb.WriteString(t)
			i += 3
			continue
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

// LettersIn does to b[from:] what Letters does to a string and returns
// b, which can have become shorter or longer.
func LettersIn(b []byte, from int) []byte {
	i := from
	for {
		k := bytes.IndexByte(b[i:], 0xEF)
		if k < 0 {
			return b
		}
		i += k
		if _, ok := formAt(b[i:]); ok {
			break
		}
		i++
	}
	// The letters of a form can be longer than it: they are written
	// apart and copied back.
	tail := make([]byte, 0, len(b)-i+16)
	for j := i; j < len(b); {
		if t, ok := formAt(b[j:]); ok {
			tail = append(tail, t...)
			j += 3
			continue
		}
		tail = append(tail, b[j])
		j++
	}
	return append(b[:i], tail...)
}
