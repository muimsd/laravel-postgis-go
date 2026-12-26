package postgis_test

import (
	"strings"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

// These have nothing to ask the database, which the context has none of.
func TestValidSkipsWhatHasNoShape(t *testing.T) {
	var form struct {
		Input     postgis.Input[postgis.Polygon]      `json:"input"`
		Empty     postgis.Polygon                     `json:"empty"`
		Any       postgis.AnyGeometry                 `json:"any"`
		Geography postgis.Geography[postgis.Polygon]  `json:"geography"`
		Nil       postgis.Geography[*postgis.Polygon] `json:"nil"`
		Missing   *postgis.Polygon                    `json:"missing"`
	}
	errs, err := validation.Validate(t.Context(), &form,
		rule.Field(&form.Input, postgis.Valid),
		rule.Field(&form.Empty, postgis.Valid),
		rule.Field(&form.Any, postgis.Valid),
		rule.Field(&form.Geography, postgis.Valid),
		rule.Field(&form.Nil, postgis.Valid),
		rule.Field(&form.Missing, postgis.Valid),
	)
	if err != nil || len(errs) != 1 || errs[0].Field != "input.type" {
		t.Errorf("the errors are %v (%v), want only the input's own", errs, err)
	}
}

func TestValidPanicsForOtherFields(t *testing.T) {
	defer func() {
		if message, _ := recover().(string); !strings.Contains(message, "name is a string") {
			t.Errorf("the rule on a string panics with %q", message)
		}
	}()
	form := struct {
		Name string `json:"name"`
	}{"x"}
	_, _ = validation.Validate(t.Context(), &form, rule.Field(&form.Name, postgis.Valid))
}
