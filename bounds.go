package postgis

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.laravel.com/db"
)

// Bounds is a rectangle of longitudes and latitudes, such as the visible part
// of a map. As a field that a request's query string fills, it reads the
// "west,south,east,north" text that map libraries send:
//
//	type MapQuery struct {
//		BBox postgis.Bounds `json:"bbox"`
//	}
//
//	filters, err := r.Query[MapQuery]()
//
// A West greater than East crosses the 180th meridian. Longitudes beyond it,
// which a map that has been panned around the world sends, are wrapped.
//
// The zero Bounds is none, and an error to use. A query string without bounds,
// or with some that Laravel can't read and so ignores, leaves the field at that.
type Bounds struct {
	West, South, East, North float64
	// SRID is the reference system of the numbers. Zero is [WGS84]. In any
	// other, West is less than East.
	SRID int
}

// InputError is a value that a query can't use, such as [Bounds] whose south is
// north of its north. It renders as a 400 Bad Request, since the value is
// usually from one.
type InputError struct{ message string }

func (e *InputError) Error() string { return "postgis: " + e.message }

// StatusCode returns 400, the status the error renders with.
func (e *InputError) StatusCode() int { return 400 }

func inputError(format string, args ...any) error {
	return &InputError{message: fmt.Sprintf(format, args...)}
}

// ParseBounds reads "west,south,east,north", as GeoJSON orders a bbox. An error
// is an [*InputError].
func ParseBounds(text string) (Bounds, error) {
	parts := strings.Split(text, ",")
	if len(parts) != 4 {
		return Bounds{}, inputError("bounds are four numbers, west,south,east,north, not %q", text)
	}
	var v [4]float64
	for i, part := range parts {
		var err error
		if v[i], err = strconv.ParseFloat(strings.TrimSpace(part), 64); err != nil {
			return Bounds{}, inputError("bounds are four numbers, west,south,east,north, not %q", text)
		}
	}
	b := Bounds{West: v[0], South: v[1], East: v[2], North: v[3]}
	_, err := b.boxes()

	return b, err
}

// UnmarshalText reads the bounds as [ParseBounds] does.
func (b *Bounds) UnmarshalText(text []byte) error {
	parsed, err := ParseBounds(string(text))
	if err != nil {
		return err
	}
	*b = parsed

	return nil
}

// MarshalText returns the bounds as "west,south,east,north".
func (b Bounds) MarshalText() ([]byte, error) {
	out := appendNumber(nil, b.West)
	for _, v := range [...]float64{b.South, b.East, b.North} {
		out = appendNumber(append(out, ','), v)
	}

	return out, nil
}

// box is the west and east of a rectangle that doesn't cross the 180th
// meridian.
type box struct{ west, east float64 }

// boxes returns the one or two rectangles that the bounds are.
func (b Bounds) boxes() ([]box, error) {
	for _, v := range [...]float64{b.West, b.South, b.East, b.North} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, inputError("bounds are finite numbers, not %v", v)
		}
	}
	if b == (Bounds{SRID: b.SRID}) {
		return nil, inputError("the bounds are missing, or aren't west,south,east,north")
	}
	if b.South > b.North {
		return nil, inputError("the bounds' south, %v, is north of their north, %v", b.South, b.North)
	}
	if b.SRID != 0 && b.SRID != WGS84 {
		if b.West > b.East {
			return nil, inputError("the bounds' west, %v, is east of their east, %v", b.West, b.East)
		}
		return []box{{b.West, b.East}}, nil
	}

	if b.East-b.West >= 360 {
		return []box{{-180, 180}}, nil
	}
	west, east := wrap(b.West), wrap(b.East)
	if west > east {
		return []box{{west, 180}, {-180, east}}, nil
	}

	return []box{{west, east}}, nil
}

// wrap returns a longitude as one from -180 to 180.
func wrap(longitude float64) float64 {
	if longitude >= -180 && longitude <= 180 {
		return longitude
	}
	wrapped := math.Mod(longitude+180, 360)
	if wrapped < 0 {
		wrapped += 360
	}

	return wrapped - 180
}

// InBounds matches shapes whose bounding box meets bounds, which is how to
// read the rows for the visible part of a map. A shape that isn't a point may
// match with only its bounding box inside: add [Intersects] where that
// matters.
//
// It compares a geography as a geometry, because the edges of a geography's
// box curve with the globe, which leaves out rows that a flat map shows. Make
// an index for that with [CreateBoundsIndex].
//
// Bounds that can't be used fail the query with an [*InputError].
func InBounds[O Operand](o O, bounds Bounds) Predicate {
	of := operandOf(o)

	return Predicate{render: func(c *columns) db.Expr {
		boxes, err := bounds.boxes()
		if err != nil {
			return raw("?::bool", invalid{err})
		}
		srid := bounds.SRID
		if srid == 0 {
			srid = WGS84
		}

		column := of(c).sql
		var out db.Expr
		for i, box := range boxes {
			one := raw("?::geometry && ST_MakeEnvelope(?::float8, ?::float8, ?::float8, ?::float8, ?::int)", column, box.west, bounds.South, box.east, bounds.North, srid)
			if i == 0 {
				out = one
				continue
			}
			out = raw("(? or ?)", out, one)
		}
		return out
	}}
}
