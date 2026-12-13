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
// same everywhere instead of a 500 from MySQL alone.
func registerKeyLengthCheck(db *gorm.DB) error {
	if err := db.Callback().Create().Before("gorm:create").Register("shellcn:key_lengths", checkKeyLengths); err != nil {
		return err
	}
	return db.Callback().Update().Before("gorm:update").Register("shellcn:key_lengths", checkKeyLengths)
}

func checkKeyLengths(db *gorm.DB) {
	stmt := db.Statement
	if stmt.Schema == nil {
		return
	}
	if values, ok := stmt.Dest.(map[string]any); ok {
		for column, v := range values {
			if f := stmt.Schema.LookUpField(column); f != nil {
				addKeyLengthError(db, f, v)
			}
		}
		return
	}
	checkKeyLengthsIn(db, stmt.ReflectValue)
	if stmt.Dest != nil {
		checkKeyLengthsIn(db, reflect.ValueOf(stmt.Dest))
	}
}

func checkKeyLengthsIn(db *gorm.DB, value reflect.Value) {
	rv := reflect.Indirect(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			checkKeyLengthsIn(db, rv.Index(i))
		}
	case reflect.Struct:
		if rv.Type() == db.Statement.Schema.ModelType {
			checkKeyLengthsOf(db, rv)
		}
	}
}

func checkKeyLengthsOf(db *gorm.DB, rv reflect.Value) {
	for _, f := range db.Statement.Schema.Fields {
		if f.DataType != schema.String || f.Size != 0 {
			continue
		}
		if v, zero := f.ValueOf(db.Statement.Context, rv); !zero {
			addKeyLengthError(db, f, v)
		}
	}
}

func addKeyLengthError(db *gorm.DB, f *schema.Field, value any) {
	if db.Error != nil {
		return
	}
	v := reflect.Indirect(reflect.ValueOf(value))
	if !v.IsValid() || v.Kind() != reflect.String {
		return
	}
	limit := keyColumnChars(f)
	if limit > 0 && utf8.RuneCountInString(v.String()) > limit {
		_ = db.AddError(fmt.Errorf("%w: %s is longer than %d characters", models.ErrInvalidInput, f.DBName, limit))
	}
}
