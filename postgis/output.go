package postgis

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"math"
	"slices"

	"go.laravel.com/db"
)

// TileContentType is the Content-Type of a vector tile.
const TileContentType = "application/vnd.mapbox-vector-tile"

// geometryName is the name of the geometry among a tile's columns. It's one
// that no property has.
const geometryName = "laravel_postgis_geometry"

// TileLayer renders a query's rows as a layer of a Mapbox Vector Tile:
//
//	var places = postgis.TileLayer{
//		Name:       "places",
//		Geometry:   "location",
//		ID:         "id",
//		Properties: []string{"name"},
//	}
//
//	tile, err := places.Render(ctx, db.Table("places"), z, x, y)
//
// Joining the bytes of several layers for the same tile makes a tile with all
// of them.
type TileLayer struct {
	// Name is the layer's name, which a map's style refers to.
	Name string
	// Geometry is the column that holds the geometry or geography.
	Geometry string
	// ID is an integer column for each feature's ID, or "" for none.
	ID string
	// Properties are the columns that each feature has as properties. Anyone
	// who can load the tile can read them, so no others are sent.
	Properties []string
	// SRID is the SRID of the column. Zero is [WGS84]. A column in another than
	// WGS84 or [WebMercator] needs a spatial index on
	// ST_Transform(column, 4326) for the tile to use one.
	SRID int
	// Extent is the width of the tile's grid. Zero is 4096.
	Extent int
	// Buffer is how far past the tile's edge features are kept, in units of
	// the grid, so that their symbols aren't cut off. Zero is 64, and a
	// negative number is none.
	Buffer int
	// MaxFeatures is the most features that a tile holds. Zero is 10,000, and a
	// negative number is no maximum.
	//
	// It leaves out the rest without an error, which are the last ones in the
	// query's order. Without an order, PostgreSQL chooses, and usually leaves
	// parts of a crowded tile empty.
	MaxFeatures int
}

// maxFeatures is the most features in a tile unless a layer says otherwise.
// PostgreSQL holds a tile in memory while it builds it, so a zoomed-out tile of
// a large table could otherwise use all that the server has.
const maxFeatures = 10_000

// maxZoom is the deepest zoom whose tile numbers fit PostgreSQL's integers.
const maxZoom = 30

// Render returns the tile at z, x, y with the rows of q that are in it. It's
// empty when there are none, which a handler answers with 204 No Content. A
// tile that doesn't exist is an [*InputError].
//
// Render filters q by the tile, using the column's spatial index, or the one
// from [CreateBoundsIndex] for a geography. A limit on q applies before that,
// so limit a tile with MaxFeatures instead, and order q by what matters most
// for a tile that has more. An order reads every row in the tile, which takes
// seconds for a zoomed-out tile of millions:
//
//	tile, err := cities.Render(ctx, db.Table("cities").OrderByDesc("population"), z, x, y)
//
// To render a model query, pass it through [Select].
func (l TileLayer) Render(ctx context.Context, q *db.Query, z, x, y int) ([]byte, error) {
	if z < 0 || z > maxZoom || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		return nil, inputError("there is no tile %d/%d/%d", z, x, y)
	}
	srid, extent, buffer := l.SRID, l.Extent, l.Buffer
	if srid == 0 {
		srid = WGS84
	}
	if extent <= 0 {
		extent = 4096
	}
	if buffer == 0 {
		buffer = 64
	}
	buffer = max(buffer, 0)

	geometry := identifier(l.Geometry)
	tile := raw("ST_TileEnvelope(?::int, ?::int, ?::int)", z, x, y)
	margin := raw("ST_TileEnvelope(?::int, ?::int, ?::int, margin => ?::float8)", z, x, y, float64(buffer)/float64(extent))

	projected, filtered, visible := raw("?::geometry", geometry), raw("?::geometry", geometry), margin
	if srid != WebMercator {
		if srid != WGS84 {
			filtered = raw("ST_Transform(?::geometry, 4326)", geometry)
		}
		// Web Mercator ends before the poles, where PostgreSQL fails to convert
		// a shape, so leave out what's past the edge of the map.
		projected = raw("ST_Transform(case when ST_YMin(?) < -85.06 or ST_YMax(?) > 85.06 "+
			"then ST_ClipByBox2D(?, ST_MakeEnvelope(-180, -85.06, 180, 85.06, 4326)) else ? end, 3857)", filtered, filtered, filtered, filtered)
		visible = tileBounds(z, x, y, float64(buffer)/float64(extent))
	}

	features := db.TableSub(q, "laravel_postgis_source").
		Select(properties(l.ID, l.Properties)...).
		SelectRaw("ST_AsMVTGeom(?, ?, ?::int, ?::int, true) as ?", projected, tile, extent, buffer, alias(geometryName)).
		WhereRaw("? && ?", filtered, visible)
	if limit := cmp.Or(l.MaxFeatures, maxFeatures); limit > 0 {
		features = features.Limit(limit)
	}

	layer := db.TableSub(features, "laravel_postgis_tile")
	if l.ID == "" {
		layer = layer.SelectRaw("ST_AsMVT(laravel_postgis_tile, ?::text, ?::int, ?::text)", l.Name, extent, geometryName)
	} else {
		layer = layer.SelectRaw("ST_AsMVT(laravel_postgis_tile, ?::text, ?::int, ?::text, ?::text)", l.Name, extent, geometryName, l.ID)
	}

	return first[[]byte](ctx, layer)
}

