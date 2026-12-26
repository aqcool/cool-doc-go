// Package stored collects Visio recordsets.
package stored

import (
	"context"
	"errors"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/visio/opc"
	"github.com/aqcool/cool-doc-go/internal/visio/warn"
)

type Part struct {
	core.Part
	// Damaged names the parts that could not be read to their end.
	Damaged []string

	// Lost counts what the fixed bounds left out of it.
	Lost    warn.Lost
	room    *core.TextBudget
	cut     bool // the limit on text was reached
	limited bool // another limit left something out
	budget  bool // the decompression budget ran out

}

// NewPart starts the stored part, which is numbered number. What it holds
// is taken from the text budget in ctx.
func NewPart(ctx context.Context, number int) *Part {
	return &Part{Part: core.Part{Kind: core.PartStored, Number: number},
		room: core.TextBudgetFrom(ctx)}
}

// Room is the text budget the part takes from.
func (p *Part) Room() *core.TextBudget { return p.room }

func (p *Part) Cut() { p.cut = true }

// Limit records that a limit other than those on text and decompressed
// size left something out, with the warning that says what.
func (p *Part) Limit(message string) {
	if !p.limited {
		p.Warn(core.SeverityError, core.WarnLimitExceeded, message)
	}
	p.limited = true
}

// Note records a failure to read the named part of the package.
// Full reports whether a limit has stopped the reading.
func (p *Part) Full() bool { return p.cut || p.budget }

// note records a failure to read a part.
func (p *Part) Note(name string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, opc.ErrBudget):
		p.budget = true
	default:
		p.Damaged = append(p.Damaged, name)
	}
}

// Finish adds the part's warnings and completes it (gofastcore's
// Part.Finish). It reports whether a limit cut the reading short.
func (p *Part) Finish() (limited bool) {
	if p.budget {
		p.Warn(core.SeverityError, core.WarnLimitExceeded, core.DecodeLimitMessage("what the file stores is cut off there"))
	}
	if p.cut {
		p.Warn(core.SeverityError, core.WarnLimitExceeded, core.TextLimitMessage("what the file stores is cut off there"))
	}
	capped := p.Lost.Say(&p.Part)
	p.Part.Finish()
	return p.cut || p.budget || p.limited || capped
}
