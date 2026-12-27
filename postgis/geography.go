package postgis

import (
	"database/sql/driver"
	"fmt"
	"reflect"
)

// Geography wraps a geometry that is stored in a geography column, exposing it
// in V as [go.laravel.com/db.JSON] does:
//
//	type Place struct {
//		ID       int64
//		Location postgis.Geography[postgis.Point]
//		Entrance *postgis.Geography[postgis.Point] // nullable
//	}
//
// PostGIS measures a geography on the globe, in metres, where it measures a
// geometry on a flat plane, in the units of its SRID, which are degrees for
// [WGS84]. Use a geography for distances and areas of longitudes and
// latitudes, and a geometry for local projections, for vector tiles, and for
// the functions that geographies don't have, such as [Contains].
type Geography[T Geometry] struct {
	// V is the geometry, whose coordinates are longitudes and latitudes.
	V T
}

// NewGeography wraps v in a [Geography].
func NewGeography[T Geometry](v T) Geography[T] { return Geography[T]{V: v} }

// Value encodes V for a query, as hex EWKB. It returns an error for a latitude
// beyond a pole, which is usually a longitude in the wrong place: PostGIS would
// move it to somewhere else on the globe.
func (g Geography[T]) Value() (driver.Value, error) {
	v, err := unwrap(g.V)
	if err != nil {
		return nil, err
	}
	if err := checkLatitudes(v); err != nil {
		return nil, err
	}

	return hexValue(v)
}

// Scan reads a geography column. It returns an error for NULL, which a
// *Geography holds, and for another type of geometry.
func (g *Geography[T]) Scan(src any) error {
	if src == nil {
		return fmt.Errorf("postgis: the column is NULL, which a %s can't hold: declare the field as a *%[1]s", reflect.TypeFor[Geography[T]]())
	}

	return scan(&g.V, src)
}

// String returns V as [EWKT] does.
func (g Geography[T]) String() string { return EWKT(g.V) }

// MarshalJSON encodes V as [GeoJSON] does.
func (g Geography[T]) MarshalJSON() ([]byte, error) { return GeoJSON(g.V) }

// UnmarshalJSON reads V from a GeoJSON geometry. It returns an error for a
// latitude beyond a pole.
func (g *Geography[T]) UnmarshalJSON(data []byte) error {
	var v T
	if err := unmarshal(&v, data); err != nil {
		return err
	}
	if err := checkLatitudes(v); err != nil {
		return err
	}
	g.V = v

	return nil
}

// UnmarshalText reads V as [ParseWKT] does, such as from a query string. It
// returns an error for what a query would fail on: an empty geometry, an SRID
// other than [WGS84], and a latitude beyond a pole.
func (g *Geography[T]) UnmarshalText(text []byte) error {
	var v T
	if err := unmarshalText(&v, text); err != nil {
		return err
	}
	if v.SRID() != WGS84 {
		return fmt.Errorf("postgis: a geography is in SRID %d, not %d", WGS84, v.SRID())
	}
	if err := checkLatitudes(v); err != nil {
		return err
	}
	g.V = v

	return nil
}

func (g Geography[T]) shape() operand {
	return func(*columns) rendered { return rendered{sql: raw("?::geography", g), kind: geographyKind} }
}

func (g Geography[T]) geometry() (Geometry, error) { return unwrap(g.V) }

func (Geography[T]) isGeography() {}

// checkLatitudes returns an error when g, whose coordinates are longitudes and
// latitudes, reaches beyond a pole.
func checkLatitudes(g Geometry) error {
	if c, ok := findCoord(g, func(c Coord) bool { return c.Y < -90 || c.Y > 90 }); ok {
		return fmt.Errorf("postgis: a latitude of %v is beyond a pole: a point is a longitude and then a latitude", c.Y)
	}

	return nil
}

// findCoord returns the first coordinate of g that match reports true for.
func findCoord(g Geometry, match func(Coord) bool) (Coord, bool) {
	lines := func(lines [][]Coord) (Coord, bool) {
		for _, line := range lines {
			for _, c := range line {
				if match(c) {
					return c, true
				}
			}
		}
		return Coord{}, false
	}

	switch g := g.(type) {
	case Point:
		return g.coord(), match(g.coord())
	case LineString:
		return lines([][]Coord{g.Coords})
	case MultiPoint:
		return lines([][]Coord{g.Coords})
	case Polygon:
		return lines(g.Rings)
	case MultiLineString:
		return lines(g.Lines)
	case MultiPolygon:
		for _, rings := range g.Polygons {
			if c, ok := lines(rings); ok {
				return c, true
			}
		}
	case GeometryCollection:
		for _, member := range g.Geometries {
			if c, ok := findCoord(member, match); ok {
				return c, true
			}
		}
	case AnyGeometry:
		return findCoord(g.V, match)
	}

	return Coord{}, false
}
