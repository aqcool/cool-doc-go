package msbin

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/cfb"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/clean"
	"github.com/aqcool/cool-doc-go/internal/msbin/detect"
	"github.com/aqcool/cool-doc-go/internal/msbin/doc"
	"github.com/aqcool/cool-doc-go/internal/msbin/mtef"
	"github.com/aqcool/cool-doc-go/internal/msbin/ppt"
	"github.com/aqcool/cool-doc-go/internal/msbin/unit"
	"github.com/aqcool/cool-doc-go/internal/msbin/xls"
)

type file struct {
	opts                      core.Options
	cf                        *cfb.File
	info                      detect.Info
	opened                    []core.Warning
	wordData, word, wordTable []byte
	deck, pictures            []byte
	drawings                  unit.Stream
	currentEdit               uint32
	deckStream, bookName      string
	book                      []byte
	bookStream                unit.Stream
}

// stream opens a stream at the root of the file as the readers see it.
func (f *file) stream(name string) (unit.Stream, error) {
	return f.cf.Open(name)
}

// reader opens the reader of the file's format on it. A later reading
// goes through the same steps as the first, so that it meets every limit
// where the first did.
func (f *file) reader() (unit.Source, error) {
	if f.word != nil && f.info.Version != detect.Word97 {
		cfg := doc.Config{Stream: "WordDocument"}
		d, err := doc.Open6(f.word, &f.opts, cfg)
		if err != nil {
			return nil, fmt.Errorf("msbin: the Word document cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		return d, nil
	}
	if f.word != nil {
		data := func() []byte {
			if f.wordData != nil {
				return f.wordData // decrypted
			}
			s, err := f.stream("Data")
			if err != nil {
				return nil
			}
			b, _, _ := unit.ReadAll(s, s.Size())
			return b
		}
		cfg := doc.Config{Data: data, Equation: f.wordEquation, Chart: f.wordChart, LinkedObject: f.wordLinked}
		// The table stream the document names, read once.
		table := func(name string) []byte {
			if f.wordTable == nil {
				if s, err := f.stream(name); err == nil {
					f.wordTable, _, _ = unit.ReadAll(s, s.Size())
				}
				if f.wordTable == nil {
					f.wordTable = []byte{}
				}
			}
			return f.wordTable
		}
		d, err := doc.OpenStreams(f.word, table, &f.opts, cfg)
		if err != nil {
			return nil, fmt.Errorf("msbin: the Word document cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		return d, nil
	}
	if f.deck != nil {
		cfg := ppt.Config{Pictures: f.pictures, Drawings: f.drawings, CurrentEdit: f.currentEdit, Chart: f.graph, Equation: equationOf, Stream: f.deckStream}
		return ppt.Open(f.deck, &f.opts, cfg), nil
	}
	if f.book != nil || f.bookStream != nil {
		cfg := xls.Config{MaxCells: maxCells, PivotCache: f.pivotCache, Stream: f.bookName}
		if f.bookStream != nil {
			return xls.OpenStream(f.bookStream, f.bookStream.Size(), &f.opts, cfg), nil
		}
		return xls.Open(f.book, &f.opts, cfg), nil
	}
	// Every format that is opened has loaded its stream by now.
	return nil, fmt.Errorf("msbin: a %s file with no stream to read: %w", f.info.Format, core.ErrMalformed)
}

// pivotCache returns the stream of a workbook's pivot cache with the
// given number ([MS-XLS] 2.1.7.12): named by its number in four
// hexadecimal digits, in the _SX_DB_CUR storage, or _SX_DB in a workbook
// of Excel 5 or 95. It is nil where there is none. path is the path the
// stream is opened by in the compound file.
func (f *file) pivotCache(id uint16, biff5 bool) (data []byte, path string) {
	storage := "_SX_DB_CUR"
	if biff5 {
		storage = "_SX_DB"
	}
	for _, name := range []string{fmt.Sprintf("%04X", id), fmt.Sprintf("%04x", id)} {
		if !f.cf.Has(storage, name) || f.cf.IsStorage(storage, name) {
			continue
		}
		s, err := f.cf.Open(storage, name)
		if err != nil {
			return nil, ""
		}
		data, _, err := unit.ReadAll(s, s.Size())
		if err != nil {
			return nil, ""
		}
		return data, storage + "/" + name
	}
	return nil, ""
}

// graph reads a slide's embedded ODF or Microsoft Graph chart.
func (f *file) graph(ctx context.Context, storage []byte, odf bool) (blocks []core.Block, cut, ok bool) {
	cf, err := cfb.Open(bytes.NewReader(storage), int64(len(storage)))
	if err != nil {
		return nil, false, false
	}
	if odf {
		return odChart(ctx, cf)
	}
	return f.graphIn(ctx, cf)
}

// wordChart reads a local embedded chart from Word's object pool.
func (f *file) wordChart(ctx context.Context, id uint32, odf bool) (blocks []core.Block, cut, ok bool) {
	key := "_" + strconv.FormatUint(uint64(id), 10)
	if odf {
		return odChart(ctx, f.cf, "ObjectPool", key)
	}
	return f.graphIn(ctx, f.cf, "ObjectPool", key)
}

// graphIn reads the chart in the storage of a compound file at path (its
// root for none).
func (f *file) graphIn(ctx context.Context, cf *cfb.File, path ...string) (blocks []core.Block, cut, ok bool) {
	in := func(name string) []string { return append(append([]string(nil), path...), name) }
	stream := in("Workbook")
	s, err := cf.Open(stream...)
	if err != nil {
		stream = in("Book")
		if s, err = cf.Open(stream...); err != nil {
			return nil, false, false
		}
	}
	data, _, err := unit.ReadAll(s, s.Size())
	if err != nil && len(data) == 0 {
		return nil, false, false
	}
	book := xls.Open(data, &f.opts, xls.Config{MaxCells: maxCells})
	if book.Stored() == 0 {
		return nil, false, false // no sheet, only what is stored
	}
	res := book.Read(ctx, 0)
	for _, b := range res.Part.Blocks {
		switch {
		case b.Kind == core.KindCaption:
			blocks = append(blocks, b)
		case b.Attrs[core.AttrRole] == core.RoleChart:
			// Its columns' cells are the chart's own data sheet: in the
			// object's workbook stream, named where the file has a path
			// to it (a Word document's object), none where it has not
			// (a presentation's, a record of its stream).
			if t := b.Table; t != nil && t.ColLocs != nil {
				if len(path) == 0 {
					t.ColLocs = nil
				} else {
					// A name with a control character is written as
					// core.PathEscape writes it.
					at := core.PathEscape(strings.Join(stream, "/"))
					if !core.PathOK(at) {
						// A stream whose name is no path (not valid
						// UTF-8): the columns' cells cannot be placed
						// in it.
						t.ColLocs = nil
					}
					for i := range t.ColLocs {
						if t.ColLocs[i].Range != "" {
							t.ColLocs[i].Path = at
						}
					}
				}
			}
			blocks, ok = append(blocks, b), true
		}
	}
	return blocks, res.Tally.Limited, ok
}

// wordLinked returns a function that reports whether the object of a
// Word document with the given number is a link to a file outside,
// wordEquation reads the equation of the object of a Word document with
// the given number: the storage of that number among its objects.
func (f *file) wordEquation(id uint32) (text string, unmapped int, ok bool) {
	return equationIn(f.cf, "ObjectPool", "_"+strconv.FormatUint(uint64(id), 10))
}

// equationOf reads the equation an embedded object holds, a compound
// file given whole, into its linear form.
func equationOf(storage []byte) (text string, unmapped int, ok bool) {
	cf, err := cfb.Open(bytes.NewReader(storage), int64(len(storage)))
	if err != nil {
		return "", 0, false
	}
	return equationIn(cf)
}

// equationIn reads the equation in the storage of a compound file at
// path: the stream the Equation Editor and MathType keep it in.
func equationIn(cf *cfb.File, path ...string) (text string, unmapped int, ok bool) {
	s, err := cf.Open(append(append([]string(nil), path...), mtef.Stream)...)
	if err != nil {
		return "", 0, false
	}
	data, cut, err := unit.ReadAll(s, mtef.MaxBytes)
	if cut || err != nil {
		return "", 0, false
	}
	b, ok := mtef.Native(data)
	if !ok {
		return "", 0, false
	}
	return mtef.Linear(b)
}

// load reads into memory the stream the reader of the file's format
// reads whole: a document's, a presentation's, and a workbook's where it
// is encrypted or cannot be read throughout. The stream is no larger
// than the file, whose size the caller bounds.
func (f *file) load() error {
	if f.info.Format == detect.Doc {
		s, err := f.stream("WordDocument")
		if err != nil {
			return fmt.Errorf("msbin: the document's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		data, _, err := unit.ReadAll(s, s.Size())
		if err != nil && len(data) == 0 {
			return fmt.Errorf("msbin: the document's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		if err != nil {
			f.opened = append(f.opened, core.Warning{Code: core.WarnInputRepaired, Severity: core.SeverityWarning,
				Message: fmt.Sprintf("the document's stream breaks off after %d of %d bytes; what was read of it is used", len(data), s.Size())})
		}
		if data == nil {
			data = []byte{} // an empty stream is still the document's
		}
		f.word = data
		if f.info.Encryption != "" {
			// An encrypted document: its table stream, which the flags
			// of its first bytes name, and its data stream are read and
			// decrypted with it.
			read := func(name string) []byte {
				b := []byte{}
				if s, err := f.stream(name); err == nil {
					if got, _, _ := unit.ReadAll(s, s.Size()); got != nil {
						b = got
					}
				}
				return b
			}
			if f.info.Version == detect.Word97 {
				name := "0Table"
				if len(data) > 11 && data[11]&0x02 != 0 {
					name = "1Table"
				}
				f.wordTable = read(name)
			}
			f.wordData = read("Data")
			return f.decryptWord(f.wordTable, f.wordData)
		}
		return nil
	}
	if f.info.Format == detect.Ppt {
		// A presentation saved for PowerPoint 95 and 97 both keeps the
		// one this library reads in a storage of its own.
		var in []string
		if f.cf.Has(detect.DualStorage, "PowerPoint Document") {
			in = []string{detect.DualStorage}
		}
		open := func(name string) (unit.Stream, error) { return f.cf.Open(append(in[:len(in):len(in)], name)...) }
		s, err := open("PowerPoint Document")
		if err != nil {
			return fmt.Errorf("msbin: the presentation's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		data, _, err := unit.ReadAll(s, s.Size())
		if err != nil && len(data) == 0 {
			return fmt.Errorf("msbin: the presentation's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
		}
		if err != nil {
			f.opened = append(f.opened, core.Warning{Code: core.WarnInputRepaired, Severity: core.SeverityWarning,
				Message: fmt.Sprintf("the presentation's stream breaks off after %d of %d bytes; what was read of it is used", len(data), s.Size())})
		}
		if data == nil {
			data = []byte{} // an empty stream is still a presentation's
		}
		f.deck = data
		f.deckStream = strings.Join(append(in[:len(in):len(in)], "PowerPoint Document"), "/")
		// Where the last edit is: the Current User stream says.
		if cu, err := open("Current User"); err == nil {
			var head [20]byte
			if n, _ := cu.ReadAt(head[:], 0); n == len(head) {
				f.currentEdit = binary.LittleEndian.Uint32(head[16:])
			}
		}
		// The pictures of the shapes. Where they are not asked for, those
		// that are drawings of Windows are read all the same, for the text
		// in them; the others then only where the file is decrypted.
		if s, err := open("Pictures"); err == nil {
			if f.opts.Images == core.ImagesNone && f.info.Encryption == "" {
				f.drawings = s
			} else {
				f.pictures, _, _ = unit.ReadAll(s, s.Size())
			}
		}
		if f.info.Encryption != "" {
			return f.decryptDeck()
		}
		return nil
	}
	if f.info.Format != detect.Xls {
		return nil
	}
	name := "Workbook"
	if !f.cf.Has(name) {
		name = "Book"
	}
	f.bookName = name
	s, err := f.stream(name)
	if err != nil {
		return fmt.Errorf("msbin: the workbook's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
	}
	// A workbook that is not encrypted, and whose stream can be read
	// throughout, is not held in memory: each sheet reads its own
	// records of it.
	if whole, ok := s.(interface{ Whole() bool }); ok && f.info.Encryption == "" && whole.Whole() {
		f.bookStream = s
		return nil
	}
	data, _, err := unit.ReadAll(s, s.Size())
	if err != nil && len(data) == 0 {
		return fmt.Errorf("msbin: the workbook's stream cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
	}
	if err != nil {
		f.opened = append(f.opened, core.Warning{Code: core.WarnInputRepaired, Severity: core.SeverityWarning,
			Message: fmt.Sprintf("the workbook's stream breaks off after %d of %d bytes; what was read of it is used", len(data), s.Size())})
	}
	if data == nil {
		data = []byte{} // an empty stream is still the workbook's
	}
	f.book = data
	if f.info.Encryption != "" {
		return f.decryptBook()
	}
	return nil
}

// A linked object has bit 0 set in its OLE stream (MS-OLEDS 2.3.3).
func (f *file) wordLinked(id uint32) bool {
	stream, err := f.cf.Open("ObjectPool", "_"+strconv.FormatUint(uint64(id), 10), "\x01Ole")
	if err != nil {
		return false
	}
	var head [8]byte
	n, _ := stream.ReadAt(head[:], 0)
	return n == 8 && binary.LittleEndian.Uint32(head[4:])&1 != 0
}
