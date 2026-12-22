package postgis

import (
	"database/sql/driver"
	"reflect"
	"strings"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// kind says whether SQL is a geometry or a geography, as far as Go knows.
type kind uint8

const (
	unknownKind kind = iota
	geometryKind
	geographyKind
)

// columns resolves the names in an expression for the query it's added to. A
// model's builder checks its column names and qualifies them with the table,
// but it doesn't look inside raw SQL, so this does the same for the SQL that
// this package writes.
type columns struct {
	// model is the model a builder reads, or nil for a [db.Query], whose
	// columns Go doesn't know.
	model *modelColumns
	// check panics as the builder does when the model has no such column.
	check func(name string)
	// unqualified leaves the table out of the model's columns, which the rows
	// of a union don't have.
	unqualified bool
}

type modelColumns struct {
	name, table string
	kinds       map[string]kind
}

// columnsOf returns the resolver for q, a *db.Query or a *model.Builder.
func columnsOf[Q any](q Q) *columns {
	m := modelOf(reflect.TypeFor[Q]())
	if m == nil {
		return &columns{}
	}
	builder := any(q).(interface{ Select(...string) *db.Query })

	return &columns{model: m, check: func(name string) { builder.Select(name) }}
}

// builderPkgPath is the package of [model.Builder], which modelOf recognizes
// by its name, because a type switch can't match every instance of a generic
// type.
var builderPkgPath = reflect.TypeFor[model.Builder[struct{}]]().PkgPath()

var modelTypes sync.Map // reflect.Type of a builder -> *modelColumns

// modelOf returns the columns of the model that a *model.Builder reads, or nil
// when t isn't one.
func modelOf(t reflect.Type) *modelColumns {
	if t.Kind() != reflect.Pointer || t.Elem().PkgPath() != builderPkgPath || !strings.HasPrefix(t.Elem().Name(), "Builder[") {
		return nil
	}
	if cached, ok := modelTypes.Load(t); ok {
		return cached.(*modelColumns)
	}
	first, ok := t.MethodByName("First")
	if !ok {
		return nil
	}
	record := first.Type.Out(0)

	m := &modelColumns{name: record.Name(), table: db.TableName(record.Name()), kinds: map[string]kind{}}
	// A model read through a relationship with a join row embeds the related
	// model, whose table it is.
	for i := range record.NumField() {
		if f := record.Field(i); f.Tag.Get("model") == "join" {
			for j := range record.NumField() {
				if related := record.Field(j); related.Anonymous && j != i {
					m.name, m.table = related.Type.Name(), db.TableName(related.Type.Name())
				}
			}
		}
	}
	if named, ok := reflect.New(record).Interface().(interface{ TableName() string }); ok {
		m.table = named.TableName()
	}
	for _, f := range db.Fields(record) {
		m.kinds[f.Column] = kindOf(record.FieldByIndex(f.Index).Type)
	}
	cached, _ := modelTypes.LoadOrStore(t, m)

	return cached.(*modelColumns)
}

var (
	geometryType  = reflect.TypeFor[Geometry]()
	geographyType = reflect.TypeFor[interface{ isGeography() }]()
)

// kindOf returns the kind of column that a field of type t holds.
func kindOf(t reflect.Type) kind {
	switch {
	case t.Implements(geographyType):
		return geographyKind
	case t.Implements(geometryType):
		return geometryKind
	}

	return unknownKind
}

// column returns the SQL of a column.
func (c *columns) column(name string) rendered {
	if c.model == nil {
		return rendered{sql: identifier(name), column: name}
	}
	table, column, qualified := strings.Cut(name, ".")
	if !qualified {
		table, column = c.model.table, name
	}
	if table != c.model.table {
		return rendered{sql: identifier(name), column: name}
	}
	c.check(name)

	from := identifier(table + "." + column)
	if c.unqualified {
		from = identifier(column)
	}

	return rendered{sql: from, kind: c.model.kinds[column], column: name, model: c.model.name}
}

// rendered is an operand's SQL.
type rendered struct {
	sql  db.Expr
	kind kind
	// column is the name of the column when the SQL is only that, and model
	// is the model it's from, if any.
	column, model string
}

// describe names a column in an error, such as "Place's area column".
func (r rendered) describe() string {
	if r.column == "" {
		return "a value"
	}
	if r.model == "" {
		return "the " + r.column + " column"
	}

	return r.model + "'s " + r.column + " column"
}

// An operand writes its SQL for a query.
type operand func(*columns) rendered

// raw is [db.Raw], for SQL that this package writes.
func raw(sql string, args ...any) db.Expr { return db.Raw(sql, args...) }

// identifier returns a quoted name, such as "places"."location".
func identifier(name string) db.Expr { return raw(db.Postgres.Quote(name)) }

// alias returns a quoted name that isn't split at a dot.
func alias(name string) db.Expr {
	return raw(`"` + strings.ReplaceAll(name, `"`, `""`) + `"`)
}

// invalid is a value that fails the query it's bound to, before the query
// reaches the database.
type invalid struct{ err error }

func (i invalid) Value() (driver.Value, error) { return nil, i.err }

// geometryOperand binds g as a geometry. Without the cast, PostgreSQL may take
// the value for text, or for a geography.
func geometryOperand(g Geometry) operand {
	return func(*columns) rendered { return rendered{sql: raw("?::geometry", g), kind: geometryKind} }
}
