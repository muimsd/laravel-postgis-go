# PostGIS for Laravel Go

[![Tests](https://github.com/muimsd/laravel-postgis-go/actions/workflows/tests.yml/badge.svg)](https://github.com/muimsd/laravel-postgis-go/actions/workflows/tests.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/muimsd/laravel-postgis-go/postgis.svg)](https://pkg.go.dev/github.com/muimsd/laravel-postgis-go/postgis)

Typed geometry fields, spatial queries, GeoJSON and vector tiles for [Laravel Go](https://laravel.com/go), on PostgreSQL with [PostGIS](https://postgis.net).

```go
home := postgis.NewGeography(postgis.NewPoint(13.405, 52.52)) // longitude, latitude

places, err := model.Query[models.Place]().
	Scope(postgis.DWithin("location", home, 500).Where). // metres
	Scope(postgis.Nearest("location", home, 10).OrderBy).
	Get(ctx)
```

- Models read and write typed geometries, which encode as GeoJSON.
- Filters compile to forms that use a spatial index, and every value is bound as a parameter.
- Mistakes are errors, not wrong data: NULL into a plain field, a line into a point, or mixed SRIDs.
- No cgo, and no dependency beyond the framework.

To see it at work, run the [demo application](https://github.com/muimsd/laravel-postgis-go-demo), a bakery that delivers by bike.

> **Laravel Go is in beta**, before version 1.0, and may change between releases. This package supports the version in the [compatibility table](#compatibility) and is itself before 1.0.

**Contents:** [Install](#install) · [Quick start](#quick-start) · [Geometry or geography?](#geometry-or-geography) · [Fields](#fields) · [Functions](#functions) · [Maps](#maps) · [Large tables](#large-tables) · [Requests](#requests) · [Compatibility](#compatibility) · [API reference](https://pkg.go.dev/github.com/muimsd/laravel-postgis-go/postgis)

## Install

```shell
go get github.com/muimsd/laravel-postgis-go/postgis
```

Then import it:

```go
import "github.com/muimsd/laravel-postgis-go/postgis"
```

There is nothing to register. You need a PostgreSQL server with PostGIS, and `postgres.Driver` in your application's `Drivers`, as in a new application.

## Quick start

### 1. Create a table

```go
func createPlacesTable(ctx context.Context) error {
	if err := postgis.EnsureExtension(ctx); err != nil {
		return err
	}

	err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Geography("location").SpatialIndex()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	// Accept only points in SRID 4326.
	return postgis.SetColumnTypes(ctx, "places",
		postgis.GeographyColumn("location", postgis.TypePoint),
	)
}
```

`Geography`, `Geometry` and `SpatialIndex` are Laravel's own. If your database role may not create extensions, have an administrator run `create extension postgis` once; `EnsureExtension` then has nothing to do.

### 2. Add a field

```go
type Place struct {
	ID        int64                            `json:"id"`
	Name      string                           `json:"name"`
	Location  postgis.Geography[postgis.Point] `json:"location"`
	CreatedAt time.Time                        `json:"created_at"`
	UpdatedAt time.Time                        `json:"updated_at"`
}
```

### 3. Write and query

```go
place := Place{Name: "Office", Location: postgis.NewGeography(postgis.NewPoint(13.405, 52.52))}
err := model.Create(ctx, &place)

// The ten nearest places, with their distance in metres.
type NearbyPlace struct {
	Place
	Distance float64 `json:"distance"`
}

nearest := model.Query[Place]().Scope(postgis.Nearest("location", home, 10).OrderBy)
nearby, err := postgis.
	Select(nearest, postgis.Distance("location", home).As("distance")).
	Get[NearbyPlace](ctx)
```

The [example application](https://github.com/muimsd/laravel-postgis-go/tree/main/example) puts this on a map.

## Geometry or geography?

PostGIS has two types of column, and choosing the wrong one is the most common mistake.

| | Geography | Geometry |
| --- | --- | --- |
| Field | `postgis.Geography[postgis.Point]` | `postgis.Point` |
| Column | `table.Geography("location")` | `table.Geometry("location")` |
| Shape of the world | A globe | A flat plane |
| Units of distance and area | Metres | Those of the SRID, which are **degrees** for 4326 |
| Speed | Slower to measure | Faster |
| Functions | The ones [marked below](#functions) | All |
| Use it for | Longitudes and latitudes of real places | A local projection, or functions that a geography lacks |

If you store longitudes and latitudes and ask "how far" or "how near", use a geography.

A distance on a 4326 geometry is in degrees, and a degree of longitude is 111 km at the equator but 68 km in Berlin. `DWithin("location", point, 500)` on such a column therefore matches everything on Earth.

**Compare like with like.** PostgreSQL accepts a geography value for a geometry column, but then reads every row instead of the index. A model query panics on this and names the fix. A `db.Table` query can't see the column's type, so there it's up to you.

## Fields

| Type | Holds |
| --- | --- |
| `Point`, `LineString`, `Polygon` | One shape |
| `MultiPoint`, `MultiLineString`, `MultiPolygon` | Several of one type |
| `GeometryCollection` | Several of any type |
| `AnyGeometry` | Whichever type the column has |
| `Geography[T]` | Any of these, in a geography column, as `.V` |

- **Nullable columns** need a pointer, such as `*postgis.Polygon`.
- **SRID** is 4326 unless you set it: `postgis.NewPoint(x, y).WithSRID(25833)`. The package never converts one for you; use `Transform`.
- **Heights and measures** are data on the same types: `postgis.NewPointZ(x, y, z)`, or `.WithLayout(postgis.XYZM)`.
- **Text formats:** `ParseWKT`, `ParseGeoJSON` and `ParseEWKB` read, and `WKT`, `EWKT`, `GeoJSON` and `EWKB` write.

## Functions

The first argument is a column's name, or an expression. The second is a geometry, a geography, or a column as `postgis.Col("zones.boundary")`. In a model query, column names are checked and qualified as in the ORM's own methods.

### Filters

Use one with `.Where`, and combine them with `.And`, `.Or` and `postgis.Not`.

| Function | Matches rows whose shape | Geography | Uses an index |
| --- | --- | --- | --- |
| `DWithin(column, shape, distance)` | is within a distance | Yes | Yes |
| `Intersects(column, shape)` | shares any position | Yes | Yes |
| `Covers(column, shape)` | has no part of the other outside it | Yes | Yes |
| `CoveredBy(column, shape)` | has no part outside the other | Yes | Yes |
| `Contains(column, shape)` | covers the other, and not only at its edge | No | Yes |
| `Within(column, shape)` | is contained by the other | No | Yes |
| `Touches(column, shape)` | meets the other only at the edges | No | Yes |
| `Crosses(column, shape)` | passes through the other | No | Yes |
| `Overlaps(column, shape)` | shares some of its space | No | Yes |
| `Equals(column, shape)` | covers the same space | No | Yes, but PostGIS fails on a BRIN index |
| `Disjoint(column, shape)` | shares nothing | No | **No** |
| `InBounds(column, bounds)` | has a bounding box that meets the bounds | Yes | Yes; a geography needs [`CreateBoundsIndex`](#maps) |
| `IsValid(column)` | isn't broken, such as by an outline that crosses itself | Yes | **No** |

`Not` can't use an index either. `postgis.Not(postgis.IsValid("area"))` finds the broken shapes in a table.

### Order

| Function | |
| --- | --- |
| `Nearest(column, shape, n)` | The `n` nearest rows, nearest first |
| `ByDistance(column, shape)` | All rows by distance, for `Limit` or `Paginate` |

Use them with `.OrderBy`. Both read a GiST or SP-GiST index in order. `CursorPaginate` doesn't work with them.

### Values

Select one with `.As("name")`, into a field of that name.

| Function | Result | Geography |
| --- | --- | --- |
| `Distance(column, shape)` | Number | Yes, in metres |
| `Length(column)`, `Perimeter(column)` | Number | Yes, in metres |
| `Area(column)` | Number | Yes, in square metres |
| `Buffer(column, radius)` | Shape | Yes, in metres |
| `Centroid(column)` | Shape | Yes |
| `Transform(column, srid)` | Shape | No |
| `Simplify(column, tolerance)` | Shape, or NULL | No |
| `Func(name, args...)` | Whatever the SQL function returns | Depends on it |

They nest, as in `postgis.Area(postgis.Transform("footprint", 25833))`. Cast a column with `postgis.Col("location").Geometry()` or `.Geography()`.

`Func` calls any function the package has no method for:

```go
postgis.Func("ST_HausdorffDistance", postgis.Col("path"), route).As("deviation")
query.Scope(postgis.Func("ST_IsSimple", postgis.Col("path")).Predicate().Where)
```

Filter by distance with `DWithin`, never by comparing `Distance`, which can't use an index.

### Migrations

| Function | |
| --- | --- |
| `EnsureExtension(ctx)` | Installs PostGIS unless it's there |
| `SetColumnTypes(ctx, table, columns...)` | Limits columns to a type and SRID, with `GeometryColumn` and `GeographyColumn` |
| `CreateBoundsIndex(ctx, table, column)` | The index that maps need on a geography column |

## Maps

`Bounds` reads `?bbox=west,south,east,north`, also across the 180th meridian. `FeatureCollection` and `TileLayer` render rows:

```go
places, err := postgis.FeatureCollection{
	Geometry:   "location",
	ID:         "id",
	Properties: []string{"name"},
}.Render(r, db.Table("places").
	Scope(postgis.InBounds("location", filters.BBox).Where).
	Limit(1000))

tile, err := postgis.TileLayer{
	Name:       "places",
	Geometry:   "location",
	ID:         "id",
	Properties: []string{"name"},
}.Render(r, db.Table("places"), z, x, y)
```

Only the properties you list are sent, so a private column never ends up on a public map.

On a geography column, both kinds of query need an index of their own. Add it in the migration:

```go
postgis.CreateBoundsIndex(ctx, "places", "location")
```

Complete handlers are in the [example](https://github.com/muimsd/laravel-postgis-go/tree/main/example/handlers/places).

### Large tables

Filters that use an index stay fast: finding the ten nearest of 10 million places takes a few milliseconds. A zoomed-out map is what gets slow, because all of the table is in view.

- **Tiles hold 10,000 features at most.** The rest are left out without an error. Set `MaxFeatures` on the layer for another maximum, or to -1 for none. Without one, a tile of the whole world can use all of the server's memory.
- **Choose what a crowded tile keeps.** Order the query by what matters, as in `db.Table("cities").OrderByDesc("population")`. Without an order, parts of the tile are usually empty.
- **Use fewer rows for zoomed-out tiles.** An order reads every row in the tile, which takes seconds for millions. At low zooms, filter the query to the important rows, or read a smaller table.
- **Give GeoJSON a limit, and don't sort a wide view.** PostgreSQL sorts every row in the box before it applies the limit.
- **Set a deadline** on the context you pass, with `context.WithTimeout`. PostgreSQL stops the query when it passes.

## Requests

Laravel's form binder doesn't call `UnmarshalJSON`, so take GeoJSON in a form with `postgis.Input`, which validates it too:

```go
type StorePlace struct {
	Name     string                       `json:"name"`
	Location postgis.Input[postgis.Point] `json:"location"`
}

form, err := r.Validate[StorePlace]() // 422 unless location is a GeoJSON Point with two coordinates
// ...
location, err := form.Location.Geometry()
```

- **Broken shapes:** `Input` takes an area whose outline crosses itself, which PostGIS can't measure reliably. Add the rule `postgis.Valid` to refuse one, as [below](#refuse-broken-shapes).
- **Large shapes:** a form holds 1,000 inputs by default, which is about 330 positions. Raise `SERVER_MAX_INPUT_VARS` for more.
- **Heights:** `Input` refuses them, because a column takes them only if you made it for them. `r.JSON` reads them.
- **Query strings:** a `Geography` field reads WKT, as in `?at=POINT(13.4 52.5)`, and refuses one that a query would fail on. Make it `rule.Required`, because Laravel ignores an optional value it can't read and would leave the point 0, 0.

### Refuse broken shapes

People who draw an area on a map sooner or later cross its outline. Give the field the rule `postgis.Valid`, which asks PostGIS:

```go
func (f *StoreZone) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.Area, postgis.Valid),
	)
}
```

The request then fails with a 422 that says what's wrong and where: "The area field must be a valid shape: self-intersection at 13.4 52.5." For a message of your own, use `rule.Message(postgis.Valid, "The outline crosses itself.")`.

The rule also takes a geometry or a `Geography` field. It runs one query for each shape.

## Compatibility

| | Supported | Tested |
| --- | --- | --- |
| Laravel Go | v0.5 | v0.5.0 |
| Go | 1.27 and later | 1.27 |
| PostGIS | 3.4 and later | 3.4 on PostgreSQL 16, 3.5 on 17, 3.6 on 18 |

Connections in pgx's simple protocol, which a pooler may need, are tested too.

The package follows [semantic versioning](https://semver.org). Before 1.0, a minor version may break the API, and the [changelog](CHANGELOG.md) says how.

## More

- [Delivery zones](https://github.com/muimsd/laravel-postgis-go-demo): a complete application on this package. Customers see who delivers to their street, and staff draw the zones on a map.
- [CONTRIBUTING.md](CONTRIBUTING.md): how to run the tests.
- [docs/API.md](docs/API.md) and [docs/RESEARCH.md](docs/RESEARCH.md): the design and the evidence behind it.

This is a community package, not made or endorsed by Laravel. It's open source under the [MIT license](https://github.com/muimsd/laravel-postgis-go/blob/main/LICENSE).
