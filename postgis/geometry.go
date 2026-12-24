package postgis

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
)

const (
	// WGS84 is the SRID of GPS longitudes and latitudes, and the SRID of every
	// geometry that doesn't set another.
	WGS84 = 4326
	// WebMercator is the SRID of the projection that web map tiles use.
	WebMercator = 3857
	// NoSRID marks a geometry that has no spatial reference system, as PostGIS
	// does with SRID 0:
	//
	//	plan := postgis.NewPoint(12, 40).WithSRID(postgis.NoSRID)
	NoSRID = 0
)

// Type is a kind of geometry, such as [TypePoint].
type Type uint8

const (
	// TypeGeometry is any kind of geometry. A column of this type holds a mix.
	TypeGeometry Type = iota
	// TypePoint is the type of a [Point].
	TypePoint
	// TypeLineString is the type of a [LineString].
	TypeLineString
	// TypePolygon is the type of a [Polygon].
	TypePolygon
	// TypeMultiPoint is the type of a [MultiPoint].
	TypeMultiPoint
	// TypeMultiLineString is the type of a [MultiLineString].
	TypeMultiLineString
	// TypeMultiPolygon is the type of a [MultiPolygon].
	TypeMultiPolygon
	// TypeGeometryCollection is the type of a [GeometryCollection].
	TypeGeometryCollection
)

var typeNames = [...]string{"Geometry", "Point", "LineString", "Polygon", "MultiPoint", "MultiLineString", "MultiPolygon", "GeometryCollection"}

// String returns the type's name as PostGIS and GeoJSON write it, such as
// "LineString".
func (t Type) String() string {
	if int(t) < len(typeNames) {
		return typeNames[t]
	}

	return fmt.Sprintf("Type(%d)", uint8(t))
}

// Layout says which ordinates a geometry's coordinates have besides X and Y.
type Layout uint8

const (
	// XY coordinates have no Z or M. It is the default.
	XY Layout = iota
	// XYZ coordinates have a Z, such as a height.
	XYZ
	// XYM coordinates have an M, a measure such as a distance along a route.
	XYM
	// XYZM coordinates have both.
	XYZM
)

// HasZ reports whether the layout has a Z.
func (l Layout) HasZ() bool { return l == XYZ || l == XYZM }

// HasM reports whether the layout has an M.
func (l Layout) HasM() bool { return l == XYM || l == XYZM }

// String returns the layout's name, such as "XYZ".
func (l Layout) String() string {
	if l <= XYZM {
		return [...]string{"XY", "XYZ", "XYM", "XYZM"}[l]
	}

	return fmt.Sprintf("Layout(%d)", uint8(l))
}

// size returns the number of ordinates in a coordinate.
func (l Layout) size() int {
	return [...]int{2, 3, 3, 4}[l&3]
}

func layoutOf(z, m bool) Layout {
	switch {
	case z && m:
		return XYZM
	case z:
		return XYZ
	case m:
		return XYM
	}

	return XY
}

// Coord is one position. For longitudes and latitudes, X is the longitude and
// Y is the latitude. Z and M count only when the geometry's [Layout] has them.
type Coord struct {
	X, Y, Z, M float64
}

// XYCoords returns the coordinates of x, y pairs:
//
//	line := postgis.NewLineString(postgis.XYCoords([][2]float64{{13.4, 52.5}, {2.35, 48.85}})...)
func XYCoords(pairs [][2]float64) []Coord {
	coords := make([]Coord, len(pairs))
	for i, pair := range pairs {
		coords[i] = Coord{X: pair[0], Y: pair[1]}
	}

	return coords
}

// header is what every geometry has besides its coordinates. The ORM compares
// fields with reflect.DeepEqual to find what changed, so each header has one
// representation: a geometry built in Go equals the same one read back.
type header struct {
	// ref is 0 for WGS84, so a composite literal has the default SRID, -1 for
	// NoSRID, and the SRID itself otherwise.
	ref    int32
	layout Layout
}

func (h header) srid() int {
	switch h.ref {
	case 0:
		return WGS84
	case -1:
		return NoSRID
	}

	return int(h.ref)
}

// maxSRID is the largest SRID that PostGIS stores.
const maxSRID = 999999

func (h header) withSRID(srid int) header {
	switch {
	case srid == WGS84:
		h.ref = 0
	case srid == NoSRID:
		h.ref = -1
	case srid < 0 || srid > maxSRID:
		panic(fmt.Sprintf("postgis: %d isn't an SRID: PostGIS takes 1 to %d, or postgis.NoSRID", srid, maxSRID))
	default:
		h.ref = int32(srid)
	}

	return h
}

