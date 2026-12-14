package store

import (
	"fmt"
	"reflect"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/charlesng35/shellcn/internal/models"
)

// registerKeyLengthCheck refuses a write whose key-column string is longer
// than the column MySQL gives it, on every backend: the client gets a 400 the
// same everywhere instead of a 500 from MySQL alone. An update only checks the
// columns it writes, and lets a row created before the limit keep its value.
func registerKeyLengthCheck(db *gorm.DB) error {
	if err := db.Callback().Create().Before("gorm:create").Register("shellcn:key_lengths", func(db *gorm.DB) { checkKeyLengths(db, false) }); err != nil {
		return err
	}
	return db.Callback().Update().Before("gorm:update").Register("shellcn:key_lengths", func(db *gorm.DB) { checkKeyLengths(db, true) })
}

type keyLengthCheck struct {
	db     *gorm.DB
	update bool
	// target holds the primary key of the row an update writes, when known.
	target reflect.Value
}

func checkKeyLengths(db *gorm.DB, update bool) {
	stmt := db.Statement
	if stmt.Schema == nil {
		return
	}
	c := keyLengthCheck{db: db, update: update, target: reflect.Indirect(stmt.ReflectValue)}
	if values, ok := stmt.Dest.(map[string]any); ok {
		for column, v := range values {
			if f := stmt.Schema.LookUpField(column); f != nil {
				c.check(f, v)
			}
		}
		return
	}
	c.in(stmt.ReflectValue)
	if stmt.Dest != nil {
		c.in(reflect.ValueOf(stmt.Dest))
	}
}

func (c keyLengthCheck) in(value reflect.Value) {
	rv := reflect.Indirect(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			c.in(rv.Index(i))
		}
	case reflect.Struct:
		if rv.Type() != c.db.Statement.Schema.ModelType {
			return
		}
		if c.update {
			c.target = rv
		}
		c.of(rv)
	}
}

func (c keyLengthCheck) of(rv reflect.Value) {
	stmt := c.db.Statement
	columns, restricted := stmt.SelectAndOmitColumns(!c.update, c.update)
	for _, f := range stmt.Schema.Fields {
		if f.DataType != schema.String || f.Size != 0 {
			continue
		}
		if selected, named := columns[f.DBName]; (named && !selected) || (!named && restricted) {
			continue
		}
		if v, zero := f.ValueOf(stmt.Context, rv); !zero {
			c.check(f, v)
		}
	}
}

func (c keyLengthCheck) check(f *schema.Field, value any) {
	if c.db.Error != nil {
		return
	}
	v := reflect.Indirect(reflect.ValueOf(value))
	if !v.IsValid() || v.Kind() != reflect.String {
		return
	}
	limit := keyColumnChars(f)
	if limit <= 0 || utf8.RuneCountInString(v.String()) <= limit {
		return
	}
	if c.update && c.unchanged(f, v.String()) {
		return
	}
	_ = c.db.AddError(fmt.Errorf("%w: %s is longer than %d characters", models.ErrInvalidInput, f.DBName, limit))
}

// unchanged reports whether an update writes back the value its row already
// stores, as saving a row created before the limit does.
func (c keyLengthCheck) unchanged(f *schema.Field, value string) bool {
	stmt := c.db.Statement
	if !c.target.IsValid() || c.target.Kind() != reflect.Struct || len(stmt.Schema.PrimaryFields) == 0 {
		return false
	}
	q := c.db.Session(&gorm.Session{NewDB: true, Context: stmt.Context}).Table(stmt.Table)
	for _, pk := range stmt.Schema.PrimaryFields {
		key, zero := pk.ValueOf(stmt.Context, c.target)
		if zero {
			return false
		}
		q = q.Where(c.db.Statement.Quote(pk.DBName)+" = ?", key)
	}
	var stored []string
	if err := q.Limit(1).Pluck(f.DBName, &stored).Error; err != nil || len(stored) != 1 {
		return false
	}
	return stored[0] == value
}
