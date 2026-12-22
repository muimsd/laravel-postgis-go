package postgis

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
)

// GeoJSON returns g as a GeoJSON geometry (RFC 7946), such as
// {"type":"Point","coordinates":[13.405,52.52]}.
//
// GeoJSON is always in WGS 84, so a geometry with another SRID is an error:
// select it with [Transform] to convert it. GeoJSON has no M, which is left
// out, as PostGIS's ST_AsGeoJSON does.
func GeoJSON(g Geometry) ([]byte, error) {
	g, err := unwrap(g)
	if err != nil {
		return nil, err
	}
	if srid := g.SRID(); srid != WGS84 {
		return nil, fmt.Errorf("postgis: GeoJSON is in SRID %d, but the geometry's SRID is %d: convert it in the query with postgis.Transform", WGS84, srid)
	}

	return appendGeoJSON(nil, g, 0)
}

func appendGeoJSON(out []byte, g Geometry, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("postgis: collections nest more than %d deep", maxDepth)
	}
	layout := g.Layout()
	out = append(append(append(out, `{"type":"`...), g.Type().String()...), '"')

	position := func(out []byte, c Coord) ([]byte, error) { return appendPosition(out, c, layout) }
	positions := func(out []byte, coords []Coord) ([]byte, error) { return appendArray(out, coords, position) }
	rings := func(out []byte, rings [][]Coord) ([]byte, error) { return appendArray(out, rings, positions) }

	if c, ok := g.(GeometryCollection); ok {
		members, err := c.members()
		if err != nil {
			return nil, err
		}
		out, err = appendArray(append(out, `,"geometries":`...), members, func(out []byte, member Geometry) ([]byte, error) {
			return appendGeoJSON(out, member, depth+1)
		})
		return append(out, '}'), err
	}

	var err error
	out = append(out, `,"coordinates":`...)
	switch g := g.(type) {
	case Point:
		if g.empty {
			out = append(out, "[]"...)
		} else {
			out, err = position(out, g.coord())
		}
	case LineString:
		out, err = positions(out, g.Coords)
	case Polygon:
		out, err = rings(out, g.Rings)
	case MultiPoint:
		out, err = positions(out, g.Coords)
	case MultiLineString:
		out, err = rings(out, g.Lines)
	case MultiPolygon:
		out, err = appendArray(out, g.Polygons, rings)
	}
	if err != nil {
		return nil, err
	}

	return append(out, '}'), nil
}

func appendArray[T any](out []byte, items []T, appendItem func([]byte, T) ([]byte, error)) ([]byte, error) {
	out = append(out, '[')
	for i, item := range items {
		if i > 0 {
			out = append(out, ',')
		}
		var err error
		if out, err = appendItem(out, item); err != nil {
			return nil, err
		}
	}

	return append(out, ']'), nil
}

func appendPosition(out []byte, c Coord, layout Layout) ([]byte, error) {
	if err := checkCoord(c, layout); err != nil {
		return nil, err
	}
	out = appendNumber(append(appendNumber(append(out, '['), c.X), ','), c.Y)
	if layout.HasZ() {
		out = appendNumber(append(out, ','), c.Z)
	}

	return append(out, ']'), nil
}

// ParseGeoJSON reads a GeoJSON geometry (RFC 7946), whose SRID is [WGS84]. Its
// layout is [XYZ] when its positions have a height. It returns an error for a
// Feature or a FeatureCollection, which hold geometries but aren't ones, and for
// a "crs" member that names another reference system, as PostGIS writes for one:
// convert the geometry with ST_Transform first.
func ParseGeoJSON(data []byte) (Geometry, error) {
	r := &geoJSONReader{}
	g, err := r.geometry(data, 0)
	if err == nil {
		g = withHeader(g, header{layout: r.layout})
		err = checkParts(g)
	}
	if err != nil {
		return nil, fmt.Errorf("postgis: the JSON isn't a GeoJSON geometry: %w", err)
	}

	return g, nil
}

// unmarshal reads GeoJSON into dst.
func unmarshal[T Geometry](dst *T, data []byte) error {
	if jsontext.Value(data).Kind() == 'n' {
		return fmt.Errorf("postgis: null isn't a geometry: declare the field as a *%s", reflect.TypeFor[T]())
	}
	g, err := ParseGeoJSON(data)
	if err != nil {
		return err
	}

	return fill(dst, g, "the GeoJSON is")
}

// A geoJSONReader reads a geometry whose positions all have as many numbers.
type geoJSONReader struct {
	layout Layout
	known  bool
}

