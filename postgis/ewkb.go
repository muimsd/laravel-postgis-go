package postgis

import (
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"reflect"
)

// EWKB is WKB with flags in the high bits of each geometry's 32-bit type, and
// an SRID after the type when its flag is set.
const (
	ewkbZ     = 0x80000000
	ewkbM     = 0x40000000
	ewkbSRID  = 0x20000000
	ewkbFlags = ewkbZ | ewkbM | ewkbSRID
)

// emptyOrdinate is the NaN that PostGIS writes for each ordinate of an empty
// point. math.NaN has other bits.
const emptyOrdinate = 0x7FF8000000000000

// maxDepth is how deeply collections may nest, as in PostGIS's own parsers.
const maxDepth = 200

// EWKB returns g in PostGIS's extended well-known binary format, which has its
// SRID, Z, and M. It is little-endian, as PostGIS writes it.
func EWKB(g Geometry) ([]byte, error) {
	g, err := unwrap(g)
	if err != nil {
		return nil, err
	}

	return appendEWKB(nil, g, g.SRID(), 0)
}

// hexValue returns g as hex EWKB, the text that PostGIS reads as a geometry or
// a geography in every query mode of the driver. Raw bytes reach it as a bytea,
// which it doesn't read without a cast.
func hexValue(g Geometry) (driver.Value, error) {
	data, err := EWKB(g)
	if err != nil {
		return nil, err
	}

	return hex.EncodeToString(data), nil
}

// appendEWKB appends g, with srid unless it's 0. The geometries inside another
// have no SRID of their own.
func appendEWKB(out []byte, g Geometry, srid, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("postgis: collections nest more than %d deep", maxDepth)
	}

	layout := g.Layout()
	out = appendEWKBHeader(out, g.Type(), layout, srid)
	switch g := g.(type) {
	case Point:
		if g.empty {
			if g.coord() != (Coord{}) {
				return nil, errors.New("postgis: an empty point has coordinates: start from postgis.NewPoint to give it a position")
			}
			for range layout.size() {
				out = binary.LittleEndian.AppendUint64(out, emptyOrdinate)
			}
			return out, nil
		}
		return appendCoord(out, g.coord(), layout)
	case LineString:
		return appendCoords(out, g.Coords, layout)
	case Polygon:
		return appendRings(out, g.Rings, layout)
	case MultiPoint:
		return appendParts(out, g.Coords, func(out []byte, c Coord) ([]byte, error) {
			return appendCoord(appendEWKBHeader(out, TypePoint, layout, 0), c, layout)
		})
	case MultiLineString:
		return appendParts(out, g.Lines, func(out []byte, line []Coord) ([]byte, error) {
			return appendCoords(appendEWKBHeader(out, TypeLineString, layout, 0), line, layout)
		})
	case MultiPolygon:
		return appendParts(out, g.Polygons, func(out []byte, rings [][]Coord) ([]byte, error) {
			return appendRings(appendEWKBHeader(out, TypePolygon, layout, 0), rings, layout)
		})
	case GeometryCollection:
		members, err := g.members()
		if err != nil {
			return nil, err
		}
		return appendParts(out, members, func(out []byte, member Geometry) ([]byte, error) {
			return appendEWKB(out, member, 0, depth+1)
		})
	}

	return nil, fmt.Errorf("postgis: a %T can't be written as EWKB", g)
}

func appendEWKBHeader(out []byte, t Type, layout Layout, srid int) []byte {
	code := uint32(t)
	if layout.HasZ() {
		code |= ewkbZ
	}
	if layout.HasM() {
		code |= ewkbM
	}
	if srid != NoSRID {
		code |= ewkbSRID
	}
	out = binary.LittleEndian.AppendUint32(append(out, 1), code)
	if srid != NoSRID {
		out = binary.LittleEndian.AppendUint32(out, uint32(srid))
	}

	return out
}

func appendCoord(out []byte, c Coord, layout Layout) ([]byte, error) {
	if err := checkCoord(c, layout); err != nil {
		return nil, err
	}
	out = appendFloat(appendFloat(out, c.X), c.Y)
	if layout.HasZ() {
		out = appendFloat(out, c.Z)
	}
	if layout.HasM() {
		out = appendFloat(out, c.M)
	}

	return out, nil
}

func appendFloat(out []byte, v float64) []byte {
	return binary.LittleEndian.AppendUint64(out, math.Float64bits(v))
}

func appendCoords(out []byte, coords []Coord, layout Layout) ([]byte, error) {
	return appendParts(out, coords, func(out []byte, c Coord) ([]byte, error) {
		return appendCoord(out, c, layout)
	})
}

func appendRings(out []byte, rings [][]Coord, layout Layout) ([]byte, error) {
	return appendParts(out, rings, func(out []byte, ring []Coord) ([]byte, error) {
		return appendCoords(out, ring, layout)
	})
}

