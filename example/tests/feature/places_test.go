package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/seeders"
	"app/tests"
)

func seeded(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.New(t)
	if err := seeders.All[0].Run(client.Context()); err != nil {
		t.Fatal(err)
	}

	return client
}

func TestTheMapPageLoads(t *testing.T) {
	tests.New(t).Get("/").AssertOK().AssertSee("maplibre-gl")
}

func TestPlacesInABoxAreGeoJSON(t *testing.T) {
	client := seeded(t)

	client.GetJSON("/api/places?bbox=5,45,15,54").AssertOK().
		AssertJSONPath("type", "FeatureCollection").
		AssertJSONCount("features", 2).
		AssertJSONPath("features.0.properties.name", "Berlin").
		AssertJSONPath("features.1.properties.name", "Prague")

	// Across the 180th meridian.
	client.GetJSON("/api/places?bbox=170,-40,-150,30").AssertOK().AssertJSONCount("features", 3)
	client.GetJSON("/api/places?bbox=here").AssertBadRequest()
	client.GetJSON("/api/places").AssertBadRequest()
}

func TestNearestPlacesHaveTheirDistance(t *testing.T) {
	client := seeded(t)

	client.GetJSON("/api/places/nearest?at="+url.QueryEscape("POINT(13.405 52.52)")).AssertOK().
		AssertJSONCount("", 5).
		AssertJSONPath("0.name", "Berlin").
		AssertJSONPath("0.distance", 0).
		AssertJSONPath("1.name", "Prague").
		AssertJSONPathWhere("1.distance", func(metres float64) bool { return metres > 275_000 && metres < 285_000 })
	for _, at := range []string{"here", "POINT(52.52 113.4)", "SRID=3857;POINT(1 2)", "POINT EMPTY"} {
		client.GetJSON("/api/places/nearest?at=" + url.QueryEscape(at)).AssertBadRequest()
	}
}

func TestTilesHoldThePlaces(t *testing.T) {
	client := seeded(t)

	tile := client.Get("/api/tiles/4/8/5").AssertOK().AssertHeader("Content-Type", "application/vnd.mapbox-vector-tile")
	if !strings.Contains(tile.Body, "Berlin") || strings.Contains(tile.Body, "Sydney") {
		t.Errorf("the tile is %q", tile.Body)
	}
	client.Get("/api/tiles/4/0/15").AssertStatus(http.StatusNoContent)
	client.Get("/api/tiles/1/9/9").AssertBadRequest()
	client.Get("/api/tiles/a/b/c").AssertNotFound()
}

func TestStoringAPlace(t *testing.T) {
	client := tests.New(t)

	client.PostJSON("/api/places", map[string]any{
		"name":     "Kyiv",
		"location": map[string]any{"type": "Point", "coordinates": []float64{30.5234, 50.4501}},
	}).AssertCreated().AssertJSONPath("location.coordinates", []float64{30.5234, 50.4501})

	for _, location := range []map[string]any{
		{"type": "LineString", "coordinates": [][]float64{{1, 2}, {3, 4}}},
		{"type": "Point", "coordinates": []float64{86.925, 27.988, 8849}},
	} {
		client.PostJSON("/api/places", map[string]any{"name": "Nowhere", "location": location}).
			AssertStatus(http.StatusUnprocessableEntity)
	}
}