// tileBounds returns the longitudes and latitudes of a tile with a margin, which
// is a fraction of its size. It stops at the edge of the map: PostGIS 3.4 lets
// ST_TileEnvelope go past it, which ST_Transform turns into the other side of
// the world.
func tileBounds(z, x, y int, margin float64) db.Expr {
	tiles := float64(int(1) << z)
	longitude := func(x float64) float64 { return min(max(x/tiles, 0), 1)*360 - 180 }
	latitude := func(y float64) float64 {
		return math.Atan(math.Sinh(math.Pi*(1-2*min(max(y/tiles, 0), 1)))) * 180 / math.Pi
	}
	// Rounding mustn't lose a shape on the edge.
	margin += 1e-6

	return raw("ST_MakeEnvelope(?::float8, ?::float8, ?::float8, ?::float8, 4326)",
		longitude(float64(x)-margin), latitude(float64(y)+1+margin), longitude(float64(x)+1+margin), latitude(float64(y)-margin))
}

// properties returns the columns of a feature, each once.
func properties(id string, names []string) []string {
	var columns []string
	if id != "" {
		columns = append(columns, id)
	}
	for _, name := range names {
		if !slices.Contains(columns, name) {
			columns = append(columns, name)
		}
	}

	return columns
}

// first returns the one row of an aggregate.
func first[T any](ctx context.Context, q *db.Query) (T, error) {
	var zero T
	rows, err := q.Get[T](ctx)
	if err != nil || len(rows) == 0 {
		return zero, err
	}

	return rows[0], nil
}

// FeatureCollection renders a query's rows as a GeoJSON FeatureCollection:
//
//	places, err := postgis.FeatureCollection{
//		Geometry:   "location",
//		ID:         "id",
//		Properties: []string{"name"},
//	}.Render(ctx, db.Table("places").
//		Scope(postgis.InBounds("location", bounds).Where).
//		Limit(1000))
//	if err != nil {
//		return web.Fail(err)
//	}
//
//	return web.JSON(places)
type FeatureCollection struct {
	// Geometry is the column that holds the geometry or geography. It's
	// converted to [WGS84] when its SRID is another.
	Geometry string
	// ID is the column for each feature's ID, or "" for none.
	ID string
	// Properties are the columns that each feature has as properties. No
	// others are sent.
	Properties []string
	// Precision is how many decimal places coordinates have. Zero is 6, which
	// is about 10 centimetres.
	Precision int
}

// Render returns the collection as JSON, with a feature for each row of q in
// q's order. PostgreSQL builds it in memory, so give q a limit. To render a
// model query, pass it through [Select].
func (f FeatureCollection) Render(ctx context.Context, q *db.Query) (jsontext.Value, error) {
	precision := f.Precision
	if precision <= 0 {
		precision = 6
	}
	name := func(column string) db.Expr { return raw("laravel_postgis_source.?", alias(column)) }

	id := raw("")
	if f.ID != "" {
		id = raw("'id', ?, ", name(f.ID))
	}
	// A select list keeps the properties in order and in their own types.
	fields := raw("'{}'::json")
	if len(f.Properties) > 0 {
		list := raw("?", name(f.Properties[0]))
		for _, property := range f.Properties[1:] {
			list = raw("?, ?", list, name(property))
		}
		fields = raw("(select to_json(laravel_postgis_properties) from (select ?) as laravel_postgis_properties)", list)
	}

	rows := db.TableSub(q, "laravel_postgis_source").SelectRaw(
		"json_build_object('type', 'FeatureCollection', 'features', coalesce(json_agg(json_build_object("+
			"'type', 'Feature', ?'geometry', ST_AsGeoJSON(ST_Transform(?::geometry, ?::int), ?::int, 0)::json, 'properties', ?"+
			")), '[]'::json))::text",
		id, name(f.Geometry), WGS84, precision, fields)
	data, err := first[string](ctx, rows)

	return jsontext.Value(data), err
}
