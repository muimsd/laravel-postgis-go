# Upstream issue draft

For `laravel/go-framework`. It is an issue because the repository does not accept outside
pull requests. Not submitted.

---

**Title:** Let `Geometry` and `Geography` columns set a subtype and SRID

I'm building a store locator on PostGIS. Each place has one point, so I want the column to
be `geography(Point, 4326)` and the database to reject anything else.

`table.Geometry("location")` creates a bare `geometry` column, and
`table.Geography("location")` creates `geography(geometry, 4326)`. Neither can limit the
column to points, and a geometry column can't declare its SRID. A bare `geometry` column
accepts a polygon, or coordinates in another projection, and the mistake only shows up
later, when a query fails with "Operation on mixed SRID geometries".

Today I create the table and then change the column in the same migration:

```go
err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
	table.ID()
	table.Geography("location").SpatialIndex()
})
if err != nil {
	return err
}
_, err = db.Exec(ctx, `alter table "places" alter column "location" type geography(Point, 4326)`)
```

That works, but the blueprint no longer describes the real column, and a later
`table.Geography("location").Change()` would drop the restriction.

I'd like to write:

```go
table.Geography("location").Subtype("point")
table.Geometry("boundary").Subtype("polygon").SRID(4326)
```

On PostgreSQL these would become `geography(point, 4326)` and `geometry(polygon, 4326)`.
Without the new modifiers, the output would stay as it is now. MySQL supports both ideas
too, as `point srid 4326`. Laravel for PHP offers this as
`$table->geometry('boundary', subtype: 'polygon', srid: 4326)`.

The column types are chosen in `Blueprint.columnType` in `db/schema_grammar.go`.

Versions: `go.laravel.com` v0.4.0, Go 1.27.5, PostGIS 3.5.3.
