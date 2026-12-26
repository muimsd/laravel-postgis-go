package integration

import (
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/muimsd/laravel-postgis-go/postgis"
)

type Place struct {
	model.Model

	ID        int64                            `json:"id"`
	Name      string                           `json:"name"`
	CityID    int64                            `json:"city_id"`
	Location  postgis.Geography[postgis.Point] `json:"location"`
	Footprint *postgis.Polygon                 `json:"footprint"`
	Entrance  postgis.Point                    `json:"entrance"`
	Extra     *postgis.AnyGeometry             `json:"extra"`
}

type NearbyPlace struct {
	Place
	Distance float64 `json:"distance"`
}

type City struct {
	ID       int64
	Name     string
	Boundary postgis.Polygon
}

func createTables(ctx context.Context) error {
	if err := postgis.EnsureExtension(ctx); err != nil {
		return err
	}
	if err := schema.Create(ctx, "cities", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Geometry("boundary").SpatialIndex()
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "places", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.BigInteger("city_id").Default(0)
		table.Geography("location").SpatialIndex()
		table.Geometry("footprint").Nullable()
		table.Geometry("entrance").SpatialIndex()
		table.Geometry("extra").Nullable()
		table.Index("footprint").Algorithm("spgist").Name("places_footprint_spgist")
		table.Index("extra").Algorithm("brin").Name("places_extra_brin")
	}); err != nil {
		return err
	}
	if err := postgis.SetColumnTypes(ctx, "places",
		postgis.GeographyColumn("location", postgis.TypePoint),
		postgis.GeometryColumn("footprint", postgis.TypePolygon, postgis.WGS84),
		postgis.GeometryColumn("entrance", postgis.TypePoint, postgis.WGS84),
	); err != nil {
		return err
	}

	return postgis.CreateBoundsIndex(ctx, "places", "location")
}

type mapQuery struct {
	BBox postgis.Bounds `json:"bbox"`
}

type newPlace struct {
	Name     string                       `json:"name"`
	Location postgis.Input[postgis.Point] `json:"location"`
}

type placeAsText struct {
	Location postgis.Point                   `json:"location"`
	Optional *postgis.Input[postgis.Polygon] `json:"optional"`
}

// newArea has the Valid rule on each kind of field that it takes.
type newArea struct {
	Area     postgis.Input[postgis.Polygon]      `json:"area"`
	Optional *postgis.Input[postgis.AnyGeometry] `json:"optional"`
	Text     *postgis.Geography[postgis.Polygon] `json:"text"`
	Holes    []postgis.Input[postgis.Polygon]    `json:"holes"`
}

func (f *newArea) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Area, postgis.Valid),
		rule.Field(&f.Optional, rule.Message(postgis.Valid, "Fix the outline (:reason).")),
		rule.Field(&f.Text, postgis.Valid),
		rule.Field(&f.Holes, rule.Max(2), rule.Each(postgis.Valid)),
	)
}

var layer = postgis.TileLayer{Name: "places", Geometry: "location", ID: "id", Properties: []string{"id", "name"}}

func routes(route *routing.Router, _ *config.Config) {
	route.Get("/places", func(r *web.Request) *web.Response {
		filters, err := r.Query[mapQuery]()
		if err != nil {
			return web.Fail(err)
		}
		places, err := postgis.FeatureCollection{Geometry: "location", ID: "id", Properties: []string{"name", "city_id"}}.
			Render(r, db.Table("places").Scope(postgis.InBounds("location", filters.BBox).Where).OrderBy("id"))
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(places)
	})
	route.Post("/places", func(r *web.Request) *web.Response {
		input, err := r.Validate[newPlace]()
		if err != nil {
			return web.Fail(err)
		}
		location, err := input.Location.Geometry()
		if err != nil {
			return web.Fail(err)
		}
		place := Place{Name: input.Name, Location: postgis.NewGeography(location), Entrance: location}
		if err := model.Create(r, &place); err != nil {
			return web.Fail(err)
		}
		return web.Created(place)
	})
	route.Get("/nearest", func(r *web.Request) *web.Response {
		var filters struct {
			At postgis.Geography[postgis.Point] `json:"at"`
		}
		if err := r.QueryInto(&filters, rule.Field(&filters.At, rule.Required)); err != nil {
			return web.Fail(err)
		}
		return web.JSON(filters.At)
	})
	route.Post("/text", func(r *web.Request) *web.Response {
		input, err := r.Validate[placeAsText]()
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]any{"location": input.Location, "optional": input.Optional != nil})
	})
	route.Post("/areas", func(r *web.Request) *web.Response {
		if _, err := r.Validate[newArea](); err != nil {
			return web.Fail(err)
		}
		return web.NoContent()
	})
	route.Post("/body", func(r *web.Request) *web.Response {
		place, err := r.JSON[Place]()
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(place.Location)
	})
	route.Get("/tiles/{z}/{x}/{y}", func(r *web.Request) *web.Response {
		var at [3]int
		for i, name := range []string{"z", "x", "y"} {
			n, err := strconv.Atoi(r.PathValue(name))
			if err != nil {
				return web.Abort(http.StatusNotFound)
			}
			at[i] = n
		}
		tile, err := layer.Render(r, db.Table("places"), at[0], at[1], at[2])
		if err != nil {
			return web.Fail(err)
		}
		if len(tile) == 0 {
			return web.NoContent()
		}
		return &web.Response{Header: http.Header{"Content-Type": {postgis.TileContentType}}, Body: tile}
	})
}

