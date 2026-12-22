package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

func Web(route *routing.Router, _ *config.Config) {
	route.View("/", "map", nil)
}
