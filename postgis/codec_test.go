package postgis_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

// fixture is a geometry as PostGIS writes it. The integration tests make them.
type fixture struct {
	EWKT      string         `json:"ewkt"`
	EWKB      string         `json:"ewkb"`
	BigEndian string         `json:"big_endian"`
	ISO       string         `json:"iso"`
	GeoJSON   jsontext.Value `json:"geojson"`
}

func fixtures(t testing.TB) []fixture {
	t.Helper()
	data, err := os.ReadFile("testdata/postgis.json")
	if err != nil {
		t.Fatal(err)
	}
	var out []fixture
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) < 20 {
		t.Fatalf("there are only %d fixtures", len(out))
	}

	return out
}

func unhex(t testing.TB, text string) []byte {
	t.Helper()
	data, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestEWKBReadsAndWritesWhatPostGISDoes(t *testing.T) {
	for _, f := range fixtures(t) {
		g, err := postgis.ParseEWKB(f.EWKB)
		if err != nil {
			t.Errorf("%s: %v", f.EWKT, err)
			continue
		}
		data, err := postgis.EWKB(g)
		if err != nil || strings.ToUpper(hex.EncodeToString(data)) != f.EWKB {
			t.Errorf("%s is written as %x (%v), want %s", f.EWKT, data, err, f.EWKB)
		}

		for name, src := range map[string]any{"hex bytes": []byte(f.EWKB), "binary": unhex(t, f.EWKB), "big endian": unhex(t, f.BigEndian)} {
			var got postgis.AnyGeometry
			if err := got.Scan(src); err != nil || !reflect.DeepEqual(got.V, g) {
				t.Errorf("%s as %s is %v (%v), want %v", f.EWKT, name, got, err, g)
			}
		}

		// ISO WKB says nothing of the SRID, so compare the rest.
		iso, err := postgis.ParseEWKB(unhex(t, f.ISO))
		if err != nil || postgis.WKT(iso) != postgis.WKT(g) {
			t.Errorf("%s as ISO WKB is %v (%v)", f.EWKT, iso, err)
		}
	}
}

func TestWKTAndGeoJSONRoundTrip(t *testing.T) {
	for _, f := range fixtures(t) {
		g, err := postgis.ParseEWKB(f.EWKB)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := postgis.ParseWKT(postgis.EWKT(g)); err != nil || !reflect.DeepEqual(back, g) {
			t.Errorf("%s reads back as %v (%v)", postgis.EWKT(g), back, err)
		}
		if f.GeoJSON == nil {
			continue
		}
		data, err := postgis.GeoJSON(g)
		if err != nil {
			t.Errorf("GeoJSON(%s): %v", f.EWKT, err)
			continue
		}
		var got, want any
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(f.GeoJSON, &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s as GeoJSON is %s, want %s", f.EWKT, data, f.GeoJSON)
		}
		if strings.Contains(f.EWKT, " M ") || strings.Contains(f.EWKT, "ZM") || strings.Contains(f.EWKT, "EMPTY") {
			continue // GeoJSON has no M, and an empty shape no layout.
		}
		if back, err := postgis.ParseGeoJSON(data); err != nil || !reflect.DeepEqual(back, g) {
			t.Errorf("%s reads back as %v (%v)", data, back, err)
		}
	}
}

func TestScanRefusesOtherTypesAndNULL(t *testing.T) {
	line, err := postgis.EWKB(postgis.NewLineString(postgis.XYCoords([][2]float64{{1, 2}, {3, 4}})...))
	if err != nil {
		t.Fatal(err)
	}
	var p postgis.Point
	for name, test := range map[string]struct {
		src  any
		want string
	}{
		"a line":   {line, "holds a LineString, which a postgis.Point can't hold"},
		"NULL":     {nil, "*postgis.Point"},
		"a number": {int64(3), "int64"},
		"text":     {"hello", "postgis:"},
		"nothing":  {[]byte{}, "postgis:"},
	} {
		if err := p.Scan(test.src); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("scanning %s gives %v, want an error with %q", name, err, test.want)
		}
	}
	if p != (postgis.Point{}) {
		t.Errorf("failed scans left %v", p)
	}
}