func newApp(t *testing.T, url string) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: []db.Migration{{Name: "2026_12_22_000000_create_places_table", Run: createTables}},
		Routes:     laravel.Routes{API: routes},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": url}), laraveltest.RefreshDatabase)
}

var (
	berlin = postgis.NewPoint(13.405, 52.52)
	munich = postgis.NewPoint(11.582, 48.135)
	paris  = postgis.NewPoint(2.3522, 48.8566)
	fiji   = postgis.NewPoint(179.9, -17)
	samoa  = postgis.NewPoint(-172, -13.8)
)

func square(x, y, size float64) postgis.Polygon {
	return postgis.NewPolygon(postgis.Ring(postgis.XYCoords([][2]float64{{x, y}, {x + size, y}, {x + size, y + size}, {x, y + size}})...))
}

func seed(t *testing.T, ctx context.Context) {
	t.Helper()
	footprint := square(13, 52, 1)
	places := []Place{
		{Name: "berlin", CityID: 1, Location: postgis.NewGeography(berlin), Entrance: berlin, Footprint: &footprint},
		{Name: "munich", CityID: 1, Location: postgis.NewGeography(munich), Entrance: munich},
		{Name: "paris", CityID: 2, Location: postgis.NewGeography(paris), Entrance: paris},
		{Name: "fiji", CityID: 3, Location: postgis.NewGeography(fiji), Entrance: fiji},
		{Name: "samoa", CityID: 3, Location: postgis.NewGeography(samoa), Entrance: samoa},
	}
	if err := model.CreateMany(ctx, places); err != nil {
		t.Fatal(err)
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// panics returns the message that fn panics with, or "".
func panics(fn func()) (message string) {
	defer func() {
		if r := recover(); r != nil {
			message, _ = r.(string)
		}
	}()
	fn()

	return ""
}

func TestMigrationsLimitTheColumns(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		types := must[[]string](t)(db.Select[string](ctx, `select format_type(atttypid, atttypmod) from pg_attribute
			where attrelid = 'places'::regclass and attname in ('location', 'footprint', 'entrance') order by attname`))
		if want := []string{"geometry(Point,4326)", "geometry(Polygon,4326)", "geography(Point,4326)"}; !slices.Equal(types, want) {
			t.Errorf("the columns are %q, want %q", types, want)
		}
		for _, index := range []string{"places_location_spatialindex", "places_location_boundsindex", "places_footprint_spgist", "places_extra_brin"} {
			if has, err := schema.HasIndex(ctx, "places", index); err != nil || !has {
				t.Errorf("the index %s exists = %t (%v)", index, has, err)
			}
		}

		_, err := db.Exec(ctx, "insert into places (name, location, entrance) values ('line', ?, ?)", postgis.NewLineString(postgis.XYCoords([][2]float64{{0, 0}, {1, 1}})...), berlin)
		if err == nil || !strings.Contains(err.Error(), "does not match column type") {
			t.Errorf("a line was stored in a point column with %v", err)
		}
	})
}

func TestModelsWriteReadAndTrackChanges(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		footprint := square(13, 52, 1)
		extra := postgis.AnyGeometry{V: postgis.NewGeometryCollection(postgis.NewPointZ(1, 2, 3), postgis.EmptyPoint().WithLayout(postgis.XYZ))}
		place := Place{Name: "berlin", Location: postgis.NewGeography(berlin), Entrance: postgis.Point{X: 1, Y: 2}, Footprint: &footprint, Extra: &extra}
		if err := model.Create(ctx, &place); err != nil {
			t.Fatal(err)
		}

		found := must[Place](t)(model.Find[Place](ctx, place.ID))
		if found.Location.V != berlin || found.Entrance != (postgis.Point{X: 1, Y: 2}) || !reflect.DeepEqual(*found.Footprint, footprint) || !reflect.DeepEqual(*found.Extra, extra) {
			t.Errorf("the place reads back as %+v", found)
		}

		// An update with the same values runs no query, so nothing changes xmin.
		version := func() string {
			return must[string](t)(db.SelectOne[string](ctx, "select xmin::text || ':' || ctid::text from places where id = ?", place.ID))
		}
		before := version()
		if err := model.Update(ctx, &found, db.Values{"location": postgis.NewGeography(berlin), "footprint": square(13, 52, 1), "extra": extra}); err != nil {
			t.Fatal(err)
		}
		if after := version(); after != before {
			t.Errorf("updating to the same geometries wrote the row: %s, then %s", before, after)
		}

		if err := model.Update(ctx, &found, db.Values{"location": postgis.NewGeography(munich), "footprint": nil}); err != nil {
			t.Fatal(err)
		}
		if found.Location.V != munich || found.Footprint != nil {
			t.Errorf("the updated place is %+v", found)
		}
		found.Entrance = paris
		if err := model.Save(ctx, &found); err != nil {
			t.Fatal(err)
		}
		if fresh := must[Place](t)(model.Fresh(ctx, &found)); fresh.Entrance != paris || fresh.Location.V != munich {
			t.Errorf("the saved place is %+v", fresh)
		}

		// Values that would be stored as something else are refused.
		for name, bad := range map[string]Place{
			"NaN":              {Location: postgis.NewGeography(berlin), Entrance: postgis.NewPoint(math.NaN(), math.NaN())},
			"swapped latitude": {Location: postgis.NewGeography(postgis.NewPoint(52, 113)), Entrance: berlin},
			"Z without layout": {Location: postgis.NewGeography(berlin), Entrance: postgis.Point{X: 1, Y: 2, Z: 3}},
			"wrong SRID":       {Location: postgis.NewGeography(berlin), Entrance: berlin.WithSRID(3857)},
		} {
			if err := model.Create(ctx, &bad); err == nil {
				t.Errorf("%s: the place was stored", name)
			}
		}
	})
}

