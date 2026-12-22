package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/places"
)

// API's routes start with /api.
func API(route *routing.Router, _ *config.Config) {
	route.Get("/places", places.Index)
	route.Post("/places", places.Store)
	route.Get("/places/nearest", places.Nearest)
	route.Get("/tiles/{z}/{x}/{y}", places.Tile)
}