// A count in the data is no reason to allocate: 13 bytes can claim to be four
// billion points.
func TestCountsAreCheckedBeforeAllocating(t *testing.T) {
	for _, kind := range []uint32{2, 3, 4, 5, 6, 7} {
		data := binary.LittleEndian.AppendUint32([]byte{1}, kind)
		data = binary.LittleEndian.AppendUint32(data, math.MaxUint32)
		data = append(data, make([]byte, 64)...)

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := postgis.ParseEWKB(data)
		runtime.ReadMemStats(&after)
		if err == nil {
			t.Errorf("type %d with 4 billion parts was read", kind)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
			t.Errorf("type %d with 4 billion parts allocated %d bytes", kind, used)
		}
	}

	nested := bytes.Repeat([]byte{1, 7, 0, 0, 0, 1, 0, 0, 0}, 100_000)
	if _, err := postgis.ParseEWKB(nested); err == nil {
		t.Error("100,000 nested collections were read")
	}
}

func TestInvalidShapesAreNotWritten(t *testing.T) {
	for name, g := range map[string]postgis.Geometry{
		"NaN":              postgis.NewPoint(math.NaN(), 1),
		"infinity":         postgis.NewPoint(1, math.Inf(1)),
		"Z without layout": postgis.Point{X: 1, Y: 2, Z: 3},
		"no geometry":      postgis.AnyGeometry{},
	} {
		if data, err := postgis.EWKB(g); err == nil {
			t.Errorf("%s was written as %x", name, data)
		}
	}
	if _, err := postgis.GeoJSON(postgis.NewPoint(1, 2).WithSRID(postgis.WebMercator)); err == nil {
		t.Error("web mercator metres were written as GeoJSON")
	}
	if _, err := postgis.NewGeography(postgis.NewPoint(52, 113)).Value(); err == nil {
		t.Error("a geography beyond the pole was written")
	}
	if _, err := postgis.NewGeography(postgis.NewPoint(52, 113).WithSRID(postgis.NoSRID)).Value(); err == nil {
		t.Error("a geography beyond the pole without an SRID was written")
	}
}

func TestParsersRefuseWhatIsNotAGeometry(t *testing.T) {
	for _, text := range []string{"", "POINT", "POINT(1)", "POINT(1 2", "POINT(1 2) x", "POINT(1 2, 3 4)", "LINESTRING(1 2)", "POLYGON((0 0, 1 1, 2 2, 3 3))", "CIRCLE(1 2)", "SRID=x;POINT(1 2)", "POINT(NaN 1)", "POINT Z (1 2)"} {
		if g, err := postgis.ParseWKT(text); err == nil {
			t.Errorf("ParseWKT(%q) = %v", text, g)
		}
	}
	for _, text := range []string{``, `null`, `[]`, `{}`, `{"type":"Point"}`, `{"type":"Point","coordinates":[1]}`, `{"type":"Point","coordinates":[1,null]}`, `{"type":"Point","coordinates":["1","2"]}`, `{"type":"Feature","geometry":null}`, `{"type":"LineString","coordinates":[[1,2]]}`, `{"type":"Polygon","coordinates":[[[0,0],[1,1],[2,2],[3,3]]]}`} {
		if g, err := postgis.ParseGeoJSON([]byte(text)); err == nil {
			t.Errorf("ParseGeoJSON(%s) = %v", text, g)
		}
	}
}

