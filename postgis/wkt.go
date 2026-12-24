package postgis

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// WKT returns g as well-known text, such as "POINT (13.405 52.52)" or
// "POINT Z (13.405 52.52 34)". It leaves out the SRID, which [EWKT] has.
func WKT(g Geometry) string {
	g, err := unwrap(g)
	if err != nil {
		return "<nil>"
	}

	return string(appendWKT(nil, g))
}

// EWKT returns g as well-known text after its SRID, such as
// "SRID=4326;POINT (13.405 52.52)". The SRID of a geometry with [NoSRID] is 0,
// since [ParseWKT] takes text without one as [WGS84].
func EWKT(g Geometry) string {
	g, err := unwrap(g)
	if err != nil {
		return "<nil>"
	}

	return "SRID=" + strconv.Itoa(g.SRID()) + ";" + WKT(g)
}

func appendWKT(out []byte, g Geometry) []byte {
	layout := g.Layout()
	out = append(out, strings.ToUpper(g.Type().String())...)
	if layout != XY {
		out = append(append(out, ' '), strings.TrimPrefix(layout.String(), "XY")...)
	}
	out = append(out, ' ')

	switch g := g.(type) {
	case Point:
		if g.empty {
			return append(out, "EMPTY"...)
		}
		return append(appendCoordText(append(out, '('), g.coord(), layout), ')')
	case LineString:
		return appendCoordsText(out, g.Coords, layout)
	case Polygon:
		return appendRingsText(out, g.Rings, layout)
	case MultiPoint:
		return appendList(out, g.Coords, func(out []byte, c Coord) []byte {
			return append(appendCoordText(append(out, '('), c, layout), ')')
		})
	case MultiLineString:
		return appendRingsText(out, g.Lines, layout)
	case MultiPolygon:
		return appendList(out, g.Polygons, func(out []byte, rings [][]Coord) []byte {
			return appendRingsText(out, rings, layout)
		})
	case GeometryCollection:
		return appendList(out, g.Geometries, func(out []byte, member Geometry) []byte {
			member, err := unwrap(member)
			if err != nil {
				return append(out, "<nil>"...)
			}
			return appendWKT(out, member)
		})
	}

	return out
}

func appendList[T any](out []byte, items []T, appendItem func([]byte, T) []byte) []byte {
	if len(items) == 0 {
		return append(out, "EMPTY"...)
	}
	out = append(out, '(')
	for i, item := range items {
		if i > 0 {
			out = append(out, ", "...)
		}
		out = appendItem(out, item)
	}

	return append(out, ')')
}

func appendCoordsText(out []byte, coords []Coord, layout Layout) []byte {
	return appendList(out, coords, func(out []byte, c Coord) []byte { return appendCoordText(out, c, layout) })
}

func appendRingsText(out []byte, rings [][]Coord, layout Layout) []byte {
	return appendList(out, rings, func(out []byte, ring []Coord) []byte { return appendCoordsText(out, ring, layout) })
}

func appendCoordText(out []byte, c Coord, layout Layout) []byte {
	out = appendNumber(append(appendNumber(out, c.X), ' '), c.Y)
	if layout.HasZ() {
		out = appendNumber(append(out, ' '), c.Z)
	}
	if layout.HasM() {
		out = appendNumber(append(out, ' '), c.M)
	}

	return out
}

// appendNumber appends the shortest text that reads back as v, in a form that
// both JSON and PostGIS take.
func appendNumber(out []byte, v float64) []byte {
	if size := max(v, -v); size != 0 && (size < 1e-6 || size >= 1e21) {
		return strconv.AppendFloat(out, v, 'e', -1, 64)
	}

	return strconv.AppendFloat(out, v, 'f', -1, 64)
}

// ParseWKT reads a geometry in well-known text, with or without the SRID that
// EWKT starts with:
//
//	zone, err := postgis.ParseWKT("SRID=4326;POLYGON((0 0, 1 0, 1 1, 0 0))")
//
// Text without an SRID is in [WGS84]. As in PostGIS, a third ordinate is a Z
// unless the type says M, as in "POINT M (1 2 3)".
func ParseWKT(text string) (Geometry, error) {
	p := &wktParser{text: text}
	g, err := p.parse()
	if err == nil {
		err = checkParts(g)
	}
	if err != nil {
		return nil, fmt.Errorf("postgis: the text isn't WKT: %w", err)
	}

	return g, nil
}

