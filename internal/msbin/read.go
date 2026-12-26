// Package msbin decodes binary Office files one body, worksheet or slide at a time.
// The local port and its source versions are documented in README.md.
package msbin

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/visio/opc"
	"github.com/aqcool/cool-doc-go/internal/visio/vsd"

	"github.com/aqcool/cool-doc-go/internal/rtf/reader"
	"github.com/aqcool/cool-doc-go/internal/rtf/token"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/metafile"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/picture"
	"github.com/aqcool/cool-doc-go/internal/msbin/unit"
)

const (
	maxCells = 1_000_000
	maxParts = 4096
)

// Read emits one body, sheet or slide at a time, skipping the optional stored part.
func Read(data []byte, format, password string, maxDecoded, maxPart int64, emit func(*core.Part) error) error {
	limits := core.Limits{MaxTextBytes: 64 << 20, MaxDecodedBytes: cmp.Or(maxDecoded, 256<<20)}
	ctx, room := core.WithTextBudgetFor(context.Background(), limits, int64(len(data)))
	defer room.Close()
	ctx, decoded := core.WithDecodeBudget(ctx, limits, limits.MaxDecodedBytes)
	defer decoded.Close()
	if format == "rtf" {
		data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
		if !bytes.HasPrefix(data, []byte("{\\rtf")) || len(data) < 7 || data[5] < '0' || data[5] > '9' || data[len(data)-1] != '}' {
			return fmt.Errorf("invalid RTF envelope: %w", core.ErrMalformed)
		}
		part, err := reader.Read(ctx, bytes.NewReader(data), reader.Config{
			Opts: &core.Options{Images: core.ImagesData, Limits: limits}, Text: room, Decode: decoded, MaxGroupDepth: 512,
			Raw: &token.Raw{Open: func() io.Reader { return bytes.NewReader(data) }},
		})
		if err != nil {
			return err
		}
		if err := checkWarnings(part.Warnings); err != nil {
			return err
		}
		return emit(part)
	}
	if format == "vsdx" {
		size := int64(len(data))
		pkg, err := opc.Open(bytes.NewReader(data), size, opc.Limits{MaxDecodedBytes: limits.MaxDecodedBytes, MaxMembers: 10000, MaxPartBytes: maxPart})
		if err != nil {
			return err
		}
		main, kind, mime, err := pkg.Main()
		if err != nil {
			return err
		}
		if kind != opc.Vsdx {
			return fmt.Errorf("expected Visio, found %s: %w", kind, core.ErrUnsupported)
		}
		dr := vsd.Open(pkg, main, &core.Options{Images: core.ImagesData, Limits: limits}, vsd.Config{Size: size, MaxCells: maxCells, Stencil: strings.HasPrefix(mime, "application/vnd.ms-visio.stencil")})
		if err := readParts(ctx, dr, dr.Len(), emit); err != nil {
			return err
		}
		if pkg.Spent() {
			return core.ErrLimitExceeded
		}
		return nil
	}
	cf, info, err := identify(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if cf == nil || !info.Read || info.Encryption == "encrypted" {
		return refusal(info)
	}
	if info.Format != format {
		return fmt.Errorf("expected %s, found %s: %w", format, info.Format, core.ErrUnsupported)
	}
	if cf.Damaged != "" {
		return fmt.Errorf("%w: %s", core.ErrMalformed, cf.Damaged)
	}
	f := file{cf: cf, info: info, opts: core.Options{Images: core.ImagesData, Rounded: true, Password: password, Limits: limits}}
	if err := f.load(); err != nil {
		return err
	}
	if err := checkWarnings(f.opened); err != nil {
		return err
	}
	src, err := f.reader()
	if err != nil {
		return err
	}
	count := src.Len()
	if n := src.Stored(); n >= 0 {
		count = n
	}
	return readParts(ctx, src, count, emit)
}

func readParts(ctx context.Context, src unit.Source, count int, emit func(*core.Part) error) error {
	if count > maxParts {
		return fmt.Errorf("%w: %d parts", core.ErrLimitExceeded, count)
	}
	images := picture.NewDelivery(ctx, 1)
	defer images.Close()
	var drawn metafile.Texts
	tallies := make([]*unit.Tally, 0, count)
	src.Begin()
	for i := 0; i < count; i++ {
		images.Enter()
		result := src.Read(ctx, i)
		images.Leave()
		part := &result.Part
		if !drawn.Part(ctx, part) || result.Limited || src.Limited() {
			return fmt.Errorf("part %d: %w", i+1, core.ErrLimitExceeded)
		}
		// Finish pending transforms before handing a part to the caller.
		if !images.Part(part, result.Marks, nil) || !images.End() {
			return fmt.Errorf("part %d: image processing interrupted", i+1)
		}
		if err := checkWarnings(part.Warnings); err != nil {
			return fmt.Errorf("part %d: %w", i+1, err)
		}
		tally := result.Tally
		tallies = append(tallies, &tally)
		if err := emit(part); err != nil {
			return err
		}
	}
	return checkWarnings(src.Summary(tallies))
}

func checkWarnings(warnings []core.Warning) error {
	for _, w := range warnings {
		if w.Code == core.WarnLimitExceeded {
			return fmt.Errorf("%w: %s", core.ErrLimitExceeded, w.Message)
		}
		repaired := w.Code == core.WarnInputRepaired && w.Severity == core.SeverityWarning
		if repaired || w.Severity == core.SeverityError || w.Code == core.WarnInputStreamDamaged {
			return fmt.Errorf("%w (%s): %s", core.ErrMalformed, w.Code, w.Message)
		}
	}
	return nil
}