func (h header) withLayout(layout Layout) header {
	if layout > XYZM {
		panic(fmt.Sprintf("postgis: %s isn't a layout", layout))
	}
	h.layout = layout

	return h
}

// Geometry is a [Point], [LineString], [Polygon], [MultiPoint],
// [MultiLineString], [MultiPolygon], [GeometryCollection], or [AnyGeometry].
// Other packages can't add types to it.
type Geometry interface {
	Shape

	// Type returns the kind of geometry.
	Type() Type
	// SRID returns the ID of the geometry's spatial reference system. It is
	// [WGS84] unless set, and [NoSRID] for a geometry without one.
	SRID() int
	// Layout returns the ordinates that the geometry's coordinates have.
	Layout() Layout
	// IsEmpty reports whether the geometry has no coordinates.
	IsEmpty() bool
	// String returns the geometry as [EWKT] does.
	String() string
	// Value encodes the geometry for a query, as hex EWKB.
	Value() (driver.Value, error)
	// MarshalJSON encodes the geometry as [GeoJSON] does.
	MarshalJSON() ([]byte, error)

	head() header
}

// Point is a single position:
//
//	office := postgis.NewPoint(13.405, 52.52) // longitude, then latitude
//
// The zero Point is at 0, 0. Use [EmptyPoint] for a point without a position,
// and a *Point for a nullable column.
type Point struct {
	X, Y, Z, M float64

	header header
	empty  bool
}

// NewPoint returns the point at x, y, which are the longitude and the latitude
// unless the point is given another SRID.
func NewPoint(x, y float64) Point { return Point{X: x, Y: y} }

// NewPointZ returns the point at x, y with a height of z.
func NewPointZ(x, y, z float64) Point {
	return Point{X: x, Y: y, Z: z, header: header{layout: XYZ}}
}

// EmptyPoint returns a point without a position, as POINT EMPTY is in SQL.
func EmptyPoint() Point { return Point{empty: true} }

func (p Point) coord() Coord { return Coord{X: p.X, Y: p.Y, Z: p.Z, M: p.M} }

// LineString is a path through two or more positions.
type LineString struct {
	Coords []Coord

	header header
}

// NewLineString returns the path through coords.
func NewLineString(coords ...Coord) LineString { return LineString{Coords: coords} }

// Polygon is an area. Its first ring is the outside, and any others are holes.
// Each ring ends at the position it starts from.
type Polygon struct {
	Rings [][]Coord

	header header
}

// NewPolygon returns the area inside the first ring and outside the others.
// PostGIS refuses a ring that doesn't end where it starts, so [Ring] closes
// one:
//
//	zone := postgis.NewPolygon(postgis.Ring(a, b, c, d))
func NewPolygon(rings ...[]Coord) Polygon { return Polygon{Rings: rings} }

// Ring returns coords as a closed ring, adding the first position to the end
// unless it's there already.
func Ring(coords ...Coord) []Coord {
	if len(coords) == 0 || len(coords) > 1 && isClosed(coords) {
		return coords
	}
	ring := make([]Coord, 0, len(coords)+1)

	return append(append(ring, coords...), coords[0])
}

// isClosed reports whether a ring ends where it starts. As in PostGIS, its two
// ends may have different measures.
func isClosed(ring []Coord) bool {
	first, last := ring[0], ring[len(ring)-1]

	return first.X == last.X && first.Y == last.Y && first.Z == last.Z
}

// MultiPoint is a set of positions.
type MultiPoint struct {
	Coords []Coord

	header header
}

// NewMultiPoint returns the set of positions coords.
func NewMultiPoint(coords ...Coord) MultiPoint { return MultiPoint{Coords: coords} }

// MultiLineString is a set of paths, each as in a [LineString].
type MultiLineString struct {
	Lines [][]Coord

	header header
}

// NewMultiLineString returns the set of paths lines.
func NewMultiLineString(lines ...[]Coord) MultiLineString { return MultiLineString{Lines: lines} }

// MultiPolygon is a set of areas, each with rings as in a [Polygon].
type MultiPolygon struct {
	Polygons [][][]Coord

	header header
}

// NewMultiPolygon returns the set of areas polygons.
func NewMultiPolygon(polygons ...[][]Coord) MultiPolygon { return MultiPolygon{Polygons: polygons} }

// GeometryCollection is a set of geometries of any type. They have the
// collection's SRID and [Layout].
type GeometryCollection struct {
	Geometries []Geometry

	header header
}

