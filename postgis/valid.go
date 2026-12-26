package postgis

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/validation"
)

// IsValid matches shapes that PostGIS can measure and compare reliably. An area
// whose outline crosses itself isn't one, and neither is one with a hole
// outside it. Points are always valid, and so is a line that crosses itself.
//
// Use it with [Not] to find the broken shapes in a table:
//
//	broken, err := model.Query[models.Zone]().Scope(postgis.Not(postgis.IsValid("area")).Where).Get(ctx)
//
// Neither matches a NULL column. It checks a geography as a geometry, on a flat
// map. It can't use a spatial index, so it reads every row that the rest of the
// query leaves. To refuse a broken shape before it's stored, use [Valid].
func IsValid[O Operand](o O) Predicate {
	of := operandOf(o)

	return Predicate{render: func(c *columns) db.Expr { return raw("ST_IsValid(?::geometry)", of(c).sql) }}
}

// Valid is a rule for a form that refuses a shape that [IsValid] doesn't match,
// such as an area whose outline crosses itself:
//
//	type StoreZone struct {
//		Name string                         `json:"name"`
//		Area postgis.Input[postgis.Polygon] `json:"area"`
//	}
//
//	func (f *StoreZone) Rules() validation.Rules {
//		return validation.For(f,
//			rule.Field(&f.Name, rule.Required),
//			rule.Field(&f.Area, postgis.Valid),
//		)
//	}
//
// The message says what's wrong and where, as in "The area field must be a
// valid shape: self-intersection at 0.5 0.5." Write another with rule.Message,
// where :reason is that last part:
//
//	rule.Message(postgis.Valid, "The outline crosses itself. Move its corners.")
//
// It takes an [Input], a geometry, or a [Geography], and panics for any other
// field. It leaves an Input that isn't a geometry to the Input's own rules, and
// a missing field to rule.Required. It asks the database, with one query for
// each shape, so limit how many a list has.
var Valid validation.Rule = validRule{}

type validRule struct{}

func (validRule) Validate(ctx context.Context, field validation.Field) error {
	if field.ParentFailed() {
		return nil
	}

	g, err := submitted(field)
	if err != nil || g.IsEmpty() {
		// An Input's own rules report what isn't a geometry, and a nil one is a
		// missing field.
		return nil
	}

	problems, err := db.Select[struct {
		Reason string
		X, Y   *float64
	}](ctx, "select lower(left(reason, 1)) || substr(reason, 2) as reason, ST_X(location) as x, ST_Y(location) as y "+
		"from ST_IsValidDetail(?::geometry) where not valid", g)
	if err != nil || len(problems) == 0 {
		return err
	}

	reason := problems[0].Reason
	if x, y := problems[0].X, problems[0].Y; x != nil && y != nil {
		reason += " at " + ordinate(*x) + " " + ordinate(*y)
	}

	return &validation.Failure{Message: "The :attribute field must be a valid shape: :reason.", Replace: map[string]string{"reason": reason}}
}

// submitted returns the geometry in a field.
func submitted(field validation.Field) (Geometry, error) {
	switch v := field.Value.(type) {
	case Geometry:
		return v, nil
	case interface{ geometry() (Geometry, error) }:
		return v.geometry()
	case map[string]any:
		// For a request, an Input's value is the JSON that filled it.
		name, _ := v["type"].(string)
		return Input[AnyGeometry]{Type: name, Coordinates: v["coordinates"], Geometries: v["geometries"], CRS: v["crs"]}.geometry()
	}
	panic(fmt.Sprintf("postgis: Valid checks a postgis.Input, a geometry, or a postgis.Geography, but %s is a %T", field.Path, field.Value))
}

// ordinate returns v for a person, to six decimal places.
func ordinate(v float64) string {
	// Adding 0 makes a negative zero positive.
	return strconv.FormatFloat(math.Round(v*1e6)/1e6+0, 'f', -1, 64)
}
