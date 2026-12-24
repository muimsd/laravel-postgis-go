package postgis

import "database/sql/driver"

// Type returns the type of the geometry it holds, or [TypeGeometry] when it
// holds none.
func (a AnyGeometry) Type() Type {
	if a.V == nil {
		return TypeGeometry
	}

	return a.V.Type()
}

// SRID returns the ID of the spatial reference system, [WGS84] unless set.
func (a AnyGeometry) SRID() int { return a.head().srid() }

// Layout returns the ordinates that the coordinates have, [XY] unless set.
func (a AnyGeometry) Layout() Layout { return a.head().layout }

// IsEmpty reports whether it holds no geometry, or one without coordinates.
func (a AnyGeometry) IsEmpty() bool { return a.V == nil || a.V.IsEmpty() }

// String returns the geometry as [EWKT] does.
func (a AnyGeometry) String() string { return EWKT(a) }

// Value encodes the geometry for a query, as hex EWKB. It returns an error
// when it holds none: a *AnyGeometry holds NULL.
func (a AnyGeometry) Value() (driver.Value, error) { return hexValue(a) }

// Scan reads a column of any type of geometry. It returns an error for NULL,
// which a *AnyGeometry holds.
func (a *AnyGeometry) Scan(src any) error { return scan(a, src) }

// MarshalJSON encodes the geometry as [GeoJSON] does.
func (a AnyGeometry) MarshalJSON() ([]byte, error) { return GeoJSON(a) }

// UnmarshalJSON reads a GeoJSON geometry of any type.
func (a *AnyGeometry) UnmarshalJSON(data []byte) error { return unmarshal(a, data) }

// UnmarshalText reads a geometry of any type as [ParseWKT] does. An empty one is
// an error.
func (a *AnyGeometry) UnmarshalText(text []byte) error { return unmarshalText(a, text) }

func (a AnyGeometry) head() header {
	if a.V == nil {
		return header{}
	}

	return a.V.head()
}

func (a AnyGeometry) shape() operand { return geometryOperand(a) }
