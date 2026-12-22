package postgis

import (
	"database/sql/driver"
	"slices"
)

// Type returns [TypePoint].
func (p Point) Type() Type { return TypePoint }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (p Point) SRID() int { return p.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (p Point) WithSRID(srid int) Point {
	p.header = p.header.withSRID(srid)

	return p
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (p Point) Layout() Layout { return p.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (p Point) WithLayout(layout Layout) Point {
	p.header = p.header.withLayout(layout)

	return p
}

// IsEmpty reports whether it has no position.
func (p Point) IsEmpty() bool { return p.empty }

// String returns the geometry as [EWKT] does.
func (p Point) String() string { return EWKT(p) }

// Value encodes the geometry for a query, as hex EWKB.
func (p Point) Value() (driver.Value, error) { return hexValue(p) }

// Scan reads a Point column. It returns an error for NULL, which a
// *Point holds, and for another type of geometry.
func (p *Point) Scan(src any) error { return scan(p, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (p Point) MarshalJSON() ([]byte, error) { return GeoJSON(p) }

// UnmarshalJSON reads a GeoJSON Point.
func (p *Point) UnmarshalJSON(data []byte) error { return unmarshal(p, data) }

// UnmarshalText reads a Point as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (p *Point) UnmarshalText(text []byte) error { return unmarshalText(p, text) }

func (p Point) head() header   { return p.header }
func (p Point) shape() operand { return geometryOperand(p) }

// Type returns [TypeLineString].
func (l LineString) Type() Type { return TypeLineString }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (l LineString) SRID() int { return l.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (l LineString) WithSRID(srid int) LineString {
	l.header = l.header.withSRID(srid)

	return l
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (l LineString) Layout() Layout { return l.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (l LineString) WithLayout(layout Layout) LineString {
	l.header = l.header.withLayout(layout)

	return l
}

// IsEmpty reports whether it has no coordinates.
func (l LineString) IsEmpty() bool { return len(l.Coords) == 0 }

// String returns the geometry as [EWKT] does.
func (l LineString) String() string { return EWKT(l) }

// Value encodes the geometry for a query, as hex EWKB.
func (l LineString) Value() (driver.Value, error) { return hexValue(l) }

// Scan reads a LineString column. It returns an error for NULL, which a
// *LineString holds, and for another type of geometry.
func (l *LineString) Scan(src any) error { return scan(l, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (l LineString) MarshalJSON() ([]byte, error) { return GeoJSON(l) }

// UnmarshalJSON reads a GeoJSON LineString.
func (l *LineString) UnmarshalJSON(data []byte) error { return unmarshal(l, data) }

// UnmarshalText reads a LineString as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (l *LineString) UnmarshalText(text []byte) error { return unmarshalText(l, text) }

func (l LineString) head() header   { return l.header }
func (l LineString) shape() operand { return geometryOperand(l) }

// Type returns [TypePolygon].
func (p Polygon) Type() Type { return TypePolygon }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (p Polygon) SRID() int { return p.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (p Polygon) WithSRID(srid int) Polygon {
	p.header = p.header.withSRID(srid)

	return p
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (p Polygon) Layout() Layout { return p.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (p Polygon) WithLayout(layout Layout) Polygon {
	p.header = p.header.withLayout(layout)

	return p
}

// IsEmpty reports whether it has no coordinates.
func (p Polygon) IsEmpty() bool { return len(p.Rings) == 0 }

// String returns the geometry as [EWKT] does.
func (p Polygon) String() string { return EWKT(p) }

// Value encodes the geometry for a query, as hex EWKB.
func (p Polygon) Value() (driver.Value, error) { return hexValue(p) }

// Scan reads a Polygon column. It returns an error for NULL, which a
// *Polygon holds, and for another type of geometry.
func (p *Polygon) Scan(src any) error { return scan(p, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (p Polygon) MarshalJSON() ([]byte, error) { return GeoJSON(p) }

// UnmarshalJSON reads a GeoJSON Polygon.
func (p *Polygon) UnmarshalJSON(data []byte) error { return unmarshal(p, data) }

// UnmarshalText reads a Polygon as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (p *Polygon) UnmarshalText(text []byte) error { return unmarshalText(p, text) }

func (p Polygon) head() header   { return p.header }
func (p Polygon) shape() operand { return geometryOperand(p) }

// Type returns [TypeMultiPoint].
func (m MultiPoint) Type() Type { return TypeMultiPoint }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (m MultiPoint) SRID() int { return m.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (m MultiPoint) WithSRID(srid int) MultiPoint {
	m.header = m.header.withSRID(srid)

	return m
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (m MultiPoint) Layout() Layout { return m.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (m MultiPoint) WithLayout(layout Layout) MultiPoint {
	m.header = m.header.withLayout(layout)

	return m
}

// IsEmpty reports whether it has no coordinates.
func (m MultiPoint) IsEmpty() bool { return len(m.Coords) == 0 }

// String returns the geometry as [EWKT] does.
func (m MultiPoint) String() string { return EWKT(m) }

// Value encodes the geometry for a query, as hex EWKB.
func (m MultiPoint) Value() (driver.Value, error) { return hexValue(m) }

// Scan reads a MultiPoint column. It returns an error for NULL, which a
// *MultiPoint holds, and for another type of geometry.
func (m *MultiPoint) Scan(src any) error { return scan(m, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (m MultiPoint) MarshalJSON() ([]byte, error) { return GeoJSON(m) }

// UnmarshalJSON reads a GeoJSON MultiPoint.
func (m *MultiPoint) UnmarshalJSON(data []byte) error { return unmarshal(m, data) }

// UnmarshalText reads a MultiPoint as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (m *MultiPoint) UnmarshalText(text []byte) error { return unmarshalText(m, text) }

func (m MultiPoint) head() header   { return m.header }
func (m MultiPoint) shape() operand { return geometryOperand(m) }

// Type returns [TypeMultiLineString].
func (m MultiLineString) Type() Type { return TypeMultiLineString }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (m MultiLineString) SRID() int { return m.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (m MultiLineString) WithSRID(srid int) MultiLineString {
	m.header = m.header.withSRID(srid)

	return m
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (m MultiLineString) Layout() Layout { return m.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (m MultiLineString) WithLayout(layout Layout) MultiLineString {
	m.header = m.header.withLayout(layout)

	return m
}

// IsEmpty reports whether it has no coordinates.
func (m MultiLineString) IsEmpty() bool { return len(m.Lines) == 0 }

// String returns the geometry as [EWKT] does.
func (m MultiLineString) String() string { return EWKT(m) }

// Value encodes the geometry for a query, as hex EWKB.
func (m MultiLineString) Value() (driver.Value, error) { return hexValue(m) }

// Scan reads a MultiLineString column. It returns an error for NULL, which a
// *MultiLineString holds, and for another type of geometry.
func (m *MultiLineString) Scan(src any) error { return scan(m, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (m MultiLineString) MarshalJSON() ([]byte, error) { return GeoJSON(m) }

// UnmarshalJSON reads a GeoJSON MultiLineString.
func (m *MultiLineString) UnmarshalJSON(data []byte) error { return unmarshal(m, data) }

// UnmarshalText reads a MultiLineString as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (m *MultiLineString) UnmarshalText(text []byte) error { return unmarshalText(m, text) }

func (m MultiLineString) head() header   { return m.header }
func (m MultiLineString) shape() operand { return geometryOperand(m) }

// Type returns [TypeMultiPolygon].
func (m MultiPolygon) Type() Type { return TypeMultiPolygon }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (m MultiPolygon) SRID() int { return m.header.srid() }

// WithSRID returns a copy that says its coordinates are in srid. It doesn't
// convert them, which [Transform] does in a query.
func (m MultiPolygon) WithSRID(srid int) MultiPolygon {
	m.header = m.header.withSRID(srid)

	return m
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (m MultiPolygon) Layout() Layout { return m.header.layout }

// WithLayout returns a copy whose coordinates have the ordinates in layout.
func (m MultiPolygon) WithLayout(layout Layout) MultiPolygon {
	m.header = m.header.withLayout(layout)

	return m
}

// IsEmpty reports whether it has no coordinates.
func (m MultiPolygon) IsEmpty() bool { return len(m.Polygons) == 0 }

// String returns the geometry as [EWKT] does.
func (m MultiPolygon) String() string { return EWKT(m) }

// Value encodes the geometry for a query, as hex EWKB.
func (m MultiPolygon) Value() (driver.Value, error) { return hexValue(m) }

// Scan reads a MultiPolygon column. It returns an error for NULL, which a
// *MultiPolygon holds, and for another type of geometry.
func (m *MultiPolygon) Scan(src any) error { return scan(m, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (m MultiPolygon) MarshalJSON() ([]byte, error) { return GeoJSON(m) }

// UnmarshalJSON reads a GeoJSON MultiPolygon.
func (m *MultiPolygon) UnmarshalJSON(data []byte) error { return unmarshal(m, data) }

// UnmarshalText reads a MultiPolygon as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (m *MultiPolygon) UnmarshalText(text []byte) error { return unmarshalText(m, text) }

func (m MultiPolygon) head() header   { return m.header }
func (m MultiPolygon) shape() operand { return geometryOperand(m) }

// Type returns [TypeGeometryCollection].
func (c GeometryCollection) Type() Type { return TypeGeometryCollection }

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (c GeometryCollection) SRID() int { return c.header.srid() }

// WithSRID returns a copy that says its coordinates, and those of each
// geometry in it, are in srid. It doesn't convert them, which [Transform] does
// in a query.
func (c GeometryCollection) WithSRID(srid int) GeometryCollection {
	return c.withHeader(c.header.withSRID(srid))
}

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (c GeometryCollection) Layout() Layout { return c.header.layout }

// WithLayout returns a copy whose coordinates, and those of each geometry in
// it, have the ordinates in layout.
func (c GeometryCollection) WithLayout(layout Layout) GeometryCollection {
	return c.withHeader(c.header.withLayout(layout))
}

// IsEmpty reports whether every geometry in it is empty.
func (c GeometryCollection) IsEmpty() bool {
	return !slices.ContainsFunc(c.Geometries, func(g Geometry) bool { return g != nil && !g.IsEmpty() })
}

// String returns the geometry as [EWKT] does.
func (c GeometryCollection) String() string { return EWKT(c) }

// Value encodes the geometry for a query, as hex EWKB.
func (c GeometryCollection) Value() (driver.Value, error) { return hexValue(c) }

// Scan reads a GeometryCollection column. It returns an error for NULL, which a
// *GeometryCollection holds, and for another type of geometry.
func (c *GeometryCollection) Scan(src any) error { return scan(c, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (c GeometryCollection) MarshalJSON() ([]byte, error) { return GeoJSON(c) }

// UnmarshalJSON reads a GeoJSON GeometryCollection.
func (c *GeometryCollection) UnmarshalJSON(data []byte) error { return unmarshal(c, data) }

// UnmarshalText reads a GeometryCollection as [ParseWKT] does, such as from a query
// string. An empty one is an error.
func (c *GeometryCollection) UnmarshalText(text []byte) error { return unmarshalText(c, text) }

func (c GeometryCollection) head() header   { return c.header }
func (c GeometryCollection) shape() operand { return geometryOperand(c) }