// appendParts appends the number of parts, then each part.
func appendParts[T any](out []byte, parts []T, appendPart func([]byte, T) ([]byte, error)) ([]byte, error) {
	if uint64(len(parts)) > math.MaxUint32 {
		return nil, errors.New("postgis: the geometry has too many parts for EWKB")
	}
	out = binary.LittleEndian.AppendUint32(out, uint32(len(parts)))
	for _, part := range parts {
		var err error
		if out, err = appendPart(out, part); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// ParseEWKB reads a geometry in EWKB, as raw bytes or as the hex text that
// PostgreSQL returns for a geometry or geography column. It also reads plain
// and ISO WKB, which have no SRID.
func ParseEWKB[Data string | []byte](data Data) (Geometry, error) {
	raw := []byte(data)
	if len(raw) == 0 {
		return nil, errors.New("postgis: the EWKB is empty")
	}
	// Raw EWKB starts with its byte order, 0 or 1, and hex with the digit '0'.
	if raw[0] == '0' {
		decoded := make([]byte, hex.DecodedLen(len(raw)))
		if _, err := hex.Decode(decoded, raw); err != nil {
			return nil, fmt.Errorf("postgis: the text isn't hex EWKB: %w", err)
		}
		raw = decoded
	}

	r := &ewkbReader{data: raw}
	g, err := r.geometry(nil, 0)
	if err != nil {
		return nil, fmt.Errorf("postgis: the EWKB can't be read: %w", err)
	}
	if len(r.data) > 0 {
		return nil, fmt.Errorf("postgis: the EWKB can't be read: %d bytes follow the geometry", len(r.data))
	}

	return g, nil
}

var errShortEWKB = errors.New("it ends in the middle of the geometry")

// An ewkbReader reads geometries from the front of data. Each geometry has its
// own byte order.
type ewkbReader struct {
	data  []byte
	order binary.ByteOrder
}

func (r *ewkbReader) uint32() (uint32, error) {
	if len(r.data) < 4 {
		return 0, errShortEWKB
	}
	v := r.order.Uint32(r.data)
	r.data = r.data[4:]

	return v, nil
}

// count reads how many parts follow. Each takes at least size bytes, so a
// count that the rest of the data can't hold fails here, before anything is
// allocated for it.
func (r *ewkbReader) count(size int) (int, error) {
	n, err := r.uint32()
	if err != nil {
		return 0, err
	}
	if uint64(n)*uint64(size) > uint64(len(r.data)) {
		return 0, fmt.Errorf("it says %d parts follow, but only %d bytes do", n, len(r.data))
	}

	return int(n), nil
}

// partSize is the fewest bytes a geometry inside another takes: its byte
// order, its type, and a count.
const partSize = 1 + 4 + 4

// geometry reads a geometry. parent is the header of the geometry it's inside,
// or nil.
func (r *ewkbReader) geometry(parent *header, depth int) (Geometry, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("collections nest more than %d deep", maxDepth)
	}
	t, h, err := r.header(parent)
	if err != nil {
		return nil, err
	}

	switch t {
	case TypePoint:
		return r.point(h)
	case TypeLineString:
		coords, err := r.coords(h.layout)
		return LineString{Coords: coords, header: h}, err
	case TypePolygon:
		rings, err := r.rings(h.layout)
		return Polygon{Rings: rings, header: h}, err
	case TypeMultiPoint:
		coords, err := readParts(r, partSize, func() (Coord, error) {
			if err := r.part(TypePoint, h); err != nil {
				return Coord{}, err
			}
			p, err := r.point(h)
			if err == nil && p.empty {
				err = errors.New("it's a MultiPoint with an empty point in it, which a postgis.MultiPoint can't hold")
			}
			return p.coord(), err
		})
		return MultiPoint{Coords: coords, header: h}, err
	case TypeMultiLineString:
		lines, err := readParts(r, partSize, func() ([]Coord, error) {
			if err := r.part(TypeLineString, h); err != nil {
				return nil, err
			}
			return r.coords(h.layout)
		})
		return MultiLineString{Lines: lines, header: h}, err
	case TypeMultiPolygon:
		polygons, err := readParts(r, partSize, func() ([][]Coord, error) {
			if err := r.part(TypePolygon, h); err != nil {
				return nil, err
			}
			return r.rings(h.layout)
		})
		return MultiPolygon{Polygons: polygons, header: h}, err
	}

	geometries, err := readParts(r, partSize, func() (Geometry, error) { return r.geometry(&h, depth+1) })

	return GeometryCollection{Geometries: geometries, header: h}, err
}

// header reads a geometry's byte order, type, and SRID.
func (r *ewkbReader) header(parent *header) (Type, header, error) {
	if len(r.data) < 1 {
		return 0, header{}, errShortEWKB
	}
	switch r.data[0] {
	case 0:
		r.order = binary.BigEndian
	case 1:
		r.order = binary.LittleEndian
	default:
		return 0, header{}, fmt.Errorf("its byte order is %d, not 0 or 1", r.data[0])
	}
	r.data = r.data[1:]
	code, err := r.uint32()
	if err != nil {
		return 0, header{}, err
	}

	hasZ, hasM := code&ewkbZ != 0, code&ewkbM != 0
	kind := code &^ ewkbFlags
	// ISO WKB adds 1000 to the type for Z, 2000 for M, and 3000 for both.
	if iso := kind / 1000; iso >= 1 && iso <= 3 {
		hasZ, hasM = hasZ || iso != 2, hasM || iso != 1
		kind %= 1000
	}
	if kind < uint32(TypePoint) || kind > uint32(TypeGeometryCollection) {
		return 0, header{}, unsupportedType(kind)
	}

	h := header{ref: -1, layout: layoutOf(hasZ, hasM)}
	if code&ewkbSRID != 0 {
		srid, err := r.uint32()
		if err != nil {
			return 0, header{}, err
		}
		if srid > maxSRID {
			return 0, header{}, fmt.Errorf("its SRID is %d, which PostGIS doesn't have", srid)
		}
		h = h.withSRID(int(srid))
	} else if parent != nil {
		h.ref = parent.ref
	}
	if parent != nil && h != *parent {
		return 0, header{}, fmt.Errorf("it's %d %s but holds a %s that is %d %s", parent.srid(), parent.layout, Type(kind), h.srid(), h.layout)
	}

	return Type(kind), h, nil
}

// unsupportedType explains a type that isn't one of the package's.
func unsupportedType(kind uint32) error {
	curved := map[uint32]string{8: "CircularString", 9: "CompoundCurve", 10: "CurvePolygon", 11: "MultiCurve", 12: "MultiSurface"}
	if name, ok := curved[kind]; ok {
		return fmt.Errorf("it's a %s, and curves aren't supported: select it with ST_CurveToLine", name)
	}
	other := map[uint32]string{13: "Curve", 14: "Surface", 15: "PolyhedralSurface", 16: "TIN", 17: "Triangle"}
	if name, ok := other[kind]; ok {
		return fmt.Errorf("it's a %s, which isn't supported", name)
	}

	return fmt.Errorf("its type is %d, which isn't a geometry", kind)
}

// part reads the header of a part of a multi geometry, which has one type.
func (r *ewkbReader) part(want Type, parent header) error {
	t, _, err := r.header(&parent)
	if err == nil && t != want {
		err = fmt.Errorf("it's a Multi%s that holds a %s", want, t)
	}

	return err
}

func (r *ewkbReader) point(h header) (Point, error) {
	if len(r.data) < 8*h.layout.size() {
		return Point{}, errShortEWKB
	}
	c := r.coord(h.layout)
	if math.IsNaN(c.X) && math.IsNaN(c.Y) {
		return Point{header: h, empty: true}, nil
	}

	return Point{X: c.X, Y: c.Y, Z: c.Z, M: c.M, header: h}, checkFinite(c)
}

// coord reads a coordinate, once the caller knows that the data holds it.
func (r *ewkbReader) coord(layout Layout) Coord {
	c := Coord{X: r.float(), Y: r.float()}
	if layout.HasZ() {
		c.Z = r.float()
	}
	if layout.HasM() {
		c.M = r.float()
	}

	return c
}

func (r *ewkbReader) float() float64 {
	v := math.Float64frombits(r.order.Uint64(r.data))
	r.data = r.data[8:]

	return v
}

func (r *ewkbReader) coords(layout Layout) ([]Coord, error) {
	return readParts(r, 8*layout.size(), func() (Coord, error) {
		c := r.coord(layout)

		return c, checkFinite(c)
	})
}

func (r *ewkbReader) rings(layout Layout) ([][]Coord, error) {
	return readParts(r, 4, func() ([]Coord, error) { return r.coords(layout) })
}

// readParts reads a count and then that many parts, which take at least size
// bytes each. No parts are nil.
func readParts[T any](r *ewkbReader, size int, read func() (T, error)) ([]T, error) {
	n, err := r.count(size)
	if err != nil || n == 0 {
		return nil, err
	}
	parts := make([]T, n)
	for i := range parts {
		if parts[i], err = read(); err != nil {
			return nil, err
		}
	}

	return parts, nil
}

// scan reads a column into dst.
func scan[T Geometry](dst *T, src any) error {
	var g Geometry
	var err error
	switch src := src.(type) {
	case string:
		g, err = ParseEWKB(src)
	case []byte:
		g, err = ParseEWKB(src)
	case nil:
		return fmt.Errorf("postgis: the column is NULL, which a %s can't hold: declare the field as a *%[1]s", reflect.TypeFor[T]())
	default:
		return fmt.Errorf("postgis: a geometry column holds EWKB, but this one holds a %T", src)
	}
	if err != nil {
		return err
	}

	return fill(dst, g, "the column holds")
}

// fill sets dst to g, or returns an error when g is another type. source is
// where g came from, as the error says it.
func fill[T Geometry](dst *T, g Geometry, source string) error {
	if a, ok := any(dst).(*AnyGeometry); ok {
		a.V = g
		return nil
	}
	v, ok := g.(T)
	if !ok {
		return fmt.Errorf("postgis: %s a %s, which a %s can't hold", source, g.Type(), reflect.TypeFor[T]())
	}
	*dst = v

	return nil
}
