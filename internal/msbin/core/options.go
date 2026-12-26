package core

import (
	"errors"
	"math"
)

var (
	ErrPasswordRequired = errors.New("password required")
	ErrWrongPassword    = errors.New("wrong password")
	ErrUnsupported      = errors.New("unsupported input")
	ErrMalformed        = errors.New("malformed input")
	ErrLimitExceeded    = errors.New("limit exceeded")
)

type Options struct {
	Limits                               Limits
	Images                               ImageMode
	Password                             string
	Spans, Cells, Rounded, UnusedMasters bool
}
type Limits struct {
	MaxTextBytes, MaxDecodedBytes int64
}

// ImageMode selects how much image information an extractor produces.
type ImageMode uint8

const (
	// ImagesMeta, the default, emits a block for every image, with what
	// the source says of it: its place, its dimensions, its alternative
	// text, and an ID by which the same image is known wherever it
	// occurs. An image is content: where it stands gives context, and
	// its alternative text is text its author wrote.
	ImagesMeta ImageMode = iota
	// ImagesData additionally fills Image.Data with the encoded bytes,
	// for a caller that looks at the pictures: the picture as the
	// document shows it, turned and mirrored as it is there (package
	// picture), where the library that reads the format says so. A
	// picture shown as it is stored has the bytes of the file, but for a
	// JPEG of printing inks (CMYK), which is made RGB.
	ImagesData
	ImagesNone
)
const DefaultMaxTextBytes = 256 << 20

// textPerInputByte is how much the default of Limits.MaxTextBytes grows
// for every byte of the input. Of 44 large files (up to 423 MB), those
// that need more than 256 MiB need at most 6.2 times their size beyond
// it, and one, a workbook, 9.5 times with the details of its cells
// (Options.Cells).
const textPerInputByte = 8

// TextLimit returns the limit on text (MaxTextBytes) for an input of size
// bytes: MaxTextBytes where it is positive, the largest int64 (no limit)
// where it is negative, and where it is zero the default, which is 256
// MiB and 8 times size. A size that is not known is 0; a negative one is
// taken as 0. A default that an int64 cannot hold is the largest int64.
//
// The limit is there for a small file that stands for far more than it
// is. A large file that holds a great deal of text is not one: a workbook
// of 78 MiB needs 743 MiB, an XML file of 154 MiB 783, and a limit that
// is the same for every size cut them. What a file may cost grows with
// it: a document may take 16 times the limit in memory (package
// limittest), so a hostile file of 100 MB, whose limit is 1,068 MB, may
// take about 17 GB. A service that reads files from strangers sets
// MaxTextBytes itself.
func (l Limits) TextLimit(size int64) int64 {
	def := int64(math.MaxInt64)
	if size = max(size, 0); size <= (math.MaxInt64-DefaultMaxTextBytes)/textPerInputByte {
		def = DefaultMaxTextBytes + textPerInputByte*size
	}
	return ResolveLimit(l.MaxTextBytes, def)
}

const (
	BlockCost  = 128
	RowCost    = 48
	CellCost   = 16
	DetailCost = 24
)

// ResolveLimit applies the Limits convention to one value: it returns def
// when v is zero, the largest int64 when v is negative, and v otherwise.
func ResolveLimit(v, def int64) int64 {
	switch {
	case v == 0:
		return def
	case v < 0:
		return math.MaxInt64
	}
	return v
}
