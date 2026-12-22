# Places

An application that shows `laravel-postgis-go` at work: a map of cities that counts what's in view and lists the cities nearest to where you click.

It follows the layout of a [new Laravel Go application](https://github.com/laravel/go), without the parts a map doesn't need: npm, Inertia, users and queues.

## Run it

You need Go 1.27 and Docker.

```shell
cd example

# Only on an ARM machine, such as a Mac with Apple silicon:
export POSTGIS_IMAGE=imresamu/postgis:17-3.5

docker compose up -d --wait
go run . key:generate      # also creates .env from .env.example
go run . migrate --seed
go run . serve
```

Then open <http://localhost:8000>. The page loads MapLibre from unpkg.com and its base map from demotiles.maplibre.org, so it needs an internet connection.

## Where to look

| | |
| --- | --- |
| [models/place.go](models/place.go) | A model with a geography field |
| [database/migrations](database/migrations/2026_12_22_000000_create_places_table.go) | The extension, the column's type, and its indexes |
| [handlers/places/nearest.go](handlers/places/nearest.go) | `GET /api/places/nearest?at=POINT(13.4 52.5)`: the nearest places with their distance |
| [handlers/places/index.go](handlers/places/index.go) | `GET /api/places?bbox=5,45,15,54`: places in a box, as GeoJSON |
| [handlers/places/tile.go](handlers/places/tile.go) | `GET /api/tiles/{z}/{x}/{y}`: vector tiles |
| [handlers/places/store.go](handlers/places/store.go) | `POST /api/places`: a validated GeoJSON point |
| [resources/views/map.html](resources/views/map.html) | The MapLibre page |

## Test it

The tests roll back what they write, so they can use the same database:

```shell
DATABASE_URL=postgres://postgres:password@127.0.0.1:54329/laravel go test ./...
```

`go.mod` replaces the package with the code in this repository. Leave that line out of an application of your own.
