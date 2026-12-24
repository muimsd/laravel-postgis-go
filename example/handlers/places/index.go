package places

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

// Index answers GET /api/places?bbox=west,south,east,north with the places in
// the box as GeoJSON, up to 1000 of them. It doesn't sort them, which would read
// every place in the box to choose which to send.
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
