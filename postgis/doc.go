// Package postgis adds PostGIS to Laravel Go: typed geometry and geography
// fields for models, migrations, and spatial queries.
//
//	type Place struct {
//		model.Model
//
//		ID       int64                            `json:"id"`
//		Name     string                           `json:"name"`
//		Location postgis.Geography[postgis.Point] `json:"location"`
//	}
//
//	home := postgis.NewGeography(postgis.NewPoint(13.405, 52.52))
//
//	places, err := model.Query[Place]().
//		Scope(postgis.DWithin("location", home, 500).Where).
//		Scope(postgis.Nearest("location", home, 10).OrderBy).
//		Get(ctx)
//
// A geometry type such as [Point] or [Polygon] is a field for a geometry
// column, and [Geography] wraps one for a geography column. Declare the field as
// a pointer when the column is nullable. Fields read and write their column,
// and encode as GeoJSON.
//
// Predicates such as [DWithin], orders such as [Nearest], and expressions such
// as [Distance] work with both [go.laravel.com/model.Query] and
// [go.laravel.com/db.Table]. Their Where, OrderBy, and Select methods are
// scopes.
//
// It runs on PostgreSQL only, and needs PostGIS 3.4 or later.
package postgis
