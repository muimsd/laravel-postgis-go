package postgis_test

import (
	"strings"
	"testing"

	"go.laravel.com/web"

	postgis "github.com/muimsd/laravel-postgis-go"
)

func TestBoundsReadAndWriteText(t *testing.T) {
	b, err := postgis.ParseBounds("13.1, 52.3,13.8,52.7")
	if err != nil || b != (postgis.Bounds{West: 13.1, South: 52.3, East: 13.8, North: 52.7}) {
		t.Errorf("the bounds are %+v (%v)", b, err)
	}
	if text, err := b.MarshalText(); err != nil || string(text) != "13.1,52.3,13.8,52.7" {
		t.Errorf("the bounds are written as %s (%v)", text, err)
	}
	for _, text := range []string{"", "1,2,3", "1,2,3,4,5", "a,b,c,d", "NaN,0,1,1", "0,0,Inf,1", "0,5,1,1", "0,0,0,0"} {
		if _, err := postgis.ParseBounds(text); err == nil || web.StatusOf(err) != 400 {
			t.Errorf("ParseBounds(%q) gives %v, want a 400 error", text, err)
		}
	}
}

func TestFuncTakesOnlyPlainNames(t *testing.T) {
	postgis.Func("public.ST_IsValid")
	defer func() {
		if message, _ := recover().(string); !strings.Contains(message, "isn't the name of a function") {
			t.Errorf("Func panicked with %q", message)
		}
	}()
	postgis.Func("ST_IsValid(x); drop table places; --")
}

func TestInputReadsGeoJSON(t *testing.T) {
	in := postgis.Input[postgis.Point]{Type: "Point", Coordinates: []any{13.405, 52.52}}
	if p, err := in.Geometry(); err != nil || p != postgis.NewPoint(13.405, 52.52) {
		t.Errorf("the input is %v (%v)", p, err)
	}
	in.Type = "LineString"
	if _, err := in.Geometry(); err == nil || web.StatusOf(err) != 400 {
		t.Errorf("another type gives %v, want a 400 error", err)
	}
}
