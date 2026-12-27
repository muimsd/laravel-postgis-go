# Contributing

Bug reports and pull requests are welcome. For a new feature, please open an issue first, so that we can agree on its shape.

A useful bug report has the versions of Laravel Go, PostGIS (`select postgis_full_version()`) and PostgreSQL, and the smallest code that shows the problem.

## Layout

| | |
| --- | --- |
| `postgis/` | The package. It has no dependency beyond the framework |
| `integration/` | Tests in a Laravel application on real PostGIS, in a module of its own so that users don't download testcontainers |
| `example/` | The example application, also a module of its own |
| `postgis/testdata/` | Geometries that PostGIS wrote, and inputs that fuzzing found |
| `docs/` | The design, the research behind it, and a draft issue for Laravel |

## Tests

You need Go 1.27. The unit tests need nothing else:

```shell
go test -race ./...
```

The integration tests start PostGIS in Docker:

```shell
cd integration && go test ./...
```

They run on every supported version of PostGIS at once. The `postgis/postgis` images are for x86, so on an ARM machine choose another:

```shell
POSTGIS_TEST_IMAGES=imresamu/postgis:17-3.5 go test ./...
```

`POSTGIS_TEST_PARAMS=default_query_exec_mode=simple_protocol` runs them in the protocol that connection poolers may need.

Once a week, CI also runs the tests on the newest Laravel Go, and opens an issue if they fail.

If you change how a geometry is read, fuzz it for a while:

```shell
go test -run '^$' -fuzz FuzzParseEWKB -fuzztime 1m ./postgis
```

Commit any input that it adds to `postgis/testdata/fuzz`. To add a geometry to the fixtures, add it to `shapes` in `integration/codec_test.go` and let PostGIS write it, rather than write bytes by hand:

```shell
cd integration && UPDATE_FIXTURES=1 POSTGIS_TEST_IMAGES=postgis/postgis:17-3.5 go test -run Fixtures ./...
```

## Rules

- Bind every value as a parameter. Only names that the package checks or quotes go into SQL.
- A filter uses a spatial index wherever PostGIS can, with a test in `TestQueriesUseTheSpatialIndexes`.
- Never convert an SRID, drop a Z or M, or turn a bad input into another value without saying so. Return an error.
- Check a framework API in its source, for the version in `go.mod`, before you use it.
- A new dependency needs an issue first.

## Pull requests

Branch from `main`, use [conventional commits](https://www.conventionalcommits.org) such as `fix: read an empty polygon`, and add a line to `CHANGELOG.md` under Unreleased. CI must pass:

```shell
gofmt -l .
go vet ./...
golangci-lint run
```
