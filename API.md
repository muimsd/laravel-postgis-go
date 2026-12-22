# Proposed public API (v0.1)

A proposal for review. Nothing here is implemented. The query shapes (`.Where`,
`.OrderBy`, `Select`) were compiled and run as stubs against framework v0.4.0; the rest
is design. Evidence is in [RESEARCH.md](RESEARCH.md).

```go
import "github.com/muimsd/laravel-postgis-go" // package postgis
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
- GeoJSON output for any other SRID is an error, since RFC 7946 is WGS 84 only.
  Transform first.

### Conversion

```go
g, err := postgis.ParseWKT("SRID=4326;POINT(1 2)") // also ParseEWKB, ParseGeoJSON
postgis.WKT(g); postgis.EWKT(g); postgis.EWKB(g); postgis.GeoJSON(g)
```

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
		postgis.GeographyColumn("location", postgis.TypePoint, 4326),
		postgis.GeometryColumn("footprint", postgis.TypePolygon, 4326),
	)
}
```

`SetColumnTypes` is a workaround: Blueprint has no hook for custom column types. It runs
one `ALTER TABLE`. If Laravel adds subtype and SRID, this helper becomes unnecessary
([UPSTREAM_ISSUE.md](UPSTREAM_ISSUE.md)).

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
| `Contains`, `Within`, `Touches`, `Crosses`, `Overlaps`, `Equals` | No | Yes |
| `Disjoint` | No | **No** |
| `InBounds` | Compared as geometry | Yes; geography needs `CreateBoundsIndex` |

### Nearest

```go
model.Query[Place]().Scope(postgis.Nearest("location", home, 10).OrderBy).Get(ctx)
model.Query[Place]().Scope(postgis.ByDistance("location", home).OrderBy).Paginate(r, 15)
```

### Bounding box

```go
postgis.InBounds("location", postgis.Bounds{West: 13, South: 52, East: 14, North: 53}).Where
```

Always compared as geometry, because geography boxes return wrong results. `West > East`
crosses the antimeridian and becomes two boxes.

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
postgis.Func("ST_IsValid", postgis.Col("footprint")).Where
```

Function names must be plain identifiers, columns are quoted, everything else is bound.

## 4. GeoJSON and vector tiles

```go
func Tile(r *web.Request) *web.Response // full handler in example/

tile, err := postgis.TileLayer{
	Name: "places", Geometry: "location", ID: "id", Properties: []string{"name"},
}.Render(ctx, db.Table("places"), z, x, y) // []byte

fc, err := postgis.FeatureCollection{
	Geometry: "location", ID: "id", Properties: []string{"name"},
}.Render(ctx, db.Table("places").Limit(1000)) // JSON
```

Properties are an explicit list, so adding a private column to a table never publishes it
on a map.

## 5. Safety rules

- Values are always bound and identifiers always quoted.
- A distance filter compiles to `ST_DWithin`. There is no `Distance(...) < x` helper.
- SRIDs are never converted implicitly. PostGIS rejects a mismatch, and `Transform` is
  the way through.
- **Known trap:** a `Geography` argument against a `geometry` column is valid SQL, but
  skips the index. Match the argument to the column. The package cannot see the column's
  type from its name.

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

## Decisions for you

1. **Field types.** Bare types for geometry with a `Geography[T]` wrapper, as above, or
   wrappers for both? I recommend the first: less nesting, and one way to write each.
2. **`.Where` / `.OrderBy` suffix.** I recommend it over explicit type arguments.
3. **In-house codec.** I recommend yes.
4. **Go support.** v0.1 supports Go 1.27 only, because the framework does. CI would add
   1.28 when it ships.
5. **Test dependency.** `testcontainers-go` would be a test-only entry in `go.mod`. I
   suggest putting integration tests in a nested module so users never download it.
