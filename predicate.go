package postgis

import (
	"fmt"

	"go.laravel.com/db"
)

// whereable is a *db.Query or a *model.Builder.
type whereable[Q any] interface {
	WhereRaw(sql string, args ...any) Q
}

// orderable is a *db.Query or a *model.Builder.
type orderable[Q any] interface {
	OrderByRaw(sql string, args ...any) Q
	Limit(n int) Q
}

// A Predicate is a condition on a query's rows. Pass its Where method to the
// query's Scope, or to its WhereGroup or OrWhereGroup:
//
//	places, err := model.Query[models.Place]().
//		WhereEq("open", true).
//		Scope(postgis.DWithin("location", home, 500).Where).
//		Get(ctx)
//
// Where panics when a model has no such column, as the builder's own methods
// do.
type Predicate struct {
	render func(*columns) db.Expr
}

// Where adds the condition to a query, which is a [db.Query] or a
// [go.laravel.com/model.Builder].
func (p Predicate) Where[Q whereable[Q]](q Q) Q {
	return q.WhereRaw("?", p.render(columnsOf(q)))
}

// And returns a condition that holds when both do.
func (p Predicate) And(other Predicate) Predicate { return p.join("and", other) }

// Or returns a condition that holds when either does.
func (p Predicate) Or(other Predicate) Predicate { return p.join("or", other) }

func (p Predicate) join(operator string, other Predicate) Predicate {
	return Predicate{render: func(c *columns) db.Expr {
		return raw("(? "+operator+" ?)", p.render(c), other.render(c))
	}}
}

// Not returns a condition that holds when p doesn't. Neither holds for a NULL
// column. A query can't use a spatial index for it.
func Not(p Predicate) Predicate {
	return Predicate{render: func(c *columns) db.Expr { return raw("(not ?)", p.render(c)) }}
}

func compare[O Operand](fn string, f forms, o O, with Shape, casts string, args ...any) Predicate {
	left, right := operandOf(o), operandOfShape(with)

	return Predicate{render: func(c *columns) db.Expr {
		l, r := left(c), right(c)
		f.checkForm(fn, l, r)
		checkIndex(fn, l, r)
		return raw(fn+"(?, ?"+casts+")", append([]any{l.sql, r.sql}, args...)...)
	}}
}

// checkIndex panics when a model's geometry column is compared with a
// geography. PostgreSQL casts the column to a geography for that, so it reads
// the whole table instead of using the column's index, without saying so.
func checkIndex(fn string, l, r rendered) {
	if r.column != "" {
		l, r = r, l
	}
	if l.column == "" || l.kind != geometryKind || r.column != "" || r.kind != geographyKind {
		return
	}
	panic(fmt.Sprintf("postgis: %s would compare %s, a geometry, with a geography, which casts every row and skips the column's index: "+
		"pass a geometry, such as the geography's V, or accept the scan with postgis.Col(%q).Geography()", fn, l.describe(), l.column))
}

// DWithin matches shapes within distance of another: in metres for
// geographies, and in the units of the SRID for geometries, which are degrees
// for [WGS84]:
//
//	home := postgis.NewGeography(postgis.NewPoint(13.405, 52.52))
//	query.Scope(postgis.DWithin("location", home, 500).Where)
//
// It uses a spatial index, which a comparison of [Distance] can't.
func DWithin[O Operand](o O, of Shape, distance float64) Predicate {
	return compare("ST_DWithin", either, o, of, ", ?::float8", distance)
}

// Intersects matches shapes that share any position with another.
func Intersects[O Operand](o O, with Shape) Predicate {
	return compare("ST_Intersects", either, o, with, "")
}

// Covers matches shapes that have no part of another outside them. Unlike
// [Contains], it takes geographies, and an area covers its own edge.
func Covers[O Operand](o O, other Shape) Predicate {
	return compare("ST_Covers", either, o, other, "")
}

// CoveredBy matches shapes that have no part outside another. It is [Covers]
// the other way around.
func CoveredBy[O Operand](o O, other Shape) Predicate {
	return compare("ST_CoveredBy", either, o, other, "")
}

// Contains matches geometries that have no part of another outside them, and
// some of it inside. An area doesn't contain a point on its edge, which
// [Covers] matches.
func Contains[O Operand](o O, other Shape) Predicate {
	return compare("ST_Contains", geometries, o, other, "")
}

// Within matches geometries that another [Contains].
func Within[O Operand](o O, other Shape) Predicate {
	return compare("ST_Within", geometries, o, other, "")
}

// Touches matches geometries that meet another only at their edges.
func Touches[O Operand](o O, other Shape) Predicate {
	return compare("ST_Touches", geometries, o, other, "")
}

// Crosses matches geometries that pass through another, as a road does a
// border.
func Crosses[O Operand](o O, other Shape) Predicate {
	return compare("ST_Crosses", geometries, o, other, "")
}

// Overlaps matches geometries that share some but not all of their space with
// another of the same dimension, as two areas do.
func Overlaps[O Operand](o O, other Shape) Predicate {
	return compare("ST_Overlaps", geometries, o, other, "")
}

// Equals matches geometries that cover the same space as another, whatever
// order their positions are in. PostGIS refuses it for a column that has a
// BRIN index.
func Equals[O Operand](o O, other Shape) Predicate {
	return compare("ST_Equals", geometries, o, other, "")
}

// Disjoint matches geometries that share no position with another. It can't
// use a spatial index, so it reads every row that the rest of the query leaves.
func Disjoint[O Operand](o O, other Shape) Predicate {
	return compare("ST_Disjoint", geometries, o, other, "")
}

// An Order sorts a query's rows by distance. Pass its OrderBy method to the
// query's Scope.
type Order struct {
	render func(*columns) db.Expr
	limit  int
}

// OrderBy adds the order to a query, which is a [db.Query] or a
// [go.laravel.com/model.Builder].
func (o Order) OrderBy[Q orderable[Q]](q Q) Q {
	q = q.OrderByRaw("?", o.render(columnsOf(q)))
	if o.limit > 0 {
		q = q.Limit(o.limit)
	}

	return q
}

// ByDistance sorts rows from the nearest to a shape to the furthest. With a
// limit, it reads them from a GiST or SP-GiST index in that order:
//
//	query.Scope(postgis.ByDistance("location", home).OrderBy).Paginate(r, r.Page(15))
//
// CursorPaginate can't follow this order, since it takes only columns.
func ByDistance[O Operand](o O, from Shape) Order {
	left, right := operandOf(o), operandOfShape(from)

	return Order{render: func(c *columns) db.Expr {
		l, r := left(c), right(c)
		checkIndex("ordering by distance", l, r)
		return raw("? <-> ?", l.sql, r.sql)
	}}
}

// Nearest reads the n rows nearest to a shape, nearest first. It panics unless
// n is positive.
func Nearest[O Operand](o O, to Shape, n int) Order {
	if n < 1 {
		panic(fmt.Sprintf("postgis: Nearest reads at least one row, not %d", n))
	}
	order := ByDistance(o, to)
	order.limit = n

	return order
}
