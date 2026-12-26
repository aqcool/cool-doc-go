package reader

import (
	"crypto/sha256"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/metafile"
)

// drawing is a drawing of Windows (WMF, EMF) that the document has read.
type drawing struct {
	// id is the ID of its first picture. RTF holds a picture again at every
	// place that shows it, as a header does in every section; by the ID of
	// the first, the text of equal ones is given once (metafile.Texts).
	id   string
	info *metafile.Info
}

// drawn reads what p draws, a picture that the file says is a drawing of
// Windows and whose ID is id. Equal pictures are read once.
func (r *reader) drawn(p *pict, id string) drawing {
	sum := sha256.Sum256(p.data)
	d, ok := r.drawings[sum]
	if !ok {
		d.id = id
		// An error says that it is none, or that the context has ended, and
		// the reading with it.
		d.info, _ = metafile.Read(r.ctx, p.data)
		if r.drawings == nil {
			r.drawings = map[[sha256.Size]byte]drawing{}
		}
		r.drawings[sum] = d
	}
	return d
}

// drawnText makes b, which shows the picture p with the given ID, describe
// the drawing d as it is shown (metafile.Info.Place), and returns the note
// with the text that it draws, if it draws any.
func (r *reader) drawnText(d drawing, p *pict, b *core.Block, id string) []core.Block {
	if d.info == nil {
		return nil
	}
	r.remarks.Add(d.id, d.info)
	note, ok := d.info.Place(&r.marks, b, id, p.cutOff(), 0)
	if !ok {
		return nil
	}
	note.Attrs[core.AttrPicture] = r.marks.StoredID(d.id)
	return []core.Block{note}
}

// pictureText reports whether b is the text drawn in a picture.
func pictureText(b *core.Block) bool {
	return b.Kind == core.KindNote && b.Attrs[core.AttrNoteType] == core.NotePictureText
}
