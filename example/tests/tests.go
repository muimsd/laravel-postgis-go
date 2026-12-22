package tests

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

// New returns a client of the application, whose database is DATABASE_URL and
// needs PostGIS.
func New(t testing.TB) *laraveltest.Client {
	return laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)
}