func TestScanningReportsWhatDoesNotFit(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		if _, err := db.SelectOne[postgis.Point](ctx, "select null::geometry"); err == nil || !strings.Contains(err.Error(), "*postgis.Point") {
			t.Errorf("NULL scans into a Point with %v", err)
		}
		if _, err := db.SelectOne[postgis.Geography[postgis.Point]](ctx, "select null::geography"); err == nil || !strings.Contains(err.Error(), "*postgis.Geography") {
			t.Errorf("NULL scans into a Geography with %v", err)
		}
		if _, err := db.SelectOne[postgis.Point](ctx, "select 'LINESTRING(0 0, 1 1)'::geometry"); err == nil || !strings.Contains(err.Error(), "holds a LineString") {
			t.Errorf("a line scans into a Point with %v", err)
		}
		if _, err := db.SelectOne[postgis.AnyGeometry](ctx, "select 'CIRCULARSTRING(0 0, 1 1, 2 0)'::geometry"); err == nil || !strings.Contains(err.Error(), "ST_CurveToLine") {
			t.Errorf("a curve scans with %v", err)
		}
	})
}

func TestQueriesFilterModelsAndTables(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		seed(t, ctx)
		home := postgis.NewGeography(berlin)
		germany := square(5, 47, 11)
		edge := postgis.NewPoint(13, 52.5)

		tests := map[string]struct {
			predicate postgis.Predicate
			want      []string
		}{
			"DWithin geography metres":      {postgis.DWithin("location", home, 600_000), []string{"berlin", "munich"}},
			"DWithin geometry degrees":      {postgis.DWithin("entrance", berlin, 5), []string{"berlin", "munich"}},
			"DWithin geometry on geography": {postgis.DWithin("location", berlin, 600_000), []string{"berlin", "munich"}},
			"Intersects":                    {postgis.Intersects("entrance", germany), []string{"berlin", "munich"}},
			"Intersects geography":          {postgis.Intersects("location", postgis.NewGeography(germany)), []string{"berlin", "munich"}},
			"CoveredBy geography":           {postgis.CoveredBy("location", postgis.NewGeography(germany)), []string{"berlin", "munich"}},
			"Within":                        {postgis.Within("entrance", germany), []string{"berlin", "munich"}},
			"Covers edge":                   {postgis.Covers("footprint", edge), []string{"berlin"}},
			"Contains edge":                 {postgis.Contains("footprint", edge), nil},
			"Contains":                      {postgis.Contains("footprint", postgis.NewPoint(13.5, 52.5)), []string{"berlin"}},
			"Touches":                       {postgis.Touches("footprint", square(14, 52, 1)), []string{"berlin"}},
			"Overlaps":                      {postgis.Overlaps("footprint", square(13.5, 52.5, 1)), []string{"berlin"}},
			"Crosses":                       {postgis.Crosses("footprint", postgis.NewLineString(postgis.XYCoords([][2]float64{{12, 52.5}, {15, 52.5}})...)), []string{"berlin"}},
			"Equals":                        {postgis.Equals("entrance", paris), []string{"paris"}},
			"Disjoint":                      {postgis.Disjoint("entrance", germany), []string{"paris", "fiji", "samoa"}},
			"Not":                           {postgis.Not(postgis.Intersects("entrance", germany)), []string{"paris", "fiji", "samoa"}},
			"Or":                            {postgis.Equals("entrance", paris).Or(postgis.Equals("entrance", fiji)), []string{"paris", "fiji"}},
			"And":                           {postgis.Intersects("entrance", germany).And(postgis.DWithin("location", home, 1000)), []string{"berlin"}},
			"Cast":                          {postgis.Within(postgis.Col("location").Geometry(), germany), []string{"berlin", "munich"}},
			"Buffer of a literal":           {postgis.Intersects("location", postgis.Buffer(postgis.Literal(home), 1000)), []string{"berlin"}},
			"Transform":                     {postgis.DWithin(postgis.Transform("entrance", 25833), postgis.Transform(postgis.Literal(berlin), 25833), 1000), []string{"berlin"}},
			"Func":                          {postgis.Func("ST_IsValid", postgis.Col("footprint")).Predicate(), []string{"berlin"}},
			"InBounds":                      {postgis.InBounds("location", postgis.Bounds{West: 5, South: 47, East: 16, North: 55}), []string{"berlin", "munich"}},
			"InBounds geometry":             {postgis.InBounds("entrance", postgis.Bounds{West: 5, South: 47, East: 16, North: 55}), []string{"berlin", "munich"}},
			"InBounds 180th meridian":       {postgis.InBounds("location", postgis.Bounds{West: 170, South: -20, East: -170, North: 0}), []string{"fiji", "samoa"}},
			"InBounds panned past 180":      {postgis.InBounds("location", postgis.Bounds{West: 170, South: -20, East: 190, North: 0}), []string{"fiji", "samoa"}},
			"InBounds the whole world":      {postgis.InBounds("location", postgis.Bounds{West: -300, South: -90, East: 300, North: 90}), []string{"berlin", "munich", "paris", "fiji", "samoa"}},
		}
		for name, test := range tests {
			got := must[[]string](t)(model.Query[Place]().Scope(test.predicate.Where).OrderBy("id").Pluck[string](ctx, "name"))
			if !slices.Equal(got, test.want) && len(got)+len(test.want) > 0 {
				t.Errorf("%s: the models are %q, want %q", name, got, test.want)
			}
			got = must[[]string](t)(db.Table("places").Scope(test.predicate.Where).OrderBy("id").Pluck[string](ctx, "name"))
			if !slices.Equal(got, test.want) && len(got)+len(test.want) > 0 {
				t.Errorf("%s: the rows are %q, want %q", name, got, test.want)
			}
		}

		if _, err := model.Query[Place]().Scope(postgis.Intersects("entrance", berlin.WithSRID(3857)).Where).Get(ctx); err == nil || !strings.Contains(err.Error(), "mixed SRID") {
			t.Errorf("a query mixed SRIDs with %v", err)
		}
		var none *postgis.Polygon
		if _, err := model.Query[Place]().Scope(postgis.Intersects("entrance", none).Where).Get(ctx); err == nil || !strings.Contains(err.Error(), "nil geometry") {
			t.Errorf("a query took a nil geometry with %v", err)
		}
		_, err := model.Query[Place]().Scope(postgis.InBounds("location", postgis.Bounds{South: 5, North: 1}).Where).Get(ctx)
		if input, ok := errors.AsType[*postgis.InputError](err); !ok || web.StatusOf(err) != 400 {
			t.Errorf("upside-down bounds failed with %v (%v)", err, input)
		}
	})
}

