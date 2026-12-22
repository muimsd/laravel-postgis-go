package places

import (
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"

	postgis "github.com/muimsd/laravel-postgis-go"
)

type nearbyPlace struct {
	models.Place
	// Distance is in metres.
	Distance float64 `json:"distance"`
}

// Nearest answers GET /api/places/nearest?at=POINT(13.4 52.5) with the five
// places nearest to the point.
func Nearest(r *web.Request) *web.Response {
	var filters struct {
		At postgis.Geography[postgis.Point] `json:"at"`
	}
	if err := r.QueryInto(&filters, rule.Field(&filters.At, rule.Required)); err != nil {
		return web.Fail(err)
	}

	nearest := model.Query[models.Place]().Scope(postgis.Nearest("location", filters.At, 5).OrderBy)
	places, err := postgis.
		Select(nearest, postgis.Distance("location", filters.At).As("distance")).
		Get[nearbyPlace](r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(places)
}
