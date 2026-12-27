# Public API (v0.1)

The design that phase 1 implements, on framework v0.4.0. The doc comments are the
reference. Evidence for the choices is in [RESEARCH.md](RESEARCH.md), and what changed
since the proposal is [at the end](#changes-since-the-proposal).

```go
import "github.com/muimsd/laravel-postgis-go/postgis"
```

## 1. Models

```go
type Place struct {
	model.Model

	ID       int64                             `json:"id"`
	Name     string                            `json:"name"`
	Location postgis.Geography[postgis.Point]  `json:"location"` // geography(Point,4326)
	Footprint *postgis.Polygon                 `json:"footprint"` // geometry, nullable
}

place := Place{
	Name:     "Office",
	Location: postgis.NewGeography(postgis.NewPoint(13.405, 52.52)), // longitude, latitude
}
err := model.Create(ctx, &place)

place.Location.V.X // 13.405
```

- **A bare type is a `geometry` column. `Geography[T]` is a `geography` column.** The
  wrapper follows `db.JSON[T]`, with the value in `.V`.
- Types: `Point`, `LineString`, `Polygon`, `MultiPoint`, `MultiLineString`,
  `MultiPolygon`, `GeometryCollection`. `AnyGeometry` holds whichever type a mixed column
  contains.
- A field serializes as a GeoJSON geometry and parses from one.
- NULL into a non-pointer field, or the wrong geometry type, is an error that names the
  fix.

### SRID, Z and M

```go
p := postgis.NewPoint(500000, 5800000).WithSRID(25833)
p.SRID() // 25833
```

- One type per geometry. SRID, Z, M and emptiness are data on it.
- The default is 4326, including for a literal such as `postgis.Point{X: 1, Y: 2}`.
  `WithSRID(postgis.NoSRID)` is explicit, because PostGIS silently accepts SRID 0 into a
  4326 column.
- `EWKT` writes `SRID=0;` for `NoSRID`, so that it never reads back as 4326.
- A `GeometryCollection` gives its members its own SRID and layout.
- NaN and infinite coordinates are errors, both to write and to read.
- GeoJSON output for any other SRID is an error, since RFC 7946 is WGS 84 only.
  Transform first.

### Conversion

```go
g, err := postgis.ParseWKT("SRID=4326;POINT(1 2)") // also ParseEWKB, ParseGeoJSON
postgis.WKT(g); postgis.EWKT(g); postgis.EWKB(g); postgis.GeoJSON(g)
```

### Requests

```go
type StorePlace struct {
	Name     string                       `json:"name"`
	Location postgis.Input[postgis.Point] `json:"location"` // GeoJSON
}

form, err := r.Validate[StorePlace]() // 422 unless it's a GeoJSON Point without a height
location, err := form.Location.Geometry()
```

Laravel's form binder fills fields itself and never calls `UnmarshalJSON`, so a bare
`Point` in a form can't take GeoJSON. There it reads WKT text and rejects an object,
rather than become the point 0, 0. `r.JSON[T]()` does decode GeoJSON into the types.

`Input` checks the GeoJSON, but not that an area's outline doesn't cross itself, which
only PostGIS can tell. The rule `postgis.Valid` asks it:

```go
rule.Field(&f.Area, postgis.Valid) // 422: "... must be a valid shape: self-intersection at 0.5 0.5."
```

It's separate because it needs a query.

A form may hold 1,000 inputs by default (`SERVER_MAX_INPUT_VARS`), which is an area of
about 330 positions.

## 2. Migrations

```go
func createPlacesTable(ctx context.Context) error {
	if err := postgis.EnsureExtension(ctx); err != nil {
		return err
	}
	err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Geography("location").SpatialIndex()  // Laravel's own methods
		table.Geometry("footprint").Nullable()
		table.Index("footprint").Algorithm("spgist") // or "brin"
	})
	if err != nil {
		return err
	}

	return postgis.SetColumnTypes(ctx, "places",
		postgis.GeographyColumn("location", postgis.TypePoint),
		postgis.GeometryColumn("footprint", postgis.TypePolygon, 4326),
	)
}
```

`SetColumnTypes` runs one `ALTER TABLE` after the table exists, because Blueprint has no
hook for custom column types. Laravel was asked for a subtype and SRID, and doesn't plan
them ([laravel/go-framework#940](https://github.com/laravel/go-framework/issues/940)).

There are no index helpers except `postgis.CreateBoundsIndex(ctx, "places", "location")`,
which builds the expression index that bounding-box queries on a geography column need.

## 3. Queries

### Filtering

```go
home := postgis.NewGeography(postgis.NewPoint(13.405, 52.52))

places, err := model.Query[Place]().
	WhereEq("open", true).
	Scope(postgis.DWithin("location", home, 500).Where). // metres
	Get(ctx)

db.Table("places").Scope(postgis.DWithin("location", home, 500).Where) // same helper
```

The trailing `.Where` lets Go infer the model type. Without it, every call would need
`postgis.DWithin[Place](...)`.

Combine predicates with `.And`, `.Or` and `postgis.Not`.

| Predicate | Geography | Uses a spatial index |
| --- | --- | --- |
| `DWithin`, `Intersects`, `Covers`, `CoveredBy` | Yes | Yes |
| `Contains`, `Within`, `Touches`, `Crosses`, `Overlaps` | No | Yes |
| `Equals` | No | Yes, but PostGIS fails with a BRIN index |
| `Disjoint` | No | **No** |
| `InBounds` | Compared as geometry | Yes; geography needs `CreateBoundsIndex` |
| `IsValid` | Checked as geometry | **No** |

In a model query, a column is checked and qualified as the ORM's own methods do: a
misspelled one panics with the same message, and a join isn't ambiguous.

### Nearest

```go
model.Query[Place]().Scope(postgis.Nearest("location", home, 10).OrderBy).Get(ctx)
model.Query[Place]().Scope(postgis.ByDistance("location", home).OrderBy).Paginate(r, r.Page(15))
```

### Bounding box

```go
postgis.InBounds("location", postgis.Bounds{West: 13, South: 52, East: 14, North: 53}).Where
```

Always compared as geometry, because geography boxes return wrong results. `West > East`
crosses the antimeridian and becomes two boxes. `Bounds` reads `west,south,east,north`
from a query string. Missing or unreadable bounds are a 400 when the query runs.

Laravel ignores an optional query parameter that it can't read, so make a geometry in a
query string `rule.Required`; otherwise a bad one becomes the point 0, 0.

### Computed values

```go
type NearbyPlace struct {
	Place
	Distance float64 `json:"distance"`
}

query := model.Query[Place]().Scope(postgis.Nearest("location", home, 10).OrderBy)

nearby, err := postgis.
	Select(query, postgis.Distance("location", home).As("distance")).
	Get[NearbyPlace](ctx)
```

`Select` keeps the model's columns and returns a `*db.Query`, so `With(...)` eager loads
do not apply.

Expressions: `Distance`, `Length`, `Area`, `Perimeter`, `Transform`, `Buffer`,
`Centroid`, `Simplify`. They nest: `postgis.Area(postgis.Transform("footprint", 25833))`.

### Escape hatch

```go
postgis.Func("ST_HausdorffDistance", postgis.Col("path"), route).As("deviation")
postgis.Func("ST_IsSimple", postgis.Col("path")).Predicate().Where
```

Function names must be plain identifiers, columns are quoted, everything else is bound.

## 4. GeoJSON and vector tiles

```go
// Full handlers are in example_test.go.
tile, err := postgis.TileLayer{
	Name: "places", Geometry: "location", ID: "id", Properties: []string{"name"},
}.Render(ctx, db.Table("places"), z, x, y) // []byte

fc, err := postgis.FeatureCollection{
	Geometry: "location", ID: "id", Properties: []string{"name"},
}.Render(ctx, db.Table("places").Limit(1000)) // jsontext.Value, for web.JSON
```

A tile holds `MaxFeatures` at most, 10,000 unless the layer says otherwise, and keeps the
first in the query's order. PostgreSQL builds a tile in memory: without a maximum, one tile of
the world over 10 million points took 107 seconds and 4.8 GB, and with it 23 ms.

Properties are an explicit list, so adding a private column to a table never publishes it
on a map.

## 5. Safety rules

- Values are always bound and identifiers always quoted.
- A distance filter compiles to `ST_DWithin`. There is no `Distance(...) < x` helper.
- SRIDs are never converted implicitly. PostGIS rejects a mismatch, and `Transform` is
  the way through.
- A `Geography` value against a `geometry` column is valid SQL, but skips the index. In a
  model query this panics and names the fix, since the model's field says what the column
  is. In a `db.Table` query the package can't see the type, so match them yourself.
- A geometry-only function on a geography column panics the same way.

## 6. Codec: write it in-house

| | orb | go-geom | In-house |
| --- | --- | --- | --- |
| Z/M | Dropped silently | Yes | Yes |
| Hostile input | Safe in our probe | 13 bytes allocated 4 GB | Bounded by input length |
| Accepts this driver's `string` | No | No | Yes |
| New dependency | Yes | Yes | No |

**Recommendation: in-house.** Either library would still need wrapping for scanning, type
errors, empties and equality, which is most of the work. EWKB is a small, stable format,
and we would test it with fixtures generated by PostGIS, plus fuzzing. The cost is owning
the WKT and GeoJSON parsers too.

Adapters for orb or go-geom could come later as separate modules.

## Changes since the proposal

- Columns are validated through the model, which also catches the geography and geometry
  mismatch that the proposal called undetectable.
- `Input[T]` is new, because the form binder ignores `UnmarshalJSON`.
- `GeographyColumn` has no SRID argument: v0.1 supports 4326 only.
- A boolean `Func` needs `.Predicate()` before `.Where`, so that only conditions have a
  `Where` method.
- `MaxFeatures` is new in v0.3, after measuring large tables.
- `IsValid` and the rule `Valid` are new in v0.5.
- `Input`, `Bounds` and `TileLayer` report bad requests as `*InputError`, a 400.
