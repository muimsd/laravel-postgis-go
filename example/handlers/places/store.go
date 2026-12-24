package places

import (
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

type storeRequest struct {
	Name     string                       `json:"name"`
	Location postgis.Input[postgis.Point] `json:"location"`
}

func (s *storeRequest) Rules() validation.Rules {
	return validation.For(s, rule.Field(&s.Name, rule.Required, rule.Max(255)))
}

// Store answers POST /api/places, whose location is a GeoJSON Point.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[storeRequest]()
	if err != nil {
		return web.Fail(err)
	}
	location, err := form.Location.Geometry()
	if err != nil {
		return web.Fail(err)
	}

	place := models.Place{Name: form.Name, Location: postgis.NewGeography(location)}
	if err := model.Create(r, &place); err != nil {
		return web.Fail(err)
	}

	return web.Created(place)
}
