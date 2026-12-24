package postgis

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
)

// EnsureExtension installs the PostGIS extension unless the database has it.
// Call it in a migration before the first spatial column:
//
//	func createPlacesTable(ctx context.Context) error {
//		if err := postgis.EnsureExtension(ctx); err != nil {
//			return err
//		}
//		// ...
//	}
//
// It returns an error on other databases, and when the PostgreSQL role may not
// create extensions.
func EnsureExtension(ctx context.Context) error {
	return exec(ctx, "create extension if not exists postgis")
}

func exec(ctx context.Context, sql string) error {
	conn := db.From(ctx)
	if d := conn.Dialect(); d != db.Postgres {
		return fmt.Errorf("postgis: PostGIS runs on PostgreSQL, not %s", d)
	}
	_, err := conn.Exec(ctx, sql)

	return err
}

// ColumnType is the type that [SetColumnTypes] gives a column.
type ColumnType struct {
	name, kind string
	geometry   Type
	srid       int
	layout     Layout
}

// GeometryColumn describes a geometry column that holds one type of geometry
// in one SRID, such as geometry(Polygon,4326). [TypeGeometry] allows any type.
func GeometryColumn(name string, t Type, srid int) ColumnType {
	return ColumnType{name: name, kind: "geometry", geometry: t, srid: srid}
}

// GeographyColumn describes a geography column that holds one type of
// geometry, such as geography(Point,4326).
func GeographyColumn(name string, t Type) ColumnType {
	return ColumnType{name: name, kind: "geography", geometry: t, srid: WGS84}
}

// WithLayout returns the type for coordinates with the ordinates in layout,
// such as geometry(PointZ,4326) for [XYZ].
func (c ColumnType) WithLayout(layout Layout) ColumnType {
	c.layout = layout

	return c
}

// sql returns the column's type.
func (c ColumnType) sql() (string, error) {
	if c.geometry > TypeGeometryCollection || c.layout > XYZM {
		return "", fmt.Errorf("postgis: %s %s isn't a type for the column %s", c.geometry, c.layout, c.name)
	}
	if c.srid < 0 || c.srid > maxSRID {
		return "", fmt.Errorf("postgis: %d isn't an SRID for the column %s", c.srid, c.name)
	}

	return fmt.Sprintf("%s(%s%s,%d)", c.kind, c.geometry, strings.TrimPrefix(c.layout.String(), "XY"), c.srid), nil
}

// SetColumnTypes limits spatial columns to one type of geometry and one SRID,
// which Laravel's Geometry and Geography columns can't say. Call it in the
// migration that creates them:
//
//	err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
//		table.ID()
//		table.Geography("location").SpatialIndex()
//		table.Geometry("footprint").Nullable()
//	})
//	if err != nil {
//		return err
//	}
//
//	return postgis.SetColumnTypes(ctx, "places",
//		postgis.GeographyColumn("location", postgis.TypePoint),
//		postgis.GeometryColumn("footprint", postgis.TypePolygon, postgis.WGS84),
//	)
//
// The columns keep their indexes. On a table with rows, PostgreSQL locks the
// table while it checks each one, and fails when one doesn't fit. Changing the
// column later with the blueprint's Change removes the limit, so call this
// again after it.
func SetColumnTypes(ctx context.Context, table string, columns ...ColumnType) error {
	if len(columns) == 0 {
		return nil
	}
	changes := make([]string, len(columns))
	for i, column := range columns {
		sql, err := column.sql()
		if err != nil {
			return err
		}
		changes[i] = "alter column " + db.Postgres.Quote(column.name) + " type " + sql
	}

	return exec(ctx, "alter table "+db.Postgres.Quote(table)+" "+strings.Join(changes, ", "))
}

// CreateBoundsIndex adds the index that [InBounds] and [TileLayer] use on a
// geography column, which they read as a geometry. Its name is like
// places_location_boundsindex. A geometry column doesn't need it: the
// blueprint's SpatialIndex is enough.
//
// Drop it with the blueprint's DropIndex.
func CreateBoundsIndex(ctx context.Context, table, column string) error {
	name := strings.ReplaceAll(table, ".", "_") + "_" + column + "_boundsindex"

	return exec(ctx, "create index "+db.Postgres.Quote(name)+" on "+db.Postgres.Quote(table)+" using gist (("+db.Postgres.Quote(column)+"::geometry))")
}
