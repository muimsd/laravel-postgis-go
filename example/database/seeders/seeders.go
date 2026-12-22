package seeders

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/model"

	"app/models"

	postgis "github.com/muimsd/laravel-postgis-go"
)

var All = []laravel.Seeder{
	{Name: "places", Run: places},
}

func places(ctx context.Context) error {
	cities := []struct {
		name                string
		longitude, latitude float64
	}{
		{"Amsterdam", 4.9041, 52.3676},
		{"Auckland", 174.7633, -36.8485},
		{"Bangkok", 100.5018, 13.7563},
		{"Berlin", 13.4050, 52.5200},
		{"Bogotá", -74.0721, 4.7110},
		{"Brussels", 4.3517, 50.8503},
		{"Buenos Aires", -58.3816, -34.6037},
		{"Cairo", 31.2357, 30.0444},
		{"Cape Town", 18.4241, -33.9249},
		{"Chicago", -87.6298, 41.8781},
		{"Copenhagen", 12.5683, 55.6761},
		{"Delhi", 77.1025, 28.7041},
		{"Dubai", 55.2708, 25.2048},
		{"Honolulu", -157.8583, 21.3069},
		{"Istanbul", 28.9784, 41.0082},
		{"Jakarta", 106.8456, -6.2088},
		{"Karachi", 67.0011, 24.8607},
		{"Lagos", 3.3792, 6.5244},
		{"Lahore", 74.3587, 31.5204},
		{"Lima", -77.0428, -12.0464},
		{"London", -0.1276, 51.5072},
		{"Los Angeles", -118.2437, 34.0522},
		{"Madrid", -3.7038, 40.4168},
		{"Mexico City", -99.1332, 19.4326},
		{"Moscow", 37.6173, 55.7558},
		{"Mumbai", 72.8777, 19.0760},
		{"Nairobi", 36.8219, -1.2921},
		{"New York", -74.0060, 40.7128},
		{"Oslo", 10.7522, 59.9139},
		{"Paris", 2.3522, 48.8566},
		{"Prague", 14.4378, 50.0755},
		{"Reykjavík", -21.9426, 64.1466},
		{"Rome", 12.4964, 41.9028},
		{"Santiago", -70.6693, -33.4489},
		{"São Paulo", -46.6333, -23.5505},
		{"Seoul", 126.9780, 37.5665},
		{"Singapore", 103.8198, 1.3521},
		{"Suva", 178.4419, -18.1416},
		{"Sydney", 151.2093, -33.8688},
		{"Tokyo", 139.6503, 35.6762},
		{"Toronto", -79.3832, 43.6532},
		{"Vienna", 16.3738, 48.2082},
		{"Warsaw", 21.0122, 52.2297},
	}

	rows := make([]models.Place, len(cities))
	for i, city := range cities {
		rows[i] = models.Place{
			Name:     city.name,
			Location: postgis.NewGeography(postgis.NewPoint(city.longitude, city.latitude)),
		}
	}

	return model.CreateMany(ctx, rows)
}
