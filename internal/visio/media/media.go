// Package media reads what a document carries besides its text: pictures
// and embedded files. Word, Excel, PowerPoint and Visio packages hold both
// the same way.
package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // sizes of pictures are read from their headers
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"strings"
	"sync"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/clean"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/metafile"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/picture"
	"github.com/aqcool/cool-doc-go/internal/visio/opc"
)

// Picture is a picture as a package stores it. Format is the format its
// header is in, as go-fast-core's picture.Format has it ("png", "jpeg"),
// "" where the standard library can read none. Info is what a drawing of
// Windows (WMF, EMF) holds, nil for any other file.
type Picture struct {
	core.Image
	Format string
	Info   *metafile.Info
}

// IsDrawing reports whether a part is a drawing of Windows (WMF or EMF)
// by its name or its content type, which do not differ from what it is in
// any of the files looked at. A compressed one (WMZ, EMZ) is none.
func IsDrawing(pkg *opc.Package, name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".wmf", ".emf":
		return true
	}
	mime := strings.ToLower(pkg.ContentType(name))
	return strings.HasPrefix(mime, "image/") && (strings.HasSuffix(mime, "wmf") || strings.HasSuffix(mime, "emf"))
}

// Place makes b, a block that shows the picture, describe it as the
// document shows it, and returns the note with the text it draws, which
// follows b, and whether there is one: go-fast-core's metafile.Info.Place.
// b has no image with ImagesNone.
func (p *Picture) Place(marks *picture.Marks, b *core.Block, c picture.Cut, t picture.Turn) (note core.Block, ok bool) {
	if p.Info != nil {
		return p.Info.Place(marks, b, p.ID, c, t)
	}
	if b.Image != nil {
		marks.Place(b.Image, p.Format, c, t)
	}
	return note, false
}

// Image describes the picture in the named part: its name in the archive,
// its type, its size in pixels where the format is one the standard
// library can read a header of, and with ImagesData its bytes as stored.
// A drawing of Windows is read whole whatever mode is, for the text in it,
// which is held against the text budget that ctx carries (metafile.Read).
// The error is opc.ErrBudget if the decompression budget ran out, that of ctx
// if it is done, and nil otherwise: a picture that cannot be read is still
// named. What comes with an error is not all there is, and is not kept.
func Image(ctx context.Context, pkg *opc.Package, name string, mode core.ImageMode) (*Picture, error) {
	img := &Picture{Image: core.Image{ID: pkg.Label(pkg.Written(name)), MIME: pkg.Label(pkg.ContentType(name))}}
	if !pkg.Has(name) {
		return img, nil
	}
	rc, err := pkg.Open(name)
	if err != nil {
		return img, nil
	}
	defer rc.Close()
	if drawing := IsDrawing(pkg, name); drawing || mode == core.ImagesData {
		buf := memory.Get().(*bytes.Buffer)
		defer func() {
			if buf.Cap() <= maxKept {
				buf.Reset()
				memory.Put(buf)
			}
		}()
		size, from := max(pkg.Size(name), 0), &stopping{ctx, rc}
		buf.Grow(int(min(size, maxKept/2)) + bytes.MinRead)
		var err error
		if size > maxKept/2 {
			// The size is what the archive says. Once this much of it is
			// there, the room for the rest is made at once, and not twice
			// as much each time, which copies all of it each time.
			if _, err = io.CopyN(buf, from, maxKept/2); err == nil {
				buf.Grow(int(min(size, maxGrown)-maxKept/2) + bytes.MinRead)
			}
		}
		if err == nil {
			_, err = buf.ReadFrom(from)
		} else if err == io.EOF {
			err = nil // shorter than the archive says
		}
		if ended := ctx.Err(); ended != nil {
			return img, ended
		}
		if err != nil {
			return img, budget(err)
		}
		data := buf.Bytes()
		if drawing {
			if img.Info, err = metafile.Read(ctx, data); err != nil && ctx.Err() != nil {
				return img, ctx.Err()
			}
		}
		if mode == core.ImagesData {
			img.Data = bytes.Clone(data)
		}
		if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			img.Width, img.Height, img.Format = cfg.Width, cfg.Height, picture.Format(format, cfg)
		}
		return img, nil
	}
	// Only the header is needed for the size.
	cfg, format, err := image.DecodeConfig(io.LimitReader(rc, 1<<20))
	if err == nil {
		img.Width, img.Height, img.Format = cfg.Width, cfg.Height, picture.Format(format, cfg)
		return img, nil
	}
	if pkg.Spent() {
		// The decoders give an error of their own for a header cut short.
		return img, opc.ErrBudget
	}
	return img, nil
}

