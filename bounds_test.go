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

func TestGeographiesInARequestAreOnesAQueryTakes(t *testing.T) {
	var g postgis.Geography[postgis.Point]
	for _, text := range []string{"POINT(52.52 113.4)", "SRID=3857;POINT(1 2)", "SRID=0;POINT(1 2)", "POINT EMPTY", "LINESTRING(0 0, 1 1)"} {
		if err := g.UnmarshalText([]byte(text)); err == nil {
			t.Errorf("%s was read as %v", text, g)
		}
	}
	if err := g.UnmarshalJSON([]byte(`{"type":"Point","coordinates":[52.52,113.4]}`)); err == nil {
		t.Errorf("a latitude beyond the pole was read as %v", g)
	}
	if g != (postgis.Geography[postgis.Point]{}) {
		t.Errorf("failed reads left %v", g)
	}
	if err := g.UnmarshalText([]byte("POINT(13.405 52.52)")); err != nil || g.V != postgis.NewPoint(13.405, 52.52) {
		t.Errorf("the point is %v (%v)", g, err)
	}
}

func TestInputReadsGeoJSON(t *testing.T) {
	in := postgis.Input[postgis.Point]{Type: "Point", Coordinates: []any{13.405, 52.52}}
	if p, err := in.Geometry(); err != nil || p != postgis.NewPoint(13.405, 52.52) {
		t.Errorf("the input is %v (%v)", p, err)
	}
	in.Coordinates = []any{86.925, 27.988, 8849}
	if _, err := in.Geometry(); err == nil || web.StatusOf(err) != 400 {
		t.Errorf("a height gives %v, want a 400 error", err)
	}
	in.Type = "LineString"
	if _, err := in.Geometry(); err == nil || web.StatusOf(err) != 400 {
		t.Errorf("another type gives %v, want a 400 error", err)
	}
}
