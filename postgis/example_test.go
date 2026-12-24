package postgis_test

import (
	"fmt"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

type Place struct {
	model.Model

	ID       int64                            `json:"id"`
	Name     string                           `json:"name"`
	Location postgis.Geography[postgis.Point] `json:"location"`
}

type NearbyPlace struct {
	Place
	Distance float64 `json:"distance"`
}

// A handler that lists the places nearest to a point, with their distance in
// metres, for a request such as /places/nearest?at=POINT(13.405 52.52).
func Example_nearest() {
	_ = func(r *web.Request) *web.Response {
		var filters struct {
			At postgis.Geography[postgis.Point] `json:"at"`
		}
		// Without Required, Laravel would ignore a point that it can't read and
		// search from 0, 0.
		if err := r.QueryInto(&filters, rule.Field(&filters.At, rule.Required)); err != nil {
			return web.Fail(err)
		}

		places := model.Query[Place]().Scope(postgis.Nearest("location", filters.At, 10).OrderBy)
		nearby, err := postgis.
			Select(places, postgis.Distance("location", filters.At).As("distance")).
			Get[NearbyPlace](r)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(nearby)
	}
}

// A handler that sends the places in the visible part of a map as GeoJSON, for
// a request such as /places?bbox=13.1,52.3,13.8,52.7.
func ExampleFeatureCollection() {
	_ = func(r *web.Request) *web.Response {
		type viewport struct {
			BBox postgis.Bounds `json:"bbox"`
		}
		filters, err := r.Query[viewport]()
		if err != nil {
			return web.Fail(err)
		}

		places, err := postgis.FeatureCollection{
			Geometry:   "location",
			ID:         "id",
			Properties: []string{"name"},
		}.Render(r, db.Table("places").Scope(postgis.InBounds("location", filters.BBox).Where).Limit(1000))
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(places)
	}
}

// A handler that sends a vector tile, for a route such as
// /tiles/{z}/{x}/{y}.
func ExampleTileLayer() {
	places := postgis.TileLayer{
		Name:       "places",
		Geometry:   "location",
		ID:         "id",
		Properties: []string{"name"},
	}

	_ = func(r *web.Request) *web.Response {
		var at [3]int
		for i, name := range []string{"z", "x", "y"} {
			n, err := r.PathInt(name)
			if err != nil {
				return web.Fail(err)
			}
			at[i] = int(n)
		}

		tile, err := places.Render(r, db.Table("places"), at[0], at[1], at[2])
		if err != nil {
			return web.Fail(err)
		}
		if len(tile) == 0 {
			return web.NoContent()
		}

		return &web.Response{Header: http.Header{"Content-Type": {postgis.TileContentType}}, Body: tile}
	}
}

func ExampleParseWKT() {
	g, err := postgis.ParseWKT("SRID=4326;POINT(13.405 52.52)")
	if err != nil {
		panic(err)
	}
	data, err := postgis.GeoJSON(g)
	if err != nil {
		panic(err)
	}
	fmt.Println(g.Type(), g.SRID())
	fmt.Println(string(data))
	// Output:
	// Point 4326
	// {"type":"Point","coordinates":[13.405,52.52]}
}
