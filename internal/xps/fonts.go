package xps

import (
	"bytes"
	"io"
	"math"
	"strings"
	"sync"

	"github.com/aqcool/cool-doc-go/internal/msbin/core/opc"
	"github.com/aqcool/cool-doc-go/internal/xps/font"
)

// The fonts of a document.
//
// A page names its fonts by their parts (FontUri), and the face of a
// collection by its fragment. A font is read once for the document and
// shared by the pages that use it, within bounds on what the document
// keeps of its fonts: the font parts it reads (maxFontParts), the faces
// it reads from them (maxFaces), and the bytes of the programs and the
// faces it keeps, all together (maxFontBytes). A font past a bound is not
// read, and the text set in it is placed by the advances the page states,
// as for one the package does not have.

const (
	// maxFontParts bounds the font parts of the package that are read.
	maxFontParts = 1 << 12
	// maxFaces bounds the faces read from them.
	maxFaces = 1 << 12
	// maxFontBytes bounds what is kept of them: the programs read, and
	// what each face keeps (font.Face.Bytes), all together.
	maxFontBytes int64 = 256 << 20
	// maxPageFonts bounds the fonts that one page names that are looked
	// up: past them, its text is placed by the advances the page states.
	maxPageFonts = 1 << 12
)

// fontResult is what a page was given for a font it names.
type fontResult uint8

const (
	fontUsed       fontResult = iota + 1 // the face was read
	fontUnreadable                       // the package does not have it, or it cannot be read
	fontRefused                          // a bound left it out
)

// FontAsk is a font that a page names, as the page first names it: the
// part and the face its fragment numbers, and what the page was given.
type FontAsk struct {
	part  string
	index int
	// slot is set when the part was read for the document: its bytes
	// (size) are counted with the first page that uses it (FontUse).
	slot   bool
	size   int64
	result fontResult
}

// askKey is a font as a page names it.
type askKey struct {
	part  string
	index int
}

// fontKey is a face of a part: the index is 0 but for a collection.
type fontKey struct {
	part  string
	index int
}

// programFacts is what reading a font part gives, which depends on the
// part alone (and on the document's limit on decompressed bytes).
type programFacts struct {
	size int64 // the bytes read, counted with the first page that uses it
	ok   bool  // a program that may be used
	cut  bool  // longer than font.MaxFaceBytes, read as far as that
	ttc  bool  // a collection: its faces are told apart by their index
}

// faceFacts is what reading a face from its program gives.
type faceFacts struct {
	ok   bool  // a face was read
	past bool  // a table it reads lies past the first MaxFaceBytes of the program
	cost int64 // font.Face.Bytes
}

// fontCache is what the document has read of its fonts, for all the
// pages read side by side: the fonts given out first come first, within
// the bounds. It never lets go of what it keeps.
type fontCache struct {
	programs map[string]*cachedProgram
	faces    map[fontKey]*cachedFace
	bytes    int64
}

type cachedProgram struct {
	once  sync.Once
	facts programFacts
	data  []byte // the program, when it is kept
	kept  bool
}

type cachedFace struct {
	once  sync.Once
	facts faceFacts
	face  *font.Face // when it is kept
	kept  bool
}

// fontName returns the part a FontUri written in the part source names,
// and the face its fragment numbers.
func fontName(source string, uri []byte) (part string, index int) {
	target := string(uri)
	if i := strings.IndexByte(target, '#'); i >= 0 {
		for _, c := range target[i+1:] {
			if c < '0' || c > '9' || index > 1<<16 {
				index = 0
				break
			}
			index = index*10 + int(c-'0')
		}
		target = target[:i]
	}
	return opc.Resolve(source, target), index
}

// cachedFont returns what the document has read of the font that a page
// names, reading it if it may: the face, when it is used, and the ask
// with what the page was given. A part that the package does not have
// takes no room.
func (d *Document) cachedFont(part string, index int) (*font.Face, FontAsk) {
	a := FontAsk{part: part, index: index}
	if !d.pkg.Has(part) {
		a.result = fontUnreadable
		return nil, a
	}
	c := &d.fonts
	d.mu.Lock()
	p := c.programs[part]
	if p == nil {
		if len(c.programs) >= maxFontParts {
			d.mu.Unlock()
			a.result = fontRefused
			return nil, a
		}
		if c.programs == nil {
			c.programs = map[string]*cachedProgram{}
		}
		p = &cachedProgram{}
		c.programs[part] = p
	}
	d.mu.Unlock()
	p.once.Do(func() { d.loadProgram(p, part) })
	a.slot, a.size = true, p.facts.size
	switch {
	case !p.facts.ok:
		a.result = fontUnreadable
		return nil, a
	case !p.kept:
		a.result = fontRefused
		return nil, a
	}
	key := fontKey{part, 0}
	if p.facts.ttc {
		key.index = index
	}
	d.mu.Lock()
	e := c.faces[key]
	if e == nil {
		if len(c.faces) >= maxFaces {
			d.mu.Unlock()
			a.result = fontRefused
			return nil, a
		}
		if c.faces == nil {
			c.faces = map[fontKey]*cachedFace{}
		}
		e = &cachedFace{}
		c.faces[key] = e
	}
	d.mu.Unlock()
	e.once.Do(func() { d.loadFace(e, p, key.index) })
	a.result = faceResult(e.facts, e.kept)
	return e.face, a
}