func TestColumnsAreCheckedAsTheORMChecksThem(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		seed(t, ctx)
		if err := model.Create(ctx, &City{Name: "berlin", Boundary: square(13, 52, 1)}); err != nil {
			t.Fatal(err)
		}

		native := panics(func() { model.Query[Place]().WhereEq("locaton", 1) })
		ours := panics(func() { model.Query[Place]().Scope(postgis.DWithin("locaton", berlin, 1).Where) })
		if native == "" || ours != native {
			t.Errorf("a misspelled column panics with\n%q\nbut the builder panics with\n%q", ours, native)
		}
		if m := panics(func() { model.Query[Place]().Scope(postgis.DWithin("entrance", postgis.NewGeography(berlin), 1).Where) }); !strings.Contains(m, "skips the column's index") {
			t.Errorf("comparing a geometry column with a geography panics with %q", m)
		}
		if m := panics(func() {
			model.Query[Place]().Scope(postgis.Nearest("entrance", postgis.NewGeography(berlin), 1).OrderBy)
		}); !strings.Contains(m, "skips the column's index") {
			t.Errorf("ordering a geometry column by a geography panics with %q", m)
		}
		if m := panics(func() { model.Query[Place]().Scope(postgis.Within("location", square(0, 0, 1)).Where) }); !strings.Contains(m, `postgis.Col("location").Geometry()`) {
			t.Errorf("ST_Within of a geography column panics with %q", m)
		}

		// Both tables have a name and an id, so an unqualified column would be
		// ambiguous if the scope didn't add the table.
		names := must[[]string](t)(model.Query[Place]().
			Join("cities", "cities.id", "=", "city_id").
			Scope(postgis.Contains("cities.boundary", postgis.Col("entrance")).Where).
			Pluck[string](ctx, "name"))
		if !slices.Equal(names, []string{"berlin"}) {
			t.Errorf("the places in their city are %q, want berlin", names)
		}

		// A scope's OR stays inside it.
		count := must[int](t)(model.Query[Place]().WhereEq("city_id", 1).
			OrWhereGroup(postgis.Equals("entrance", fiji).Where).Count(ctx))
		if count != 3 {
			t.Errorf("OrWhereGroup matched %d places, want 3", count)
		}
	})
}

