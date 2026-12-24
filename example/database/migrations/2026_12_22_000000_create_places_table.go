package migrations

import (
	"context"

	"go.laravel.com/schema"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

func createPlacesTable(ctx context.Context) error {
	if err := postgis.EnsureExtension(ctx); err != nil {
		return err
	}

	err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Geography("location").SpatialIndex()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = postgis.SetColumnTypes(ctx, "places",
		postgis.GeographyColumn("location", postgis.TypePoint),
	)
	if err != nil {
		return err
	}

	// The bounding box and tile endpoints read the geography as a geometry,
	// which needs an index of its own.
	return postgis.CreateBoundsIndex(ctx, "places", "location")
}