// unmarshalText reads WKT into dst. The text is usually from a request, where an
// empty geometry is no answer, so that's an error.
func unmarshalText[T Geometry](dst *T, text []byte) error {
	g, err := ParseWKT(string(text))
	if err != nil {
		return err
	}
	if g.IsEmpty() {
		return errors.New("postgis: the geometry has no coordinates")
	}

	return fill(dst, g, "the WKT is")
}

// A wktParser reads WKT from the front of text.
type wktParser struct {
	text string
	// layout is the geometry's layout once known: from a tag such as the Z of
	// POINT Z, or else from how many ordinates the first coordinate has. Every
	// geometry in a collection shares it.
	layout Layout
	known  bool
}

func (p *wktParser) parse() (Geometry, error) {
	var h header
	text := strings.TrimSpace(p.text)
	if len(text) >= 5 && strings.EqualFold(text[:5], "SRID=") {
		number, rest, ok := strings.Cut(text[5:], ";")
		srid, err := strconv.Atoi(strings.TrimSpace(number))
		if !ok || err != nil || srid < 0 || srid > maxSRID {
			return nil, errors.New("SRID= takes a number and a semicolon, as in SRID=4326;")
		}
		h, text = h.withSRID(srid), rest
	}
	p.text = text

	g, err := p.geometry(0)
	if err != nil {
		return nil, err
	}
	if p.space(); p.text != "" {
		return nil, fmt.Errorf("%s follows the geometry", p.next())
	}

	return withHeader(g, h.withLayout(p.layout)), nil
}

func (p *wktParser) space() { p.text = strings.TrimLeft(p.text, " \t\r\n") }

// next describes what's next in the text, for an error.
func (p *wktParser) next() string {
	p.space()
	if p.text == "" {
		return "the end of the text"
	}
	near := []rune(p.text[:min(len(p.text), 80)])

	return strconv.Quote(string(near[:min(len(near), 20)]))
}

// word reads a run of letters in upper case, or "".
func (p *wktParser) word() string {
	p.space()
	n := 0
	for n < len(p.text) && (p.text[n]|0x20) >= 'a' && (p.text[n]|0x20) <= 'z' {
		n++
	}
	word := p.text[:n]
	p.text = p.text[n:]

	return strings.ToUpper(word)
}

// accept reads c when it's next.
func (p *wktParser) accept(c byte) bool {
	p.space()
	if p.text == "" || p.text[0] != c {
		return false
	}
	p.text = p.text[1:]

	return true
}

func (p *wktParser) expect(c byte) error {
	if !p.accept(c) {
		return fmt.Errorf("%q is missing before %s", c, p.next())
	}

	return nil
}

func (p *wktParser) setLayout(layout Layout) error {
	if p.known && p.layout != layout {
		return fmt.Errorf("it mixes %s and %s coordinates", p.layout, layout)
	}
	p.layout, p.known = layout, true

	return nil
}

var wktTags = map[string]Layout{"Z": XYZ, "M": XYM, "ZM": XYZM}

// geometry reads a geometry. Its header isn't set until the text is read.
func (p *wktParser) geometry(depth int) (Geometry, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("collections nest more than %d deep", maxDepth)
	}
	near := p.next()
	word := p.word()
	t, tag := wktType(word)
	if t == TypeGeometry {
		return nil, fmt.Errorf("%s doesn't start with a type of geometry, such as POINT", near)
	}

	empty := false
	if tag == "" {
		rest := p.text
		switch next := p.word(); next {
		case "Z", "M", "ZM":
			tag = next
		case "EMPTY":
			empty = true
		default:
			p.text = rest
		}
	}
	if tag != "" {
		if err := p.setLayout(wktTags[tag]); err != nil {
			return nil, err
		}
	}
	empty = empty || p.empty()

	switch t {
	case TypePoint:
		if empty {
			return EmptyPoint(), nil
		}
		c, err := p.point()
		return Point{X: c.X, Y: c.Y, Z: c.Z, M: c.M}, err
	case TypeLineString:
		coords, err := wktList(p, empty, p.coord)
		return LineString{Coords: coords}, err
	case TypePolygon:
		rings, err := wktList(p, empty, p.coords)
		return Polygon{Rings: rings}, err
	case TypeMultiPoint:
		coords, err := wktList(p, empty, func() (Coord, error) {
			if p.empty() {
				return Coord{}, errors.New("a postgis.MultiPoint can't hold an empty point")
			}
			if p.space(); strings.HasPrefix(p.text, "(") {
				return p.point()
			}
			return p.coord()
		})
		return MultiPoint{Coords: coords}, err
	case TypeMultiLineString:
		lines, err := wktList(p, empty, p.coords)
		return MultiLineString{Lines: lines}, err
	case TypeMultiPolygon:
		polygons, err := wktList(p, empty, func() ([][]Coord, error) { return wktList(p, p.empty(), p.coords) })
		return MultiPolygon{Polygons: polygons}, err
	}

	geometries, err := wktList(p, empty, func() (Geometry, error) { return p.geometry(depth + 1) })

	return GeometryCollection{Geometries: geometries}, err
}