func TestNearestAndComputedValues(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		seed(t, ctx)
		home := postgis.NewGeography(berlin)

		nearby := must[[]NearbyPlace](t)(postgis.
			Select(model.Query[Place]().Scope(postgis.Nearest("location", home, 3).OrderBy), postgis.Distance("location", home).As("distance")).
			Get[NearbyPlace](ctx))
		if len(nearby) != 3 || nearby[0].Name != "berlin" || nearby[1].Name != "munich" || nearby[2].Name != "paris" {
			t.Fatalf("the nearest places are %+v", nearby)
		}
		if d := nearby[1].Distance; nearby[0].Distance != 0 || math.Abs(d-504_000) > 2000 {
			t.Errorf("berlin is %v m from munich, want about 504 km", d)
		}
		encoded := must[[]byte](t)(json.Marshal(nearby[0]))
		if want := `{"id":1,"name":"berlin","city_id":1,"location":{"type":"Point","coordinates":[13.405,52.52]},"footprint":{"type":"Polygon","coordinates":[[[13,52],[14,52],[14,53],[13,53],[13,52]]]},"entrance":{"type":"Point","coordinates":[13.405,52.52]},"extra":null,"distance":0}`; !strings.HasSuffix(string(encoded), want[len(`{"id":1,`):]) {
			t.Errorf("a nearby place encodes as\n%s\nwant\n%s", encoded, want)
		}

		type measured struct {
			Name                          string
			Degrees, Metres, Edge, Length float64
			Center                        postgis.Point
			Mercator                      postgis.Point
			Around                        postgis.Geography[postgis.Polygon]
			Simple                        *postgis.Polygon
		}
		row := must[measured](t)(db.Table("places").Where("name", "=", "berlin").Select("name").
			Scope(postgis.Area("footprint").As("degrees").Select).
			Scope(postgis.Area(postgis.Col("footprint").Geography()).As("metres").Select).
			Scope(postgis.Perimeter("footprint").As("edge").Select).
			Scope(postgis.Length(postgis.Literal(postgis.NewLineString(postgis.XYCoords([][2]float64{{0, 0}, {3, 4}})...))).As("length").Select).
			Scope(postgis.Centroid("footprint").As("center").Select).
			Scope(postgis.Transform("entrance", postgis.WebMercator).As("mercator").Select).
			Scope(postgis.Buffer("location", 100).As("around").Select).
			Scope(postgis.Simplify("footprint", 0.1).As("simple").Select).
			First[measured](ctx))
		if row.Degrees != 1 || row.Metres < 7e9 || row.Metres > 8e9 || row.Edge != 4 || row.Length != 5 {
			t.Errorf("the measurements are %+v", row)
		}
		if row.Center != postgis.NewPoint(13.5, 52.5) || row.Mercator.SRID() != 3857 || row.Around.V.IsEmpty() || row.Simple == nil {
			t.Errorf("the computed geometries are %+v", row)
		}

		page := must[[]Place](t)(model.Query[Place]().Scope(postgis.ByDistance("location", home).OrderBy).Offset(1).Limit(1).Get(ctx))
		if len(page) != 1 || page[0].Name != "munich" {
			t.Errorf("the second nearest place is %+v", page)
		}
		either := model.Query[Place]().WhereEq("name", "munich").Union(model.Query[Place]().WhereEq("name", "paris"))
		union := must[[]NearbyPlace](t)(postgis.Select(either, postgis.Distance("location", home).As("distance")).OrderBy("distance").Get[NearbyPlace](ctx))
		if len(union) != 2 || union[0].Name != "munich" || union[0].Distance == 0 {
			t.Errorf("the distances of a union are %+v", union)
		}
		paginated, err := model.Query[Place]().Scope(postgis.ByDistance("location", home).OrderBy).Paginate(ctx, pagination.Page{Number: 2, Size: 2})
		if err != nil || paginated.Total() != 5 || len(paginated.Items()) != 2 || paginated.Items()[0].Name != "paris" {
			t.Errorf("the second page by distance is %+v (%v)", paginated, err)
		}
	})
}

// A query must use the index that the documentation says it does.
func TestQueriesUseTheSpatialIndexes(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		if _, err := db.Exec(ctx, `insert into places (name, location, entrance)
			select 'p' || i, g::geography, g from (select i, ST_SetSRID(ST_Point((i * 7919 % 36000) / 100.0 - 180, (i * 104729 % 17000) / 100.0 - 85), 4326) as g
			from generate_series(1::bigint, 20000) as i) as s`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "analyze places"); err != nil {
			t.Fatal(err)
		}
		home, bounds := postgis.NewGeography(berlin), postgis.Bounds{West: 13, South: 52, East: 14, North: 53}
		all := model.Query[Place]()
		for index, queries := range map[string][]*model.Builder[Place]{
			"places_location_spatialindex": {
				all.Scope(postgis.DWithin("location", home, 5000).Where),
				all.Scope(postgis.DWithin("location", berlin, 5000).Where),
				all.Scope(postgis.Intersects("location", home).Where),
				all.Scope(postgis.CoveredBy("location", postgis.NewGeography(square(13, 52, 1))).Where),
				all.Scope(postgis.Nearest("location", home, 5).OrderBy),
			},
			"places_entrance_spatialindex": {
				all.Scope(postgis.DWithin("entrance", berlin, 0.1).Where),
				all.Scope(postgis.Within("entrance", square(13, 52, 1)).Where),
				all.Scope(postgis.Equals("entrance", berlin).Where),
				all.Scope(postgis.Nearest("entrance", berlin, 5).OrderBy),
				all.Scope(postgis.InBounds("entrance", bounds).Where),
			},
			"places_location_boundsindex": {
				all.Scope(postgis.InBounds("location", bounds).Where),
				all.Scope(postgis.InBounds("location", postgis.Bounds{West: 179, South: 0, East: -179, North: 1}).Where),
			},
		} {
			for _, q := range queries {
				sql, args, err := q.ToSQL(ctx)
				if err != nil {
					t.Fatal(err)
				}
				plan := must[[]string](t)(db.Select[string](ctx, "explain "+numbered(sql), args...))
				if text := strings.Join(plan, "\n"); !strings.Contains(text, index) {
					t.Errorf("%s doesn't use %s:\n%s", sql, index, text)
				}
			}
		}
	})
}

