package msbin

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/cfb"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/clean"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/envelope"
	"github.com/aqcool/cool-doc-go/internal/msbin/detect"
)

func identify(r io.ReaderAt, size int64) (*cfb.File, detect.Info, error) {
	start := make([]byte, min(size, 512))
	if n, err := r.ReadAt(start, 0); err != nil && err != io.EOF {
		return nil, detect.Info{}, fmt.Errorf("msbin: reading the input: %w: %w", err, core.ErrMalformed)
	} else {
		start = start[:n]
	}
	f, err := cfb.Open(r, size)
	switch {
	case errors.Is(err, cfb.ErrNotCompound):
		if bytes.HasPrefix(start, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
			return nil, detect.Info{}, fmt.Errorf("msbin: a compound file cut off inside its header (%d bytes): %w", size, core.ErrMalformed)
		}
		return nil, detect.Bare(start), nil
	case errors.Is(err, cfb.ErrLimit):
		return nil, detect.Info{}, fmt.Errorf("msbin: %s: %w", clean.Label(err.Error()), core.ErrLimitExceeded)
	case err != nil:
		return nil, detect.Info{}, fmt.Errorf("msbin: a compound file that cannot be read: %s: %w", clean.Label(err.Error()), core.ErrMalformed)
	}
	return f, detect.Compound(f), nil
}

// refusal is the error for a file that is not read, saying what it is.
func refusal(in detect.Info) error {
	if in.Unread != nil {
		return fmt.Errorf("msbin: a .%s file whose document cannot be read: %s: %w", in.Format, clean.Label(in.Unread.Error()), core.ErrMalformed)
	}
	what := "the file is not a compound file, and so none of the binary Office formats (.doc, .xls, .ppt)"
	switch {
	case in.Format != "" && in.Read && in.Encryption != "":
		what = in.Version + " file, encrypted in a way the file does not state: not read"
	case in.Format != "" && in.Version != "":
		what = in.Version + " file: this generation of the format is not read"
	case in.Format != "":
		what = "a ." + in.Format + " file of a generation the file does not state: not read"
	case in.Envelope != envelope.None:
		// The words are go-fast-core's, the same in go-fast-ooxml and
		// go-fast-pdf: the package may be an XPS document as well as an
		// Office Open XML one.
		what = envelope.Message(in.Envelope, "package")
	case in.Other != "":
		what = "the file is " + in.Other + ", not one of the binary Office formats (.doc, .xls, .ppt)"
	}
	return fmt.Errorf("msbin: %s: %w", what, core.ErrUnsupported)
}
