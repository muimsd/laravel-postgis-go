package places

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"

	postgis "github.com/muimsd/laravel-postgis-go"
)

// Index answers GET /api/places?bbox=west,south,east,north with the places in
// the box as GeoJSON.
func Index(r *web.Request) *web.Response {
	type viewport struct {
		BBox postgis.Bounds `json:"bbox"`
	}
	filters, err := r.Query[viewport]()
	if err != nil {
		return web.Fail(err)
	}

	inView := model.Query[models.Place]().
		Scope(postgis.InBounds("location", filters.BBox).Where).
		OrderBy("name").
		Limit(1000)
	places, err := postgis.FeatureCollection{
		Geometry:   "location",
		ID:         "id",
		Properties: []string{"name"},
	}.Render(r, postgis.Select(inView))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(places)
}