// numbered turns the $1 placeholders of ToSQL back into ?, in order.
func numbered(sql string) string {
	for i := 40; i > 0; i-- {
		sql = strings.ReplaceAll(sql, "$"+strconv.Itoa(i), "?")
	}

	return sql
}

func TestHandlersServeGeoJSONAndTiles(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		client := newApp(t, url)
		seed(t, client.Context())

		client.Get("/api/places?bbox=5,47,16,55").AssertOK().
			AssertJSONPath("type", "FeatureCollection").
			AssertJSONCount("features", 2).
			AssertJSONPath("features.0.geometry", map[string]any{"type": "Point", "coordinates": []any{13.405, 52.52}}).
			AssertJSONPath("features.0.properties", map[string]any{"name": "berlin", "city_id": 1})
		client.Get("/api/places?bbox=100,0,101,1").AssertOK().AssertJSON(map[string]any{"type": "FeatureCollection", "features": []any{}})

		client.PostJSON("/api/places", map[string]any{"name": "new", "location": map[string]any{"type": "Point", "coordinates": []any{1.5, 2.5}}}).
			AssertStatus(http.StatusCreated).
			AssertJSONPath("location", map[string]any{"type": "Point", "coordinates": []any{1.5, 2.5}})
		for name, location := range map[string]any{
			"a line":     map[string]any{"type": "LineString", "coordinates": []any{[]any{1, 2}, []any{3, 4}}},
			"null":       nil,
			"text":       "here",
			"no numbers": map[string]any{"type": "Point", "coordinates": []any{1, nil}},
			"nothing":    map[string]any{},
			"empty":      map[string]any{"type": "Point", "coordinates": []any{}},
			"other crs":  map[string]any{"type": "Point", "coordinates": []any{1, 2}, "crs": map[string]any{"type": "name", "properties": map[string]any{"name": "EPSG:3857"}}},
			"height":     map[string]any{"type": "Point", "coordinates": []any{86.925, 27.988, 8849}},
			"swapped":    map[string]any{"type": "Point", "coordinates": []any{52, 113}},
		} {
			res := client.PostJSON("/api/places", map[string]any{"name": "bad", "location": location})
			if res.Status != http.StatusUnprocessableEntity || !strings.Contains(res.Body, "GeoJSON Point") && name != "text" {
				t.Errorf("posting %s as a location answered %d: %s", name, res.Status, res.Body)
			}
		}

		for _, query := range []string{"", "?bbox=abc", "?bbox=13,55,14,52"} {
			client.Get("/api/places" + query).AssertBadRequest()
		}
		client.Get("/api/nearest?at=POINT(1%202)").AssertOK().AssertJSONPath("coordinates", []any{1, 2})
		client.Get("/api/nearest?at=garbage").AssertBadRequest()
		client.Get("/api/nearest").AssertBadRequest()

		client.PostJSON("/api/places", map[string]any{"name": "missing"}).AssertStatus(http.StatusUnprocessableEntity)

		// A geometry field of a form reads text, and never takes an object for
		// the point 0, 0.
		client.PostJSON("/api/text", map[string]any{"location": "POINT(1 2)"}).AssertOK().
			AssertJSONPath("location.coordinates", []any{1, 2}).AssertJSONPath("optional", false)
		client.PostJSON("/api/text", map[string]any{"location": map[string]any{"type": "Point", "coordinates": []any{1, 2}}}).
			AssertStatus(http.StatusUnprocessableEntity)
		client.PostJSON("/api/text", map[string]any{"location": "POINT(1 2)", "optional": square(0, 0, 1)}).AssertOK().AssertJSONPath("optional", true)
		client.PostJSON("/api/body", map[string]any{"location": munich}).AssertOK().AssertJSONPath("coordinates", []any{11.582, 48.135})

		tile := client.Get("/api/tiles/0/0/0").AssertOK().AssertHeader("Content-Type", postgis.TileContentType)
		if body := tile.Body; !strings.Contains(body, "berlin") || !strings.Contains(body, "samoa") || !strings.Contains(body, "fiji") {
			t.Errorf("the world's tile is %q", body)
		}
		if body := client.Get("/api/tiles/4/8/5").AssertOK().Body; !strings.Contains(body, "berlin") || strings.Contains(body, "samoa") {
			t.Errorf("Germany's tile is %q", body)
		}
		// Tiles at the edge of the map, whose margin goes past it.
		for path, want := range map[string][]string{"1/0/0": {"paris"}, "1/1/0": {"berlin", "munich", "paris"}, "1/0/1": {"samoa"}, "1/1/1": {"fiji"}} {
			res := client.Get("/api/tiles/" + path)
			for _, name := range want {
				// Paris is 2.35 degrees past the edge of the first tile, inside its margin.
				if res.Status != http.StatusOK || !strings.Contains(res.Body, name) {
					t.Errorf("the tile %s doesn't have %s: %d %q", path, name, res.Status, res.Body)
				}
			}
		}
		client.Get("/api/tiles/4/0/0").AssertStatus(http.StatusNoContent)
		client.Get("/api/tiles/1/5/5").AssertBadRequest()
	})
}