// loadProgram reads the program of a part into the cache, and keeps it
// if there is room.
func (d *Document) loadProgram(p *cachedProgram, part string) {
	facts, data := d.readProgram(part)
	c := &d.fonts
	d.mu.Lock()
	defer d.mu.Unlock()
	p.facts = facts
	if facts.ok && c.bytes+facts.size <= maxFontBytes {
		c.bytes += facts.size
		p.data, p.kept = data, true
	}
}

// loadFace reads face index of a program the cache keeps into the
// cache, and keeps it if there is room.
func (d *Document) loadFace(e *cachedFace, p *cachedProgram, index int) {
	face, facts := readFace(p.data, index, p.facts)
	c := &d.fonts
	d.mu.Lock()
	defer d.mu.Unlock()
	e.facts = facts
	if facts.ok && c.bytes+facts.cost <= maxFontBytes {
		c.bytes += facts.cost
		e.face, e.kept = face, true
	}
}

// faceResult is what a page is given for a face: used when it is kept,
// refused when a bound left it out, unreadable when it cannot be read.
func faceResult(f faceFacts, kept bool) fontResult {
	switch {
	case kept:
		return fontUsed
	case f.ok || f.past:
		return fontRefused
	}
	return fontUnreadable
}

// readFace reads face index of a program.
func readFace(data []byte, index int, p programFacts) (*font.Face, faceFacts) {
	face, past := font.NewFaceOf(data, index, p.cut)
	if face == nil {
		return nil, faceFacts{past: past}
	}
	return face, faceFacts{ok: true, cost: face.Bytes()}
}

// readProgram reads the font program of a part: no more of it than one
// byte past font.MaxFaceBytes, or than one byte past the limit on
// decompressed bytes. A program longer than the limit is not used (the
// page that uses it is the one at which the document ends); one longer
// than MaxFaceBytes is used only for the faces whose tables all lie in
// its first MaxFaceBytes (font.NewFaceOf). What is read does not depend
// on what else the document has read.
func (d *Document) readProgram(part string) (programFacts, []byte) {
	var f programFacts
	most := int64(font.MaxFaceBytes) + 1
	if d.limit < math.MaxInt64/2 {
		most = min(most, d.limit+1)
	}
	if most <= 0 {
		return f, nil
	}
	rc, err := d.pkg.Open(part)
	if err != nil {
		return f, nil
	}
	defer rc.Close()
	// Read into a buffer of the size the archive declares, when that is
	// less, so that what is kept is what was read.
	n := most
	if size := d.pkg.Size(part); size >= 0 && size < most {
		n = size + 1
	}
	data := make([]byte, n)
	k, err := io.ReadFull(rc, data)
	switch {
	case err == nil && n < most:
		// More than the archive declares.
		var more []byte
		more, err = io.ReadAll(io.LimitReader(rc, most-n))
		data = append(data, more...)
		k = len(data)
	case err == io.ErrUnexpectedEOF || err == io.EOF:
		err = nil
	}
	data = data[:k]
	if cap(data)-k > 64 {
		data = append(make([]byte, 0, k), data...)
	}
	f.size = int64(k)
	if d.limit < math.MaxInt64/2 && f.size > d.limit {
		return f, nil
	}
	if err != nil && k < 64 {
		return f, nil
	}
	if f.size > int64(font.MaxFaceBytes) {
		data, f.cut = data[:font.MaxFaceBytes], true
	}
	// The first 32 bytes of an obfuscated font are combined with the
	// identifier that is the name of its part. The content type says
	// which fonts are; a program that is one as it stands is left alone,
	// and one that is not is tried the other way, whatever the type says.
	if !sfnt(data) || d.pkg.ContentType(part) == typeObfuscated {
		if head, ok := clearHead(data, part); ok && sfnt(head[:]) {
			copy(data, head[:])
		}
	}
	f.ok = true
	f.ttc = bytes.HasPrefix(data, []byte("ttcf"))
	return f, data
}

// pageFonts is what the reader of one page keeps of the fonts the page
// names: each once, with what it was given, so that a font is the same
// font everywhere on the page.
type pageFonts struct {
	index map[askKey]int32
	faces []*font.Face
	parts map[string]bool // the parts counted in PageInfo.Fonts

}

// reset makes p ready for another page.
func (p *pageFonts) reset() {
	clear(p.index)
	clear(p.faces)
	p.faces = p.faces[:0]
	clear(p.parts)

}

// face returns the font of a FontUri written in the part source, as the
// page is given it (nil for none), and notes it in the page's asks and
// its fonts (PageInfo).
func (r *reader) face(source string, uri []byte) *font.Face {
	part, index := fontName(source, uri)
	pf := &r.w.fonts
	if i, ok := pf.index[askKey{part, index}]; ok {
		return pf.faces[i]
	}
	info := r.info
	if len(info.Asks) >= maxPageFonts {
		info.PageFontsCut++
		return nil
	}
	face, ask := r.d.cachedFont(part, index)
	if pf.index == nil {
		pf.index = map[askKey]int32{}
	}
	pf.index[askKey{part, index}] = int32(len(info.Asks))
	pf.faces = append(pf.faces, face)
	info.Asks = append(info.Asks, ask)
	switch {
	case ask.result == fontRefused:
		info.FontsCut++
	case face != nil && face.CmapCut():
		info.CmapsCut++
	}
	// The program, counted once for the page.
	if ask.slot && ask.size > 0 && !pf.parts[part] {
		if pf.parts == nil {
			pf.parts = map[string]bool{}
		}
		pf.parts[part] = true
		info.Fonts = append(info.Fonts, FontUse{Part: part, Bytes: ask.size})
	}
	return face
}
