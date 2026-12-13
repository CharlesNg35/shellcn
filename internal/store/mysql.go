package store

import (
	"fmt"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

const (
	// mysqlKeyChars is InnoDB's 3072-byte key limit in utf8mb4 characters.
	mysqlKeyChars = 3072 / 4
	// mysqlKeyColumnChars is the most one key column gets: GORM's own choice
	// for an indexed string on MySQL.
	mysqlKeyColumnChars = 191
)

// keyedMySQL gives every unsized string that sits in a key a bounded varchar
// on MySQL only. MySQL cannot index TEXT without a prefix and caps a key at
// 3072 bytes, while Postgres and SQLite keep their unbounded text columns.
type keyedMySQL struct {
	*mysql.Dialector
}

func newMySQLDialector(dsn string) gorm.Dialector {
	return keyedMySQL{mysql.Open(dsn).(*mysql.Dialector)}
}

func (d keyedMySQL) Migrator(db *gorm.DB) gorm.Migrator {
	m := d.Dialector.Migrator(db).(mysql.Migrator)
	m.Migrator.Dialector = d
	return m
}

func (d keyedMySQL) DataTypeOf(field *schema.Field) string {
	if field.DataType == schema.String && field.Size == 0 {
		if chars := keyColumnChars(field); chars > 0 {
			return fmt.Sprintf("varchar(%d)", chars)
		}
	}
	return d.Dialector.DataTypeOf(field)
}

// keyColumnChars is the length a key column gets so the widest key it belongs
// to fits, or 0 when the field is in no key.
func keyColumnChars(field *schema.Field) int {
	if field.Schema == nil {
		return 0
	}
	widest := 0
	if field.PrimaryKey {
		widest = len(field.Schema.PrimaryFields)
	}
	for _, idx := range field.Schema.ParseIndexes() {
		for _, opt := range idx.Fields {
			if opt.Field == field || opt.DBName == field.DBName {
				widest = max(widest, len(idx.Fields))
			}
		}
	}
	if widest == 0 {
		return 0
	}
	return min(mysqlKeyColumnChars, mysqlKeyChars/widest)
}