// bowtie is an area whose outline crosses itself at x+0.5, y+0.5.
func bowtie(x, y float64) postgis.Polygon {
	return postgis.NewPolygon(postgis.Ring(postgis.XYCoords([][2]float64{{x, y}, {x + 1, y + 1}, {x + 1, y}, {x, y + 1}})...))
}

func TestBrokenShapesAreFound(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		seed(t, ctx)
		broken := bowtie(13, 52)
		if err := model.Create(ctx, &Place{Name: "broken", Location: postgis.NewGeography(berlin), Entrance: berlin, Footprint: &broken}); err != nil {
			t.Fatal(err)
		}

		// The places without a footprint are in neither.
		for name, test := range map[string]struct {
			predicate postgis.Predicate
			want      []string
		}{
			"IsValid":             {postgis.IsValid("footprint"), []string{"berlin"}},
			"Not":                 {postgis.Not(postgis.IsValid("footprint")), []string{"broken"}},
			"an expression":       {postgis.Not(postgis.IsValid(postgis.Transform("footprint", 25833))), []string{"broken"}},
			"a cast":              {postgis.Not(postgis.IsValid(postgis.Col("footprint").Geography())), []string{"broken"}},
			"a geography column":  {postgis.Not(postgis.IsValid("location")), nil},
			"a geography literal": {postgis.IsValid(postgis.Literal(postgis.NewGeography(broken))), nil},
		} {
			got := must[[]string](t)(model.Query[Place]().Scope(test.predicate.Where).OrderBy("id").Pluck[string](ctx, "name"))
			if !slices.Equal(got, test.want) && len(got)+len(test.want) > 0 {
				t.Errorf("%s: the models are %q, want %q", name, got, test.want)
			}
			got = must[[]string](t)(db.Table("places").Scope(test.predicate.Where).OrderBy("id").Pluck[string](ctx, "name"))
			if !slices.Equal(got, test.want) && len(got)+len(test.want) > 0 {
				t.Errorf("%s: the rows are %q, want %q", name, got, test.want)
			}
		}
	})
}

func TestFormsRefuseBrokenShapes(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		client := newApp(t, url)
		good, bad := square(0, 0, 1), bowtie(0, 0)
		outside := square(0, 0, 1)
		outside.Rings = append(outside.Rings, square(5, 5, 1).Rings...)
		crossed := map[string]any{}
		if err := json.Unmarshal(must[[]byte](t)(postgis.GeoJSON(bad)), &crossed); err != nil {
			t.Fatal(err)
		}
		overlapping := postgis.NewGeometryCollection(postgis.NewPoint(1, 1), bowtie(-0.5, -0.5))

		for name, test := range map[string]struct {
			body map[string]any
			want map[string]string
		}{
			"valid":        {map[string]any{"area": good, "optional": munich, "text": postgis.WKT(good), "holes": []any{good, good}}, nil},
			"only an area": {map[string]any{"area": good}, nil},
			"null":         {map[string]any{"area": good, "optional": nil, "text": nil, "holes": nil}, nil},
			"crossed":      {map[string]any{"area": bad}, map[string]string{"area": "The area field must be a valid shape: self-intersection at 0.5 0.5."}},
			"hole outside": {map[string]any{"area": outside}, map[string]string{"area": "The area field must be a valid shape: hole lies outside shell at 5 5."}},
			"other fields": {map[string]any{"area": good, "optional": overlapping, "text": postgis.WKT(bad), "holes": []any{good, bad}}, map[string]string{
				"optional": "Fix the outline (self-intersection at 0 0).",
				"text":     "The text field must be a valid shape: self-intersection at 0.5 0.5.",
				"holes.1":  "The holes.1 field must be a valid shape: self-intersection at 0.5 0.5.",
			}},
			// The input's own rule reports these, once.
			"another type":           {map[string]any{"area": munich}, map[string]string{"area.type": "The area.type field must be a GeoJSON Polygon."}},
			"missing":                {map[string]any{}, map[string]string{"area.type": "The area.type field must be a GeoJSON Polygon."}},
			"a type that isn't text": {map[string]any{"area": map[string]any{"type": 5, "coordinates": crossed["coordinates"]}}, map[string]string{"area.type": "The area.type field must be a string."}},
			"other capitals":         {map[string]any{"area": map[string]any{"Type": "Polygon", "Coordinates": crossed["coordinates"]}}, map[string]string{"area.type": "The area.type field must be a GeoJSON Polygon."}},
			// A list past its limit isn't checked item by item.
			"too many": {map[string]any{"area": good, "holes": []any{bad, bad, bad}}, map[string]string{"holes": "The holes field must not have more than 2 items."}},
		} {
			res := client.PostJSON("/api/areas", test.body)
			if test.want == nil {
				if res.Status != http.StatusNoContent {
					t.Errorf("%s: answered %d: %s", name, res.Status, res.Body)
				}
				continue
			}
			var got struct {
				Errors map[string][]string `json:"errors"`
			}
			if err := json.Unmarshal([]byte(res.Body), &got); err != nil || res.Status != http.StatusUnprocessableEntity {
				t.Errorf("%s: answered %d: %s (%v)", name, res.Status, res.Body, err)
				continue
			}
			want := map[string][]string{}
			for field, message := range test.want {
				want[field] = []string{message}
			}
			if !reflect.DeepEqual(got.Errors, want) {
				t.Errorf("%s: the errors are %q, want %q", name, got.Errors, want)
			}
		}
	})
}

