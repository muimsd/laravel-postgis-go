package integration

import (
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"strings"
	"testing"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

// shapes are the geometries in the fixtures, as PostGIS reads them.
var shapes = []string{
	"SRID=4326;POINT(13.405 52.52)",
	"POINT(1 2)",
	"SRID=3857;POINT(-1492273.25 6894701.5)",
	"SRID=4326;POINT Z (1 2 3)",
	"SRID=4326;POINT M (1 2 4)",
	"SRID=4326;POINT ZM (1 2 3 4)",
	"SRID=4326;POINT EMPTY",
	"SRID=4326;POINT Z EMPTY",
	"SRID=4326;LINESTRING(0 0, 1 1, 2 0.5)",
	"SRID=4326;LINESTRING Z (0 0 1, 1 1 2)",
	"SRID=4326;LINESTRING EMPTY",
	"SRID=4326;POLYGON((0 0, 10 0, 10 10, 0 10, 0 0), (2 2, 4 2, 4 4, 2 2))",
	"SRID=4326;POLYGON EMPTY",
	"SRID=4326;MULTIPOINT((1 2), (3 4))",
	"SRID=4326;MULTIPOINT ZM ((1 2 3 4), (5 6 7 8))",
	"SRID=4326;MULTILINESTRING((0 0, 1 1), (2 2, 3 3, 4 4))",
	"SRID=4326;MULTIPOLYGON(((0 0, 1 0, 1 1, 0 0)), ((5 5, 6 5, 6 6, 5 5)))",
	"SRID=4326;MULTIPOLYGON EMPTY",
	"SRID=4326;GEOMETRYCOLLECTION(POINT(1 2), LINESTRING(0 0, 1 1))",
	"SRID=4326;GEOMETRYCOLLECTION Z (POINT Z (1 2 3), GEOMETRYCOLLECTION Z (POINT Z (4 5 6)))",
	"SRID=4326;GEOMETRYCOLLECTION EMPTY",
	"SRID=4326;POINT(1e-9 -1.7976931348623157e308)",
}

type fixture struct {
	EWKT string `json:"ewkt"`
	// EWKB is what PostGIS returns for a column.
	EWKB string `json:"ewkb"`
	// BigEndian is the same geometry in the other byte order.
	BigEndian string `json:"big_endian"`
	// ISO is its ISO WKB, which has no SRID.
	ISO     string         `json:"iso"`
	GeoJSON jsontext.Value `json:"geojson,omitzero"`
}

const fixturePath = "../postgis/testdata/postgis.json"

// The unit tests of the codec read fixtures that PostGIS made. This checks
// that they're still what each version makes, or writes them when
// UPDATE_FIXTURES is set.
func TestFixturesAreWhatPostGISWrites(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx, conn := open(t, url)
		var made []fixture
		for _, ewkt := range shapes {
			row, err := conn.SelectOne[struct{ Ewkb, Big, Iso, Geojson string }](ctx, `select g::text as ewkb, upper(encode(ST_AsEWKB(g, 'XDR'), 'hex')) as big,
				upper(encode(ST_AsBinary(g, 'NDR'), 'hex')) as iso, case when ST_AsText(g) like '%(GEOMETRYCOLLECTION%' or ST_AsText(g) like '%, GEOMETRYCOLLECTION%' or ST_AsText(g) like '%,GEOMETRYCOLLECTION%' then '' else ST_AsGeoJSON(g, 15, 0) end as geojson from (select ?::geometry as g) as s`, ewkt)
			if err != nil {
				t.Fatalf("%s: %v", ewkt, err)
			}
			f := fixture{EWKT: ewkt, EWKB: row.Ewkb, BigEndian: row.Big, ISO: row.Iso}
			// GeoJSON is only for longitudes and latitudes, and PostGIS writes no
			// collection inside another.
			if row.Geojson != "" && strings.HasPrefix(ewkt, "SRID=4326") && !strings.Contains(ewkt, "e308") {
				f.GeoJSON = jsontext.Value(row.Geojson)
			}
			made = append(made, f)
		}
		data, err := json.Marshal(made, jsontext.WithIndent("  "))
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
		if os.Getenv("UPDATE_FIXTURES") != "" {
			if err := os.WriteFile(fixturePath, data, 0o600); err != nil {
				t.Fatal(err)
			}
			return
		}
		stored, err := os.ReadFile(fixturePath)
		if err != nil {
			t.Fatal(err)
		}
		if string(stored) != string(data) {
			t.Errorf("PostGIS writes\n%s\nbut the fixtures are\n%s", data, stored)
		}
	})
}

// What the package writes, as EWKB and as text, PostGIS reads as the same
// geometry.
func TestPostGISReadsWhatThePackageWrites(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx, conn := open(t, url)
		for _, ewkt := range shapes {
			want, err := conn.SelectOne[string](ctx, "select ?::geometry::text", ewkt)
			if err != nil {
				t.Fatal(err)
			}
			g, err := postgis.ParseWKT(strings.Replace("SRID=0;"+ewkt, "SRID=0;SRID", "SRID", 1))
			if err != nil {
				t.Errorf("ParseWKT(%q): %v", ewkt, err)
				continue
			}
			data, err := postgis.EWKB(g)
			if err != nil {
				t.Errorf("EWKB(%s): %v", ewkt, err)
				continue
			}
			if got := strings.ToUpper(hex.EncodeToString(data)); got != want {
				t.Errorf("%s is written as\n%s\nbut PostGIS writes\n%s", ewkt, got, want)
			}
			if got, err := conn.SelectOne[string](ctx, "select ?::geometry::text", postgis.EWKT(g)); err != nil || got != want {
				t.Errorf("PostGIS reads the EWKT %q as %s (%v), want %s", postgis.EWKT(g), got, err, want)
			}
		}
	})
}
