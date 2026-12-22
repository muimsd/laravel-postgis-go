// Package integration tests the package in a Laravel application against real
// PostGIS servers. It's a module of its own, so that applications don't
// download its dependencies.
package integration

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
)

// defaultImages are the PostGIS versions that the package supports.
// POSTGIS_TEST_IMAGES replaces them, separated by commas, such as with
// imresamu/postgis:17-3.5 on arm64, which postgis/postgis has no image for.
//
// POSTGIS_TEST_PARAMS adds parameters to the connection's URL, such as
// default_query_exec_mode=simple_protocol, which poolers like PgBouncer may
// need.
const defaultImages = "postgis/postgis:16-3.4,postgis/postgis:17-3.5,postgis/postgis:18-3.6"

type server struct {
	image, url string
}

var servers []server

func TestMain(m *testing.M) {
	flag.Parse()
	os.Exit(run(m))
}

func run(m *testing.M) int {
	images := os.Getenv("POSTGIS_TEST_IMAGES")
	if images == "" {
		images = defaultImages
	}
	names := strings.Split(images, ",")
	servers = make([]server, len(names))
	errs := make([]error, len(names))
	containers := make([]testcontainers.Container, len(names))
	defer func() {
		for _, c := range containers {
			if c != nil {
				_ = testcontainers.TerminateContainer(c)
			}
		}
	}()

	var starting sync.WaitGroup
	for i, image := range names {
		starting.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			c, err := testcontainers.Run(ctx, image,
				testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": "password", "POSTGRES_DB": "laravel"}),
				testcontainers.WithExposedPorts("5432/tcp"),
				// The server restarts once, after its first setup.
				testcontainers.WithWaitStrategyAndDeadline(3*time.Minute, wait.ForLog("database system is ready to accept connections").WithOccurrence(2)),
			)
			if c != nil {
				containers[i] = c
			}
			if err != nil {
				errs[i] = err
				return
			}
			address, err := c.PortEndpoint(ctx, "5432/tcp", "")
			servers[i], errs[i] = server{image, "postgres://postgres:password@" + address + "/laravel?sslmode=disable&" + os.Getenv("POSTGIS_TEST_PARAMS")}, err
		})
	}
	starting.Wait()
	for i, err := range errs {
		if err != nil {
			fmt.Fprintf(os.Stderr, "starting %s: %v\n", names[i], err)
			return 1
		}
	}

	return m.Run()
}

// eachServer runs test against every PostGIS at once.
func eachServer(t *testing.T, test func(t *testing.T, url string)) {
	t.Helper()
	t.Parallel()
	for _, s := range servers {
		t.Run(s.image[strings.LastIndex(s.image, "/")+1:], func(t *testing.T) {
			t.Parallel()
			test(t, s.url)
		})
	}
}

// open connects to url without an application.
func open(t *testing.T, url string) (context.Context, *db.DB) {
	t.Helper()
	conn, err := db.Open(db.Config{URL: url}, postgres.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn.Context(t.Context()), conn
}
