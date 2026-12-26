package xps

import (
	"fmt"
	"math"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

// Piece is a single run or image on a fixed page, in points from the top left.
type Piece struct {
	Text, Image string
	Box         [4]float64
	Mark        int32
	Hidden      bool
}

type Output struct {
	Pieces []Piece
	Err    error
	Left   int
	height float64
}

func (out *Output) Full() bool { return out.Err != nil }

func (out *Output) Warn(severity core.Severity, code, message string) {
	if severity != core.SeverityError || out.Full() {
		return
	}
	kind := core.ErrMalformed
	if code == core.WarnLimitExceeded {
		kind = core.ErrLimitExceeded
	}
	out.Err = fmt.Errorf("%w: %s", kind, message)
}

func (out *Output) add(p Piece, m matrix, r [4]float64) {
	if out.Full() || p.Text == "" && p.Image == "" {
		return
	}
	out.Left -= len(p.Text) + len(p.Image) + core.BlockCost
	if out.Left < 0 || len(out.Pieces) >= 100000 {
		out.Err = core.ErrLimitExceeded
		return
	}
	p.Box = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, x := range []float64{r[0], r[2]} {
		for _, y := range []float64{r[1], r[3]} {
			a, b := x*m[0]+y*m[2]+m[4], out.height-(x*m[1]+y*m[3]+m[5])
			p.Box = [4]float64{min(a, p.Box[0]), min(b, p.Box[1]), max(a, p.Box[2]), max(b, p.Box[3])}
		}
	}
	out.Pieces = append(out.Pieces, p)
}
