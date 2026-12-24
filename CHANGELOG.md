# Changelog

All notable changes to this package are in this file. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [semantic versioning](https://semver.org). Before 1.0, a minor version may break the API.

## [Unreleased]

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

[Unreleased]: https://github.com/muimsd/laravel-postgis-go/compare/v0.2.0...main
[0.2.0]: https://github.com/muimsd/laravel-postgis-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/muimsd/laravel-postgis-go/releases/tag/v0.1.0