func TestPointersAreTheGeometryTheyPointTo(t *testing.T) {
	area := postgis.NewPolygon(postgis.Ring(postgis.XYCoords([][2]float64{{0, 0}, {1, 0}, {1, 1}})...)).WithSRID(25833)
	var none *postgis.Polygon
	if got, want := postgis.EWKT(&area), postgis.EWKT(area); got != want {
		t.Errorf("a pointer is written as %s, want %s", got, want)
	}
	if postgis.WKT(none) != "<nil>" || postgis.EWKT(none) != "<nil>" || postgis.EWKT(nil) != "<nil>" {
		t.Errorf("no geometry is written as %s and %s", postgis.WKT(none), postgis.EWKT(none))
	}
	if _, err := postgis.EWKB(postgis.AnyGeometry{V: none}); err == nil {
		t.Error("a nil geometry was encoded")
	}
	if c := postgis.NewGeometryCollection(&area); !reflect.DeepEqual(c, postgis.NewGeometryCollection(area)) || c.SRID() != 25833 {
		t.Errorf("a collection of a pointer is %v", c)
	}
	if _, err := postgis.EWKB(postgis.NewGeometryCollection(none)); err == nil {
		t.Error("a collection of a nil geometry was encoded")
	}
}

func TestRingsCloseByPosition(t *testing.T) {
	g, err := postgis.ParseWKT("POLYGON M ((0 0 0, 1 0 1, 1 1 2, 0 0 3))")
	if err != nil {
		t.Fatal(err)
	}
	ring := g.(postgis.Polygon).Rings[0]
	if closed := postgis.Ring(ring...); len(closed) != 4 {
		t.Errorf("closing a closed ring gives %v", closed)
	}
	if _, err := postgis.ParseWKT("POLYGON Z ((0 0 0, 1 0 1, 1 1 2, 0 0 3))"); err == nil {
		t.Error("a ring that ends at another height was read")
	}
	if _, err := postgis.ParseGeoJSON([]byte(`{"type":"Polygon","coordinates":[[]]}`)); err == nil {
		t.Error("a ring without positions was read")
	}
}

func TestGeoJSONIsOnlyInWGS84(t *testing.T) {
	for name, ok := range map[string]bool{`"EPSG:4326"`: true, `"urn:ogc:def:crs:OGC:1.3:CRS84"`: true, `"EPSG:3857"`: false, `""`: false} {
		_, err := postgis.ParseGeoJSON([]byte(`{"type":"Point","crs":{"type":"name","properties":{"name":` + name + `}},"coordinates":[1,2]}`))
		if (err == nil) != ok {
			t.Errorf("GeoJSON with the crs %s gives %v", name, err)
		}
	}
}

func FuzzParseEWKB(f *testing.F) {
	for _, x := range fixtures(f) {
		f.Add(unhex(f, x.EWKB))
		f.Add(unhex(f, x.BigEndian))
		f.Add(unhex(f, x.ISO))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		g, err := postgis.ParseEWKB(data)
		if err != nil {
			return
		}
		written, err := postgis.EWKB(g)
		if err != nil {
			t.Fatalf("%x reads as %v, which can't be written: %v", data, g, err)
		}
		if back, err := postgis.ParseEWKB(written); err != nil || !reflect.DeepEqual(back, g) {
			t.Fatalf("%v reads back as %v (%v)", g, back, err)
		}
	})
}

func FuzzParseWKT(f *testing.F) {
	for _, x := range fixtures(f) {
		f.Add(x.EWKT)
	}
	f.Fuzz(func(t *testing.T, text string) {
		g, err := postgis.ParseWKT(text)
		if err != nil {
			return
		}
		if back, err := postgis.ParseWKT(postgis.EWKT(g)); err != nil || !reflect.DeepEqual(back, g) {
			t.Fatalf("%q reads as %v and back as %v (%v)", text, g, back, err)
		}
	})
}

func FuzzParseGeoJSON(f *testing.F) {
	for _, x := range fixtures(f) {
		if x.GeoJSON != nil {
			f.Add([]byte(x.GeoJSON))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		g, err := postgis.ParseGeoJSON(data)
		if err != nil {
			return
		}
		written, err := postgis.GeoJSON(g)
		if err != nil {
			t.Fatalf("%s reads as %v, which can't be written: %v", data, g, err)
		}
		if _, err := postgis.ParseGeoJSON(written); err != nil {
			t.Fatalf("%s is written as %s, which can't be read: %v", data, written, err)
		}
	})
}