func TestOutputsTakeModelQueriesAndOtherShapes(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		// A polygon that reaches the pole, which Web Mercator doesn't.
		world := postgis.NewPolygon(postgis.Ring(postgis.XYCoords([][2]float64{{-180, -90}, {180, -90}, {180, -60}, {-180, -60}})...))
		if err := model.Create(ctx, &Place{Name: `it's "south"`, Location: postgis.NewGeography(berlin), Entrance: berlin, Footprint: &world}); err != nil {
			t.Fatal(err)
		}

		tile, err := postgis.TileLayer{Name: "areas", Geometry: "footprint", Properties: []string{"name"}, Buffer: -1}.
			Render(ctx, postgis.Select(model.Query[Place]()), 0, 0, 0)
		if err != nil || !strings.Contains(string(tile), "south") {
			t.Errorf("the tile of a polar area is %q (%v)", tile, err)
		}

		// Columns in other SRIDs, one of which the map doesn't use.
		for _, srid := range []int{postgis.WebMercator, 25833, 4269} {
			source := db.Table("places").SelectRaw("name, ST_Transform(entrance, ?::int) as shape", srid)
			tile, err := postgis.TileLayer{Name: "points", Geometry: "shape", Properties: []string{"name"}, SRID: srid}.Render(ctx, source, 6, 34, 20)
			if err != nil || !strings.Contains(string(tile), "south") {
				t.Errorf("the tile of an SRID %d column is %q (%v)", srid, tile, err)
			}
			collection, err := postgis.FeatureCollection{Geometry: "shape", Precision: 3}.Render(ctx, source)
			if err != nil || !strings.Contains(string(collection), "[13.405,52.52]") {
				t.Errorf("the collection of an SRID %d column is %s (%v)", srid, collection, err)
			}
		}

		// NAD 83 is in degrees too, so a shape can reach its pole.
		polar := db.Table("places").SelectRaw("name, ST_Transform(footprint, 4269) as shape")
		if tile, err := (postgis.TileLayer{Name: "areas", Geometry: "shape", Properties: []string{"name"}, SRID: 4269}).Render(ctx, polar, 1, 0, 1); err != nil || !strings.Contains(string(tile), "south") {
			t.Errorf("the tile of a polar area in NAD 83 is %q (%v)", tile, err)
		}

		named, err := postgis.FeatureCollection{Geometry: "entrance", Properties: []string{"id", "properties"}}.
			Render(ctx, db.Table("places").SelectRaw("id, entrance, 'x' as properties"))
		if err != nil || !strings.Contains(string(named), `"properties":"x"`) || !strings.Contains(string(named), `"id":`) {
			t.Errorf("a property named properties gives %s (%v)", named, err)
		}

		collection := must[[]byte](t)(func() ([]byte, error) {
			return postgis.FeatureCollection{Geometry: "footprint"}.Render(ctx, postgis.Select(model.Query[Place]()).Limit(5))
		}())
		if !strings.Contains(string(collection), `"properties" : {}`) || !strings.Contains(string(collection), `"Polygon"`) || strings.Contains(string(collection), "south") {
			t.Errorf("the collection is %s", collection)
		}
	})
}

func TestTilesHoldAMaximumOfFeatures(t *testing.T) {
	eachServer(t, func(t *testing.T, url string) {
		ctx := newApp(t, url).Context()
		// 10,005 places in Berlin, then as many in Samoa, which other tiles have.
		if _, err := db.Exec(ctx, `insert into places (name, location, entrance)
			select 'place-' || i, g::geography, g from (select i, case when i <= 10005 then ST_Point(13.405, 52.52, 4326) else ST_Point(-172, -13.8, 4326) end as g
			from generate_series(1, 20010) as i) as s`); err != nil {
			t.Fatal(err)
		}
		places := db.Table("places")
		for name, test := range map[string]struct {
			max   int
			query *db.Query
			want  int
			has   []string
		}{
			"the default":        {0, places, 10_000, nil},
			"no maximum":         {-1, places, 10_005, nil},
			"a descending order": {2, places.OrderByDesc("id"), 2, []string{"place-10005", "place-10004"}},
			"an ascending order": {2, places.OrderBy("id"), 2, []string{"place-1", "place-2"}},
		} {
			tile, err := postgis.TileLayer{Name: "places", Geometry: "location", Properties: []string{"name"}, MaxFeatures: test.max}.Render(ctx, test.query, 4, 8, 5)
			// Each name is in the tile once.
			if got := strings.Count(string(tile), "place-"); err != nil || got != test.want {
				t.Errorf("with %s, the tile has %d places, not %d (%v)", name, got, test.want, err)
			}
			for _, place := range test.has {
				if !strings.Contains(string(tile), place) {
					t.Errorf("with %s, the tile doesn't have %s: %q", name, place, tile)
				}
			}
		}
	})
}