// wktType returns the type that word names, and the tag at its end, as in
// POINTZ.
func wktType(word string) (Type, string) {
	for t := TypePoint; t <= TypeGeometryCollection; t++ {
		tag, ok := strings.CutPrefix(word, strings.ToUpper(t.String()))
		if _, tagged := wktTags[tag]; ok && (tag == "" || tagged) {
			return t, tag
		}
	}

	return TypeGeometry, ""
}

// empty reads EMPTY when it's next.
func (p *wktParser) empty() bool {
	rest := p.text
	if p.word() == "EMPTY" {
		return true
	}
	p.text = rest

	return false
}

// wktList reads items between parentheses. An empty list has none.
func wktList[T any](p *wktParser, empty bool, read func() (T, error)) ([]T, error) {
	if empty {
		return nil, nil
	}
	if err := p.expect('('); err != nil {
		return nil, err
	}
	var items []T
	for {
		item, err := read()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if !p.accept(',') {
			return items, p.expect(')')
		}
	}
}

func (p *wktParser) coords() ([]Coord, error) { return wktList(p, p.empty(), p.coord) }

// point reads one coordinate between parentheses.
func (p *wktParser) point() (Coord, error) {
	if err := p.expect('('); err != nil {
		return Coord{}, err
	}
	c, err := p.coord()
	if err != nil {
		return Coord{}, err
	}

	return c, p.expect(')')
}

func (p *wktParser) coord() (Coord, error) {
	var v [4]float64
	n := 0
	for ; ; n++ {
		p.space()
		end := 0
		for end < len(p.text) && strings.IndexByte("0123456789+-.eE", p.text[end]) >= 0 {
			end++
		}
		if end == 0 {
			break
		}
		if n == len(v) {
			return Coord{}, errors.New("a coordinate has more than four numbers")
		}
		number, err := strconv.ParseFloat(p.text[:end], 64)
		if err != nil {
			return Coord{}, fmt.Errorf("%q isn't a number", p.text[:end])
		}
		v[n], p.text = number, p.text[end:]
	}
	if n < 2 {
		return Coord{}, fmt.Errorf("a coordinate has at least two numbers, but %s comes after %d", p.next(), n)
	}

	layout := [...]Layout{2: XY, 3: XYZ, 4: XYZM}[n]
	if n == 3 && p.known && p.layout == XYM {
		layout = XYM
	}
	if err := p.setLayout(layout); err != nil {
		return Coord{}, err
	}
	if layout == XYM {
		return Coord{X: v[0], Y: v[1], M: v[2]}, nil
	}

	return Coord{X: v[0], Y: v[1], Z: v[2], M: v[3]}, nil
}

// checkParts reports a line that is too short or a ring that isn't closed,
// which PostGIS refuses, so input that has one fails where it's read.
func checkParts(g Geometry) error {
	line := func(coords []Coord) error {
		if len(coords) == 1 {
			return errors.New("a line has at least two positions, but this one has one")
		}
		return nil
	}
	rings := func(rings [][]Coord) error {
		for _, ring := range rings {
			switch {
			case len(ring) == 0:
				return errors.New("a polygon's ring has at least four positions, but this one has none")
			case !isClosed(ring):
				return errors.New("a polygon's ring ends where it starts, but this one doesn't")
			case len(ring) < 4:
				return fmt.Errorf("a polygon's ring has at least four positions, but this one has %d", len(ring))
			}
		}
		return nil
	}

	switch g := g.(type) {
	case LineString:
		return line(g.Coords)
	case Polygon:
		return rings(g.Rings)
	case MultiLineString:
		for _, coords := range g.Lines {
			if err := line(coords); err != nil {
				return err
			}
		}
	case MultiPolygon:
		for _, polygon := range g.Polygons {
			if err := rings(polygon); err != nil {
				return err
			}
		}
	case GeometryCollection:
		for _, member := range g.Geometries {
			if err := checkParts(member); err != nil {
				return err
			}
		}
	}

	return nil
}
