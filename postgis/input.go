package postgis

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// Input is a GeoJSON geometry in a request's form, which is checked with the
// form's other rules:
//
//	type StorePlace struct {
//		Name     string                       `json:"name"`
//		Location postgis.Input[postgis.Point] `json:"location"`
//	}
//
//	form, err := r.Validate[StorePlace]()
//	if err != nil {
//		return web.Fail(err)
//	}
//	location, err := form.Location.Geometry()
//	if err != nil {
//		return web.Fail(err)
//	}
//
// A request without the field fails validation, and so does an empty geometry,
// another type, or a position with a height, which a column doesn't take unless
// it's made for one. To accept heights, decode the body with r.JSON instead.
// Declare the field as a pointer when it's optional.
//
// It takes an area whose outline crosses itself, which PostGIS can't measure
// reliably. Add the rule [Valid] to refuse one.
//
// Every number and position counts toward SERVER_MAX_INPUT_VARS, which is 1000
// unless the application sets it, so an area of more than about 330 positions
// needs a higher limit, or a handler that reads the body with r.JSON.
//
// Laravel fills a form's fields itself rather than through UnmarshalJSON, so a
// geometry type such as [Point] can't be a form field for GeoJSON. There, it
// reads only text, as WKT. In a query string, add rule.Required to one, because
// Laravel ignores an optional value that it can't read, which leaves the point
// 0, 0.
type Input[T Geometry] struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates,omitzero"`
	Geometries  any    `json:"geometries,omitzero"`
	CRS         any    `json:"crs,omitzero"`
}

// Rules checks that the input is a geometry of type T.
func (i *Input[T]) Rules() validation.Rules {
	return validation.For(i, rule.Field(&i.Type, inputRule{func() error {
		_, err := i.Geometry()

		return err
	}, typeName[T]()}))
}

// Geometry returns the geometry, which is in [WGS84]. An error is an
// [*InputError], and there is none after validation.
func (i Input[T]) Geometry() (T, error) {
	var zero T
	data, err := json.Marshal(i)
	if err != nil {
		return zero, inputError("the input isn't a GeoJSON geometry")
	}
	var g T
	if err := json.Unmarshal(data, &g); err != nil {
		// The cause names the problem without the decoder's own prefix.
		if inner, ok := errors.AsType[*json.SemanticError](err); ok && inner.Err != nil {
			err = inner.Err
		}
		return zero, inputError("%s", strings.TrimPrefix(err.Error(), "postgis: "))
	}
	if g.Layout().HasZ() {
		return zero, errHeight
	}
	if g.IsEmpty() {
		return zero, inputError("the geometry has no coordinates")
	}
	if err := checkLatitudes(g); err != nil {
		return zero, inputError("%s", strings.TrimPrefix(err.Error(), "postgis: "))
	}

	return g, nil
}

func (i Input[T]) geometry() (Geometry, error) { return i.Geometry() }

// errHeight is the error for input with heights.
var errHeight = inputError("the geometry has heights, which aren't accepted here")

// typeName returns the name of T for a person, such as Point.
func typeName[T Geometry]() string {
	if name := reflect.TypeFor[T]().Name(); name != "AnyGeometry" {
		return name
	}

	return "geometry"
}

// inputRule checks a whole [Input], also when its type is missing.
type inputRule struct {
	check func() error
	name  string
}

func (inputRule) Implicit() bool { return true }

func (r inputRule) Validate(context.Context, validation.Field) error {
	err := r.check()
	if err == nil {
		return nil
	}
	message := "The :attribute field must be a GeoJSON :geometry."
	if errors.Is(err, errHeight) {
		message = "The :attribute field must be a GeoJSON :geometry without heights."
	}

	return &validation.Failure{Message: message, Replace: map[string]string{"geometry": r.name}}
}
