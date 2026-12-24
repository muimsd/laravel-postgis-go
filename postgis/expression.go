package postgis

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Shape is something a query compares or measures with: a geometry such as a
// [Point], a [Geography], or an [Expression] such as a [Col] of another table.
//
// A geometry's coordinates are always bound to the query as a parameter.
type Shape interface {
	shape() operand
}

// Operand is the first argument of a function in a query: the name of a column,
// or an [Expression]:
//
//	postgis.Area("footprint")
//	postgis.Area(postgis.Transform("footprint", 25833))
//
// In a model query, a column is checked against the model's fields and
// qualified with its table, as in the builder's own methods. A name with
// another table, such as "zones.boundary", is used as it is.
type Operand interface {
	string | Expression
}

func operandOf[O Operand](o O) operand {
	if e, ok := any(o).(Expression); ok {
		return e.render
	}
	name := any(o).(string)

	return func(c *columns) rendered { return c.column(name) }
}

// operandOfShape returns s's operand. A nil pointer, such as a nullable field
// of a model that has no value, fails the query rather than match nothing.
func operandOfShape(s Shape) operand {
	if v := reflect.ValueOf(s); !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
		return func(*columns) rendered {
			return rendered{sql: raw("?::geometry", invalid{errors.New("postgis: the query was given a nil geometry: check for one before you run it")})}
		}
	}

	return s.shape()
}

// An Expression is SQL that a query selects, filters by, or passes to another
// function. Make one with [Col], [Literal], [Func], or a function such as
// [Distance].
type Expression struct {
	render operand
}

// Col returns a column as an expression, to compare one column with another:
//
//	// The zones that contain each place.
//	db.Table("places").
//		Join("zones", "zones.city_id", "=", "places.city_id").
//		Scope(postgis.Contains("zones.boundary", postgis.Col("places.location")).Where)
func Col(name string) Expression { return Expression{render: operandOf(name)} }

// Literal returns a geometry or geography value as an expression, for a
// function that takes one first:
//
//	postgis.Intersects("route", postgis.Buffer(postgis.Literal(home), 500))
func Literal(value Shape) Expression { return Expression{render: operandOfShape(value)} }

// Geometry casts the expression to a geometry, for a function that
// geographies don't have. A query that filters by a cast geography column
// needs an index on the cast, which [CreateBoundsIndex] makes.
func (e Expression) Geometry() Expression { return e.cast("geometry", geometryKind) }

// Geography casts the expression to a geography, to measure longitudes and
// latitudes in metres. A query that filters by a cast geometry column doesn't
// use the column's index.
func (e Expression) Geography() Expression { return e.cast("geography", geographyKind) }

func (e Expression) cast(name string, to kind) Expression {
	return Expression{render: func(c *columns) rendered {
		return rendered{sql: raw("(?)::"+name, e.render(c).sql), kind: to}
	}}
}

func (e Expression) shape() operand { return e.render }

// Predicate returns a boolean expression, such as a [Func] of ST_IsValid, as a
// condition.
func (e Expression) Predicate() Predicate {
	return Predicate{render: func(c *columns) db.Expr { return e.render(c).sql }}
}

// As names the expression, to select it into the field for the column name.
func (e Expression) As(name string) Computed { return Computed{expression: e, name: name} }

// Computed is a named [Expression] that a query selects.
type Computed struct {
	expression Expression
	name       string
}

func (e Computed) expr(c *columns) db.Expr {
	return raw("? as ?", e.expression.render(c).sql, alias(e.name))
}

// Select adds the value to the columns that a [db.Query] selects. Pass it to
// Scope:
//
//	db.Table("places").
//		Select("id", "name").
//		Scope(postgis.Distance("location", home).As("distance").Select)
func (e Computed) Select(q *db.Query) *db.Query {
	return q.SelectRaw("?", e.expr(columnsOf(q)))
}

// Select returns a query that reads a model's columns and the computed values,
// into a struct that embeds the model and has a field for each value:
//
//	type NearbyPlace struct {
//		models.Place
//		Distance float64 `json:"distance"`
//	}
//
//	places := model.Query[models.Place]().Scope(postgis.Nearest("location", home, 10).OrderBy)
//	nearby, err := postgis.
//		Select(places, postgis.Distance("location", home).As("distance")).
//		Get[NearbyPlace](ctx)
//
// Like the builder's own Select, it returns a [db.Query], which doesn't load
// the relationships that With names or use the connection from On.
func Select[T any](b *model.Builder[T], values ...Computed) *db.Query {
	fields := db.Fields(reflect.TypeFor[T]())
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Column
	}
	q := b.Select(names...)
	c := columnsOf(b)
	// The builder's Select reads the rows of a union from a subquery. Only its
	// unexported field says that it has one.
	if unioned := reflect.ValueOf(b).Elem().FieldByName("unioned"); unioned.Kind() == reflect.Bool {
		c.unqualified = unioned.Bool()
	}
	for _, value := range values {
		q = q.SelectRaw("?", value.expr(c))
	}

	return q
}

