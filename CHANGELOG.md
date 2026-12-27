# Changelog

All notable changes to this package are in this file. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [semantic versioning](https://semver.org). Before 1.0, a minor version may break the API.

## [Unreleased]

## [0.5.0] - 2026-12-27

### Added

- `Valid`, a rule for a form's field that refuses a broken shape, such as an area whose outline crosses itself. Its message says what's wrong and where.
- `IsValid`, a filter for the same. `postgis.Not(postgis.IsValid("area"))` finds the broken shapes that a table already has.

### Changed

- The package needs Laravel Go v0.7.0, so upgrading it upgrades the framework too, past v0.6.0. Laravel's [upgrade guide](https://github.com/laravel/go-framework/blob/v0.7.0/docs/upgrade.md) lists what to change in an application for each version. Check your table names first: a few models, such as `Feedback` and `Medium`, now read from a different table unless they name their own.

## [0.4.0] - 2026-12-25

### Changed

- The package needs Laravel Go v0.5.0, so upgrading it upgrades the framework too. Its [upgrade guide](https://github.com/laravel/go-framework/blob/v0.5.0/docs/upgrade.md#v0-5-0) lists what to change in an application. Laravel now runs a query again after a lost connection, so outside a transaction an insert can happen twice.

## [0.3.0] - 2026-12-24

### Added

- `TileLayer.MaxFeatures`, the most features that a tile holds. A crowded tile keeps the first in the query's order.
- A guide to large tables in the README.

### Changed

- **Tiles hold 10,000 features at most** unless `MaxFeatures` says otherwise, and leave out the rest. Before, a tile had no maximum, and a zoomed-out tile of a large table could use all of the database server's memory. Set `MaxFeatures` to -1 to keep that.
- The example application doesn't sort the places in view, which was slow for a large table.

## [0.2.0] - 2026-12-24

### Changed

- **Breaking:** the package moved to a folder of its own. Import `github.com/muimsd/laravel-postgis-go/postgis` in place of `github.com/muimsd/laravel-postgis-go`. Nothing else in the API changed.

## [0.1.0] - 2026-12-23

The first version, for Laravel Go v0.4.0.

### Added

- `Point`, `LineString`, `Polygon`, `MultiPoint`, `MultiLineString`, `MultiPolygon`, `GeometryCollection` and `AnyGeometry` for geometry columns, and `Geography` for geography columns.
- Reading and writing EWKB, WKT, EWKT and GeoJSON, with SRID, Z and M.
- Filters, distance order, and computed values for `model.Query` and `db.Table`, and `Func` for other SQL functions.
- `Bounds` and `InBounds` for the visible part of a map.
- `FeatureCollection` and `TileLayer` to render rows as GeoJSON and vector tiles.
- `Input` for GeoJSON in a request's form.
- `EnsureExtension`, `SetColumnTypes` and `CreateBoundsIndex` for migrations.
- An example application with a MapLibre map.

[Unreleased]: https://github.com/muimsd/laravel-postgis-go/compare/v0.5.0...main
[0.5.0]: https://github.com/muimsd/laravel-postgis-go/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/muimsd/laravel-postgis-go/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/muimsd/laravel-postgis-go/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/muimsd/laravel-postgis-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/muimsd/laravel-postgis-go/releases/tag/v0.1.0
