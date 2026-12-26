package stored

import (
	"context"
	"fmt"
	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/unit"
	"github.com/aqcool/cool-doc-go/internal/msbin/warn"
	"strconv"
	"strings"
)

// Part is a stored part being made.
type Part struct {
	core.Part
	// Damaged names what could not be read to its end.
	Damaged []string

	// Lost counts what the fixed bounds left out of it.
	Lost warn.Lost

	room      *core.TextBudget
	cut       bool // the limit on text was reached
	budget    bool // the decode budget ran out
	undecoded int  // characters of macro code not decoded
	codePages []int
	noSource  int  // modules of a VBA project with no source text
	sawImage  bool // it has pictures that were not asked for
}

// SawImage says the part has pictures that were not asked for
// (ImagesNone), for which it has no block: a part of pictures and
// nothing else is part.image_only whatever Options.Images is.
func (p *Part) SawImage() { p.sawImage = true }

// CountUnread adds to t what the part counts as content that is not
// read: the modules of a VBA project whose source text is empty.
func (p *Part) CountUnread(t *unit.Tally) {
	if p.noSource > 0 {
		if t.Unread == nil {
			t.Unread = map[string]int{}
		}
		t.Unread[unit.UnreadNoSource] += p.noSource
	}
}

// NewPart starts the stored part, which is numbered number. What it holds
// is taken from the text budget in ctx.
func NewPart(ctx context.Context, number int) *Part {
	return &Part{Part: core.Part{Kind: core.PartStored, Number: number},
		room: core.TextBudgetFrom(ctx)}
}

// Room is the text budget the part takes from.
func (p *Part) Room() *core.TextBudget { return p.room }

// Add adds a block, taking its cost from the budget. It reports false,
// and adds nothing more, once the budget has run out. Spaces and line
// breaks at the ends of the text of a block other than code are left
// out, as everywhere in a document (code is verbatim); a block with no
// text left is not added.
func (p *Part) Add(b core.Block) bool {
	if b.Kind != core.KindCode {
		if t := strings.TrimSpace(b.Text); len(t) != len(b.Text) {
			b.Text = t
		}
	}
	if b.Text == "" && b.Table == nil {
		return !p.Full()
	}
	if p.Full() || !p.room.Take(core.BlockCost+len(b.Text)) {
		p.cut = true
		return false
	}
	p.Blocks = append(p.Blocks, b)
	return true
}

// Cut records that the limit on text cut something short.
func (p *Part) Cut() { p.cut = true }

// Spent records that the decode budget ran out before something was read.
func (p *Part) Spent() { p.budget = true }

// Full reports whether a limit has stopped the reading.
func (p *Part) Full() bool { return p.cut || p.budget }

// Finish adds the part's warnings and completes it (core's
// Part.Finish). It reports whether a limit cut the reading short.
func (p *Part) Finish() (limited bool) {
	if p.budget {
		p.Warn(core.SeverityError, core.WarnLimitExceeded, core.DecodeLimitMessage("what the file stores is cut off there"))
	}
	if p.cut {
		p.Warn(core.SeverityError, core.WarnLimitExceeded, core.TextLimitMessage("what the file stores is cut off there"))
	}
	if p.undecoded > 0 {
		pages := make([]string, len(p.codePages))
		for i, cp := range p.codePages {
			pages[i] = strconv.Itoa(cp)
		}
		p.Warn(core.SeverityWarning, core.WarnTextUnmappedGlyphs, fmt.Sprintf(
			"%d characters of macro code in code page %s, which it does not define or which is not known here, are U+FFFD", p.undecoded, strings.Join(pages, ", ")))
	}
	capped := p.Lost.Say(&p.Part)
	// Pictures alone (a master's no slide follows) are image_only.
	text, image := false, p.sawImage
	for i := range p.Blocks {
		// A picture's alternative text, kept where pictures are not
		// asked for, stands for the picture.
		if p.Blocks[i].Kind == core.KindImage || unit.OfPicture(&p.Blocks[i]) {
			image = true
		} else {
			text = true
		}
	}
	switch {
	case text:
	case image:
		p.Warn(core.SeverityWarning, core.WarnPartImageOnly, "")
	default:
		p.Warn(core.SeverityInfo, core.WarnPartNoText, "")
	}
	p.Part.Finish()
	return p.cut || p.budget || capped
}