// forms are the types that a PostGIS function takes.
type forms uint8

const (
	// either takes geometries or geographies.
	either forms = iota
	// geometries takes only geometries.
	geometries
)

// checkForm panics when a function that takes only geometries is given a
// geography, naming what to write instead. PostgreSQL would say that the
// function doesn't exist.
func (f forms) checkForm(fn string, args ...rendered) {
	for _, arg := range args {
		if f != geometries || arg.kind != geographyKind {
			continue
		}
		if arg.column != "" {
			panic(fmt.Sprintf("postgis: %s takes geometries, but %s is a geography: cast it with postgis.Col(%q).Geometry()", fn, arg.describe(), arg.column))
		}
		panic(fmt.Sprintf("postgis: %s takes geometries, but it was given a geography: pass the geometry in its V field", fn))
	}
}

// measure returns a call of fn with o and the bound args, each cast to its
// type. The result is of kind result, or of o's own kind when that's unknown.
func measure[O Operand](fn string, f forms, result kind, o O, casts string, args ...any) Expression {
	of := operandOf(o)

	return Expression{render: func(c *columns) rendered {
		r := of(c)
		f.checkForm(fn, r)
		out := rendered{sql: raw(fn+"(?"+casts+")", append([]any{r.sql}, args...)...), kind: result}
		if out.kind == unknownKind {
			out.kind = r.kind
		}
		return out
	}}
}

// Distance returns the shortest distance between two shapes: in metres for
// geographies, and in the units of the SRID for geometries, which are degrees
// for [WGS84]. To filter by distance, use [DWithin], which uses an index.
func Distance[O Operand](o O, to Shape) Expression {
	from, other := operandOf(o), operandOfShape(to)

	return Expression{render: func(c *columns) rendered {
		return rendered{sql: raw("ST_Distance(?, ?)", from(c).sql, other(c).sql)}
	}}
}

// Length returns the length of a line: in metres for a geography, and in the
// units of the SRID for a geometry. The length of an area is 0: use
// [Perimeter].
func Length[O Operand](o O) Expression { return measure("ST_Length", either, unknownKind, o, "") }

// Area returns the size of an area: in square metres for a geography, and in
// the square of the SRID's units for a geometry.
func Area[O Operand](o O) Expression { return measure("ST_Area", either, unknownKind, o, "") }

// Perimeter returns the length around an area, in the units of [Length].
func Perimeter[O Operand](o O) Expression {
	return measure("ST_Perimeter", either, unknownKind, o, "")
}

// Transform converts a geometry's coordinates to another SRID, such as
// [WebMercator]. A geography is always in longitudes and latitudes, so cast it
// first.
func Transform[O Operand](o O, srid int) Expression {
	return measure("ST_Transform", geometries, geometryKind, o, ", ?::int", srid)
}

// Buffer returns the area within radius of a shape: in metres for a geography,
// and in the units of the SRID for a geometry. To find rows near a shape, use
// [DWithin], which is faster and exact.
func Buffer[O Operand](o O, radius float64) Expression {
	return measure("ST_Buffer", either, unknownKind, o, ", ?::float8", radius)
}

// Centroid returns the center of mass of a shape, which may be outside it.
func Centroid[O Operand](o O) Expression {
	return measure("ST_Centroid", either, unknownKind, o, "")
}

// Simplify returns a geometry with fewer positions, none of them further from
// the original than tolerance, in the units of the SRID. A small area may
// collapse to NULL, which needs a pointer field.
func Simplify[O Operand](o O, tolerance float64) Expression {
	return measure("ST_Simplify", geometries, geometryKind, o, ", ?::float8", tolerance)
}

var functionName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)

// Func returns a call of any SQL function, for the many that this package has
// no method for:
//
//	postgis.Func("ST_HausdorffDistance", postgis.Col("path"), route).As("deviation")
//	postgis.Func("ST_IsValid", postgis.Col("footprint")).Predicate()
//
// An argument that is a geometry, a [Geography], or an [Expression] is written
// as it is elsewhere in this package. Any other value is bound as a parameter,
// strings included, so name a column with [Col]. PostgreSQL works out a
// parameter's type from the function, and [go.laravel.com/db.Raw] gives it one
// when it can't, as in db.Raw("?::int", n).
//
// The name is part of the SQL, so it must be a plain name, and Func panics when
// it isn't. Never take it from user input.
func Func(name string, args ...any) Expression {
	if !functionName.MatchString(name) {
		panic(fmt.Sprintf("postgis: %q isn't the name of a function", name))
	}

	return Expression{render: func(c *columns) rendered {
		list := ""
		values := make([]any, len(args))
		for i, arg := range args {
			if i > 0 {
				list += ", "
			}
			list += "?"
			values[i] = arg
			if s, ok := arg.(Shape); ok {
				values[i] = operandOfShape(s)(c).sql
			}
		}
		return rendered{sql: raw(name+"("+list+")", values...)}
	}}
}
