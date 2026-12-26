package dml

import (
	"math"

	"github.com/aqcool/cool-doc-go/internal/msbin/core/picture"
)

// EMU is the number of English Metric Units, in which drawings are
// measured, to a point.
const EMU = 12700.0

// Matrix is an affine map of the plane: a point (x, y) goes to
// (A*x + C*y + E, B*x + D*y + F). It is how the place of a shape inside
// groups that are themselves moved, scaled, turned and mirrored is
// worked out.
type Matrix struct{ A, B, C, D, E, F float64 }

// Identity maps every point to itself.
var Identity = Matrix{A: 1, D: 1}

// Then returns the map that applies m first and outer after it.
func (m Matrix) Then(outer Matrix) Matrix {
	return Matrix{
		A: outer.A*m.A + outer.C*m.B,
		B: outer.B*m.A + outer.D*m.B,
		C: outer.A*m.C + outer.C*m.D,
		D: outer.B*m.C + outer.D*m.D,
		E: outer.A*m.E + outer.C*m.F + outer.E,
		F: outer.B*m.E + outer.D*m.F + outer.F,
	}
}

// Apply returns where m takes the point (x, y).
func (m Matrix) Apply(x, y float64) (float64, float64) { return m.apply(x, y) }

func (m Matrix) apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.E, m.B*x + m.D*y + m.F
}

// Turn returns the position nearest to how a picture that m places is
// shown.
func (m Matrix) Turn() picture.Turn { return picture.Of(m.A, m.B, m.C, m.D) }

type Rect struct{ X0, Y0, X1, Y1 float64 }

// maxExtent bounds the coordinates this package will state, in points.
// Anything further out is a file playing with numbers.
const maxExtent = 1e7

// Bounds returns the smallest upright rectangle around a box of the
// given size once m has placed it. upright says the box itself still has
// its sides along the axes, so that the rectangle is the box. ok is
// false if the result is not a sensible place.
func (m Matrix) Bounds(w, h float64) (r Rect, upright, ok bool) {
	r = Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4][2]float64{{0, 0}, {w, 0}, {0, h}, {w, h}} {
		x, y := m.apply(p[0], p[1])
		if !(math.Abs(x) <= maxExtent && math.Abs(y) <= maxExtent) {
			return Rect{}, false, false
		}
		r.X0, r.Y0, r.X1, r.Y1 = min(r.X0, x), min(r.Y0, y), max(r.X1, x), max(r.Y1, y)
	}
	const eps = 1e-9
	scale := math.Abs(m.A) + math.Abs(m.B) + math.Abs(m.C) + math.Abs(m.D)
	upright = math.Abs(m.B)+math.Abs(m.C) <= eps*scale || math.Abs(m.A)+math.Abs(m.D) <= eps*scale
	return r, upright, true
}

// Contains reports whether r covers all of inner.
func (r Rect) Contains(inner Rect) bool {
	return r.X0 <= inner.X0 && r.Y0 <= inner.Y0 && r.X1 >= inner.X1 && r.Y1 >= inner.Y1
}

// Overlaps reports whether r and other share any area.
func (r Rect) Overlaps(other Rect) bool {
	return r.X0 < other.X1 && other.X0 < r.X1 && r.Y0 < other.Y1 && other.Y0 < r.Y1
}
