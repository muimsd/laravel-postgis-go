package places

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

var layer = postgis.TileLayer{
	Name:       "places",
	Geometry:   "location",
	ID:         "id",
	Properties: []string{"name"},
}

// Tile answers GET /api/tiles/{z}/{x}/{y} with a Mapbox Vector Tile.
func Tile(r *web.Request) *web.Response {
	var at [3]int
	for i, name := range []string{"z", "x", "y"} {
		n, err := r.PathInt(name)
		if err != nil {
			return web.Fail(err)
		}
		at[i] = int(n)
	}

	tile, err := layer.Render(r, db.Table("places"), at[0], at[1], at[2])
	if err != nil {
		return web.Fail(err)
	}
	if len(tile) == 0 {
		return web.NoContent()
	}

	return &web.Response{Header: http.Header{"Content-Type": {postgis.TileContentType}}, Body: tile}
}