// memory is what pictures are decompressed into, used again by the next.
// No more than maxKept bytes of one are kept for it.
var memory = sync.Pool{New: func() any { return new(bytes.Buffer) }}

const maxKept = 4 << 20

// maxGrown bounds the room made for one picture because of the size the
// archive gives for it. A larger one is read as well, its room made as it
// comes.
const maxGrown = 64 << 20

// stopping is r until ctx is done.
type stopping struct {
	ctx context.Context
	r   io.Reader
}

func (s *stopping) Read(b []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.r.Read(b)
}

func budget(err error) error {
	if errors.Is(err, opc.ErrBudget) {
		return opc.ErrBudget
	}
	return nil
}

func Links(opts *core.Options) bool { return true }

// The names the formats give a picture's alternative text, which an
// AltNote carries in Attrs["attribute"]: the format's own name of the
// attribute, or of the value, the text was read from.
const (
	// AltDescr is descr, the alternative text of a drawing's properties:
	// wp:docPr in a Word document, p:cNvPr on a slide, xdr:cNvPr in a
	// sheet's drawing.
	AltDescr = "descr"
	// AltTitle is title, the title Word keeps beside the description in
	// wp:docPr, read where there is no description.
	AltTitle = "title"
	// AltVML is alt, the alternative text of a VML shape (v:shape and
	// its like), and AltVMLTitle o:title, that of its picture
	// (v:imagedata), in the drawings Word wrote before 2007 and still
	// writes for older readers.
	AltVML      = "alt"
	AltVMLTitle = "o:title"
	// AltRichValue is Text, the key of the value that holds the
	// alternative text of a picture placed in a cell of a sheet, among
	// the keys of its rich value (xl/richData).
	AltRichValue = "Text"
)

// AltNote returns what is kept of a picture with Options.ImagesNone: its
// alternative text, text its author wrote, as a note of type attribute
// with the format's own name for the text in Attrs["attribute"] (one of
// the names above), as go-fast-core's README has it (The model, note
// types; Options). The caller puts it where the image block would stand,
// with the location the image block would have and the display reasons
// the image block would carry (a picture declared hidden, one in hidden
// text), and gives none for a picture with no alternative text (HasAlt).
// Nothing else of the picture is carried over: not where it links to,
// its name or its size. As every attribute note it has no display reason
// of its own and carries those the file declares for its element
// (go-fast-core's README, note types): it stands for the picture, and
// says of it what the image block would say.
func AltNote(alt, attribute string) core.Block {
	return core.Block{Kind: core.KindNote, Text: alt,
		Attrs: map[string]string{core.AttrNoteType: core.NoteAttribute, "attribute": attribute}}
}

// HasAlt reports whether a picture's alternative text is text to keep
// with Options.ImagesNone: one that is empty or all white space gives no
// note.
func HasAlt(alt string) bool { return clean.TrimSpace(alt) != "" }

// OfPicture reports whether b is a note of what a picture says: its
// alternative text (AltNote), or the text that a drawing of Windows draws.
// A part that holds pictures and nothing else is part.image_only whatever
// Options.Images is, so the readers do not count it as the part's text.
// No other attribute note of the library has one of these names (a
// signature line's are o:suggestedsigner and its like, a validation's
// prompt, error and their titles).
func OfPicture(b *core.Block) bool {
	if b.Kind != core.KindNote {
		return false
	}
	switch b.Attrs[core.AttrNoteType] {
	case core.NotePictureText:
		return true
	case core.NoteAttribute:
	default:
		return false
	}
	switch b.Attrs["attribute"] {
	case AltDescr, AltTitle, AltVML, AltVMLTitle, AltRichValue:
		return true
	}
	return false
}