func (r *geoJSONReader) geometry(data []byte, depth int) (Geometry, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("collections nest more than %d deep", maxDepth)
	}
	var object struct {
		Type        string           `json:"type"`
		Coordinates jsontext.Value   `json:"coordinates"`
		Geometries  []jsontext.Value `json:"geometries"`
		CRS         *struct {
			Properties struct {
				Name string `json:"name"`
			} `json:"properties"`
		} `json:"crs"`
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	if object.CRS != nil {
		switch name := object.CRS.Properties.Name; name {
		case "EPSG:4326", "urn:ogc:def:crs:EPSG::4326", "urn:ogc:def:crs:OGC:1.3:CRS84", "urn:ogc:def:crs:OGC::CRS84":
		default:
			return nil, fmt.Errorf("its crs is %q, but GeoJSON is in WGS 84", name)
		}
	}

	switch object.Type {
	case "":
		return nil, errors.New("it has no type, such as Point")
	case "Feature":
		return nil, errors.New("it's a Feature: pass its geometry member")
	case "FeatureCollection":
		return nil, errors.New("it's a FeatureCollection: pass the geometry member of one of its features")
	case "GeometryCollection":
		if object.Geometries == nil {
			return nil, errors.New("a GeometryCollection has a geometries array")
		}
		var c GeometryCollection
		for _, data := range object.Geometries {
			member, err := r.geometry(data, depth+1)
			if err != nil {
				return nil, err
			}
			c.Geometries = append(c.Geometries, member)
		}
		return c, nil
	}
	if object.Coordinates.Kind() != '[' {
		return nil, fmt.Errorf("a %s has a coordinates array", object.Type)
	}
	// A null would read as 0. Numbers have no n in them, so any n is a null's
	// or is in a value that isn't a number, which fails below.
	if bytes.IndexByte(object.Coordinates, 'n') >= 0 {
		return nil, errors.New("its coordinates are numbers, but one is something else")
	}

	switch object.Type {
	case "Point":
		var position []float64
		if err := json.Unmarshal(object.Coordinates, &position); err != nil {
			return nil, err
		}
		if len(position) == 0 {
			return EmptyPoint(), nil
		}
		c, err := r.coord(position)
		return Point{X: c.X, Y: c.Y, Z: c.Z}, err
	case "LineString":
		coords, err := readPositions(r, object.Coordinates)
		return LineString{Coords: coords}, err
	case "MultiPoint":
		coords, err := readPositions(r, object.Coordinates)
		return MultiPoint{Coords: coords}, err
	case "Polygon":
		rings, err := readRings(r, object.Coordinates)
		return Polygon{Rings: rings}, err
	case "MultiLineString":
		lines, err := readRings(r, object.Coordinates)
		return MultiLineString{Lines: lines}, err
	case "MultiPolygon":
		var polygons [][][][]float64
		if err := json.Unmarshal(object.Coordinates, &polygons); err != nil {
			return nil, err
		}
		areas, err := mapEach(polygons, r.rings)
		return MultiPolygon{Polygons: areas}, err
	}

	return nil, fmt.Errorf("%q isn't a type of geometry", object.Type)
}

func readPositions(r *geoJSONReader, data jsontext.Value) ([]Coord, error) {
	var positions [][]float64
	if err := json.Unmarshal(data, &positions); err != nil {
		return nil, err
	}

	return mapEach(positions, r.coord)
}

func readRings(r *geoJSONReader, data jsontext.Value) ([][]Coord, error) {
	var rings [][][]float64
	if err := json.Unmarshal(data, &rings); err != nil {
		return nil, err
	}

	return r.rings(rings)
}

func (r *geoJSONReader) rings(rings [][][]float64) ([][]Coord, error) {
	return mapEach(rings, func(ring [][]float64) ([]Coord, error) { return mapEach(ring, r.coord) })
}

func (r *geoJSONReader) coord(position []float64) (Coord, error) {
	if len(position) != 2 && len(position) != 3 {
		return Coord{}, fmt.Errorf("a position is a longitude, a latitude, and maybe a height, but this one has %d numbers", len(position))
	}
	layout := XY
	c := Coord{X: position[0], Y: position[1]}
	if len(position) == 3 {
		layout, c.Z = XYZ, position[2]
	}
	if r.known && r.layout != layout {
		return Coord{}, errors.New("some of its positions have a height and others don't")
	}
	r.layout, r.known = layout, true

	return c, nil
}

// mapEach returns the result of fn for each item. No items are nil.
func mapEach[T, R any](items []T, fn func(T) (R, error)) ([]R, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]R, len(items))
	for i, item := range items {
		var err error
		if out[i], err = fn(item); err != nil {
			return nil, err
		}
	}

	return out, nil
}