// NewGeometryCollection returns the set of geometries, with the SRID and
// layout of the first. A collection whose geometries differ in either is an
// error when it's written.
func NewGeometryCollection(geometries ...Geometry) GeometryCollection {
	c := GeometryCollection{Geometries: slices.Clone(geometries)}
	for i, g := range c.Geometries {
		c.Geometries[i] = deref(g)
	}
	if len(c.Geometries) > 0 && c.Geometries[0] != nil {
		c.header = c.Geometries[0].head()
	}

	return c
}

// withHeader returns c, and a copy of each geometry in it, with h.
func (c GeometryCollection) withHeader(h header) GeometryCollection {
	held := slices.Clone(c.Geometries)
	for i, g := range held {
		held[i] = withHeader(g, h)
	}

	return GeometryCollection{Geometries: held, header: h}
}

// withHeader returns a copy of g with h, or g itself when it isn't a geometry
// that [unwrap] takes.
func withHeader(g Geometry, h header) Geometry {
	switch g := deref(g).(type) {
	case Point:
		g.header = h
		return g
	case LineString:
		g.header = h
		return g
	case Polygon:
		g.header = h
		return g
	case MultiPoint:
		g.header = h
		return g
	case MultiLineString:
		g.header = h
		return g
	case MultiPolygon:
		g.header = h
		return g
	case GeometryCollection:
		return g.withHeader(h)
	case AnyGeometry:
		return AnyGeometry{V: withHeader(g.V, h)}
	}

	return g
}

// AnyGeometry holds a geometry of any type, for a column that mixes them:
//
//	type Feature struct {
//		ID    int64
//		Shape postgis.AnyGeometry
//	}
//
//	if area, ok := feature.Shape.V.(postgis.Polygon); ok {
//		// ...
//	}
type AnyGeometry struct {
	// V is the geometry, such as a [Point], and never a pointer to one.
	V Geometry
}

// deref returns the geometry that a pointer, such as a nullable field, points
// to, or nil for a nil pointer. It returns anything else as it is.
func deref(g Geometry) Geometry {
	v := reflect.ValueOf(g)
	if v.Kind() != reflect.Pointer {
		return g
	}
	if v.IsNil() {
		return nil
	}

	return v.Elem().Interface().(Geometry)
}

// unwrap returns the geometry that g holds: itself, or an [AnyGeometry]'s.
func unwrap(g Geometry) (Geometry, error) {
	for {
		g = deref(g)
		held, ok := g.(AnyGeometry)
		if !ok {
			break
		}
		g = held.V
	}
	switch g.(type) {
	case nil:
		return nil, errors.New("postgis: the geometry is nil")
	case Point, LineString, Polygon, MultiPoint, MultiLineString, MultiPolygon, GeometryCollection:
		return g, nil
	}

	return nil, fmt.Errorf("postgis: a geometry is a value such as a postgis.Point, not a %T", g)
}

// members returns the geometries of a collection, each unwrapped, or an error
// when one has another SRID or layout than the collection.
func (c GeometryCollection) members() ([]Geometry, error) {
	members := make([]Geometry, len(c.Geometries))
	for i, g := range c.Geometries {
		member, err := unwrap(g)
		if err != nil {
			return nil, err
		}
		if member.head() != c.header {
			return nil, fmt.Errorf("postgis: a collection's geometries have its SRID and layout, but it's %d %s and holds a %s that is %d %s", c.SRID(), c.Layout(), member.Type(), member.SRID(), member.Layout())
		}
		members[i] = member
	}

	return members, nil
}

// checkFinite returns an error for NaN and the infinities, which neither
// GeoJSON nor WKT can say, and which never equal themselves or a place.
func checkFinite(c Coord) error {
	for _, v := range [...]float64{c.X, c.Y, c.Z, c.M} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("a coordinate is a finite number, not %v", v)
		}
	}

	return nil
}

// checkCoord reports why coordinates can't be written with layout. Writing
// them anyway would store something else: PostGIS reads a NaN point as empty,
// and an ordinate that the layout doesn't have would be dropped.
func checkCoord(c Coord, layout Layout) error {
	if err := checkFinite(c); err != nil {
		return fmt.Errorf("postgis: %w", err)
	}
	if c.Z != 0 && !layout.HasZ() {
		return fmt.Errorf("postgis: a coordinate has a Z of %v, but its geometry's layout is %s: set it with WithLayout(postgis.XYZ)", c.Z, layout)
	}
	if c.M != 0 && !layout.HasM() {
		return fmt.Errorf("postgis: a coordinate has an M of %v, but its geometry's layout is %s: set it with WithLayout(postgis.XYM)", c.M, layout)
	}

	return nil
}
