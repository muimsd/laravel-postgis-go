package models

import (
	"time"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

// Place is a point on the globe. Its location is a geography, so distances are
// in metres.
type Place struct {
	ID        int64                            `json:"id"`
	Name      string                           `json:"name"`
	Location  postgis.Geography[postgis.Point] `json:"location"`
	CreatedAt time.Time                        `json:"created_at"`
	UpdatedAt time.Time                        `json:"updated_at"`
}
