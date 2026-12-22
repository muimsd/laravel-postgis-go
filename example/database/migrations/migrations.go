package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "2026_12_22_000000_create_places_table", Run: createPlacesTable},
}
