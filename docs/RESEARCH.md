# Phase 0 research

Researched 2026-12-22.

| | |
| --- | --- |
| Framework | `go.laravel.com` **v0.4.0** (2026-12-16), commit `1ba7bf63`, the latest tag |
| Skeleton | `github.com/laravel/go` v0.4.0 |
| Go | 1.27.5. The framework's `go.mod` requires `go 1.27` |
| Tested against | PostGIS 3.5.3 on PostgreSQL 17, and 3.4.3 on PostgreSQL 16 where stated |

File references are to the framework at v0.4.0. **[source]** means read in the code.
**[ran]** means confirmed by running it against PostGIS. The spike code is not part
of this repository.

**Import path.** `go.laravel.com` is current. It is the module path in the framework's
`go.mod`, the one the skeleton requires, and the one the live docs use.
`github.com/laravel/go-framework` is only the repository behind that vanity path.

## Corrections to the brief

1. **SP-GiST and BRIN need no helper.** `table.Index("location").Algorithm("spgist")`
   and `.Algorithm("brin")` already work (`db/schema_blueprint.go:1086`,
   `db/schema_grammar.go:315-321`). [ran] We should document them, not wrap them.
2. **Upstream does not accept outside pull requests.** `CONTRIBUTING.md` on the default
   branch says every change starts as an issue, which the Laravel team approves and an
   agent implements. The request for a subtype and SRID
   was therefore an issue, [laravel/go-framework#940](https://github.com/laravel/go-framework/issues/940),
   which Laravel closed as not planned on 2026-12-25.
3. **"Latest two Go versions" is not possible yet.** The framework requires Go 1.27 and
   Go 1.26 is the other supported release. CI can test only 1.27 until 1.28 ships.
4. **`model.Builder` has no `SelectRaw`.** Only `db.Query` has it (`db/query.go:251`).
   Computed columns therefore have to leave the model builder. See (c).

## a. How a field's Go type controls reads and writes

- **Write:** `bindArg` (`db/values.go:61-108`) passes basic types through, special-cases
  times and encrypted values, and turns a type with both `MarshalText` and
  `UnmarshalText` into text. Everything else, including any `driver.Valuer`, goes to
  `database/sql` unchanged.
- **Read:** `target` (`db/values.go:171-186`) wraps textual and encrypted types and
  otherwise hands `rows.Scan` the field's address, so `sql.Scanner` applies.
- **Precedence:** a type with `Value` or `Scan` is never treated as textual
  (`db/values.go:147`).
- **There is no framework-specific interface to implement.** `docs/models.md:214`
  documents `driver.Valuer` plus `sql.Scanner` for custom field types.

| Built-in | Mechanism |
| --- | --- |
| `db.JSON[T]` | `Valuer`, `Scanner`, `MarshalJSON`; value in `.V`; NULL into a non-pointer is an error that names the fix (`db/json_column.go:27-80`) |
| `db.Vector` | `Valuer` to text, `Scanner` from string or bytes (`db/vector.go:23-71`) |
| `uuid.UUID`, `netip.Addr` | textual path (`db/values.go:134-152`) |

**Nullable columns** are pointer fields. For a `*T` Scanner, `database/sql` sets nil on
NULL without calling `Scan`.

**Dirty checking uses `reflect.DeepEqual`** (`model/events.go:104`, `:120`). This
constrains our types in two ways:

- `POINT EMPTY` arrives as NaN coordinates [ran], and NaN never equals itself. Empty has
  to be a flag, not NaN.
- A value built in Go and the same value read back must have identical representations,
  or saves issue needless updates.

## b. Driver and wire format

pgx v5.12.0 through `database/sql` (`db/postgres/postgres.go:28`, `:78-79`).

All results below were the same in pgx's default mode and with
`default_query_exec_mode=simple_protocol`, which PgBouncer users often need. [ran]

| Case | Result |
| --- | --- |
| Reading `geometry` or `geography` | `Scan` gets a **`string`** of hex EWKB |
| Binding a hex EWKB `string` | Works, with or without a cast |
| Binding raw EWKB `[]byte` | **Fails**: `parse error - invalid geometry` |
| Binding raw `[]byte` as `?::bytea::geometry` | Works, but model inserts cannot add a cast |

So `Value()` must return a hex string. `Scan` should still accept hex and raw bytes for
other drivers.

## c. Raw SQL with bound parameters

| Clause | `db.Query` | `model.Builder[T]` |
| --- | --- | --- |
| WHERE | `WhereRaw(sql, args...)` `db/query.go:1118` | `model/query.go:348` |
| ORDER BY | `OrderByRaw` `db/query.go:1403` | `model/query.go:458` |
| HAVING | `HavingRaw` `db/query.go:1138` | `model/query.go:393` |
| SELECT | `SelectRaw` `db/query.go:251` | **none** |

- Placeholders are `?`, and `??` is a literal question mark.
- `db.Raw(sql, args...)` returns a `db.Expr`. Passed as an argument, it expands in place
  with its own arguments (`db/expand.go:159-201`), so expressions nest without string
  concatenation.
- `db.Postgres.Quote("places.location")` quotes identifiers (`db/dialect.go:55`). Raw
  fragments skip the builder's column checks, so we must quote names ourselves.
- `Scope` parenthesizes the conditions added inside it and keeps ordering and limits
  (`db/query.go:603`, `model/query.go:539`). [ran]
- `ToSQL` returns numbered `$1` SQL that cannot be nested. `db.TableSub`
  (`db/query.go:301`) can wrap a query, and both `ST_AsMVT` and a FeatureCollection
  worked through it. [ran]
- `CursorPaginate` rejects raw ordering (`db/paginate.go:98-100`), so KNN results cannot
  be cursor-paginated.

**Computed columns.** `Builder.Select(cols...)` returns a `*db.Query`, which has
`SelectRaw` and a generic `Get[Row]`. Embedding the model in the row type works, and it
serializes flat. [ran] The cost is that `With(...)` eager loads do not carry over.

**Scope inference.** Three shapes were compiled:

| Shape | Infers `T`? |
| --- | --- |
| `Scope(DWithin("location", p, 500))`, a generic function | No: `cannot infer T` |
| `Scope(DWithin("location", p, 500).Where)`, a generic method (Go 1.27) | Yes |
| `Where(query, DWithin(...))`, a constrained helper | Yes |

The second also works unchanged on both `model.Builder` and `db.Query`. [ran]

## d. Schema extension points

- **Third-party column types: not supported.** `Column.kind` is an unexported enum
  resolved in a closed switch (`db/schema_blueprint.go:698-700`,
  `db/schema_grammar.go:736-748`). There is no raw column method.
- `Blueprint.Geometry` emits bare `geometry`, with no subtype or SRID.
  `Blueprint.Geography` emits `geography(geometry, 4326)`.
- `Blueprint.SpatialIndex` emits GiST (`db/schema_grammar.go:322-323`). `.Online()`
  builds concurrently and needs `NoTransaction` on the migration.
- **Extensions:** only pgvector has a helper, `EnsureVectorExtension`
  (`db/schema.go:186-196`). It is a plain `create extension if not exists`, which we can
  mirror.

**Workaround:** create the table with the native methods, then narrow the type with
`ALTER TABLE ... ALTER COLUMN ... TYPE geometry(Point,4326)` in the same migration. This
ran in one transaction on an empty table and kept its GiST, SP-GiST and BRIN indexes.
[ran] On a table with rows, PostgreSQL has to check them under an exclusive lock, and may
rewrite the table.

## e. Package registration

There is an official convention (`docs/packages.md`): a type with
`Register(*laravel.Registrar) error` (`package.go:40`), listed in `Options.Packages`.
It can add config, services, routes, commands and migrations (`package.go:217`).

Registration is optional: the docs say general-purpose modules work with a plain
`go get`. This package needs no config, services or routes, so v0.1 should have nothing
to register.

## f. JSON and Inertia

Responses, Inertia props and pagination all use `encoding/json/v2` with a marshaler that
only handles tracked models (`web/response.go:81`, `inertia/page.go:166`,
`pagination/pagination.go:534`, `internal/modelstate/json.go:17`). A field's
`MarshalJSON` is honoured, so GeoJSON output works, including when the model is embedded
in a row struct. [ran]

## PostGIS behaviour that shapes the API

**Index use** (60,000 rows, GiST on both columns) [ran]

| Column | Expression | Index used |
| --- | --- | --- |
| geometry | `ST_DWithin(col, ?::geometry, d)` | Yes |
| geometry | `ST_DWithin(col, ?::geography, d)` | **No**: the column is silently cast |
| geography | `ST_DWithin(col, ?::geography, d)` | Yes |
| geography | `ST_DWithin(col, ?::geometry, d)` | Yes |
| geography | `ST_Distance(col, ?) < d` | **No** |
| either | `ORDER BY col <-> ? LIMIT n` | Yes |
| geometry | `col::geometry && ST_MakeEnvelope(...)` | Yes |
| geography | `col::geometry && ST_MakeEnvelope(...)` | Only with an expression index on `(col::geometry)` |
| geometry | `ST_Disjoint(col, ?)` | Never |

**A bounding box against geography gives wrong answers.** For the box (-170, 40) to
(170, 60), the geometry test matched 5,560 of 50,000 points. The geography `&&` test
matched **391**, on both 3.4 and 3.5, because geography edges are great circles rather
than lines of latitude. The bbox filter must compare as geometry. [ran]

**SRIDs** [ran]

- Inserting SRID 0 into a `geometry(Point,4326)` column **succeeds silently**.
- Inserting SRID 3857 there fails, as does a LineString into a Point column.
- `ST_Intersects` across SRIDs fails, including SRID 0 against 4326.

**Geography support.** Of our functions, only `ST_Intersects`, `ST_Covers`,
`ST_CoveredBy`, `ST_DWithin`, `ST_Distance`, `ST_Length`, `ST_Area`, `ST_Perimeter`,
`ST_Buffer` and `ST_Centroid` accept geography. The rest, including `ST_Contains` and
`ST_Within`, are geometry-only. Same on 3.4 and 3.5. [ran]

**Version difference.** `ST_AsGeoJSON(record, ...)` has an `id_column` argument in 3.5
but not in 3.4. Building features with `json_build_object` works on both. [ran]

## Existing packages

I found no spatial or PostGIS package for Laravel Go on GitHub or in a web search. The
only code matches for `go.laravel.com` with PostGIS were the framework itself and one
application. GitHub's code index lags, so this is good evidence, not proof.

Related Go packages, probed with EWKB in the formats PostGIS produces [ran]:

| Package | Finding |
| --- | --- |
| `paulmach/orb` v0.15.0 (MIT) | **Drops Z and M without an error.** Empty points become NaN. `Scan` rejects the `string` this driver returns |
| `twpayne/go-geom` v1.7.0 (BSD-2) | Handles Z/M and SRID correctly. A **13-byte input made it allocate 4 GB** at default settings. `Scan` rejects `string` |
| `cridenour/go-postgis` v1.0.1 | Scanning a LineString into a point **returned garbage and no error** |
| `restayway/gogis` | Tied to GORM; not probed |

The PHP package closest in spirit is `clickbar/laravel-magellan`.

This package differs by targeting Laravel Go's builders and migrations, keeping geometry
and geography distinct in the type system, and refusing the silent failures above.

## Not verified

- Behaviour on PostGIS 3.6, or on frameworks newer than v0.4.0. The default branch
  already changes `db/values.go` and `db/vector.go`, though not the geometry columns.
- Replicas, and `CREATE EXTENSION` as a role without permission.
- `postgis/postgis:17-3.5` has no arm64 image, so local tests on Apple Silicon need
  another image, such as `imresamu/postgis`. CI on amd64 is unaffected.
