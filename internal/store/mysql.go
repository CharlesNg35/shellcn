package store

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"

	mysqldriver "github.com/go-sql-driver/mysql"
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

// mysqlSQLMode makes an over-long or invalid value an error rather than a
// silent truncation, whatever the server's own default.
const mysqlSQLMode = "'STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION'"

func newMySQLDialector(dsn string) (gorm.Dialector, error) {
	strict, replaced, err := strictMySQLDSN(dsn)
	if err != nil {
		return nil, err
	}
	if replaced != "" {
		slog.Warn("store: the MySQL DSN's sql_mode is replaced so over-long values fail instead of being truncated",
			"configured", replaced, "used", mysqlSQLMode)
	}
	return keyedMySQL{mysql.Open(strict).(*mysql.Dialector)}, nil
}

// strictMySQLDSN returns dsn with the strict sql_mode, and the sql_mode it
// replaced, if the DSN set a different one under any spelling of the key.
func strictMySQLDSN(dsn string) (strict, replaced string, err error) {
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		return "", "", fmt.Errorf("mysql dsn: %w", err)
	}
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	for key, value := range cfg.Params {
		if strings.EqualFold(key, "sql_mode") {
			if value != mysqlSQLMode {
				replaced = value
			}
			delete(cfg.Params, key)
		}
	}
	cfg.Params["sql_mode"] = mysqlSQLMode
	return cfg.FormatDSN(), replaced, nil
}

// mysqlTableOptions gives every table a binary, no-pad collation, so keys and
// lookups compare exactly as on Postgres and SQLite: "Key" and "key", "é" and
// "e", "a" and "a " stay distinct.
func mysqlTableOptions(db *gorm.DB) string {
	collation := "utf8mb4_0900_bin"
	if d, ok := db.Dialector.(keyedMySQL); ok && strings.Contains(d.ServerVersion, "MariaDB") {
		collation = "utf8mb4_nopad_bin"
	}
	return "DEFAULT CHARSET=utf8mb4 COLLATE=" + collation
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
	if n, ok := keyColumnCache.Load(field); ok {
		return n.(int)
	}
	n := computeKeyColumnChars(field)
	keyColumnCache.Store(field, n)
	return n
}

// keyColumnCache holds the length per parsed field; GORM caches schemas, so
// the same field pointer comes back on every write.
var keyColumnCache sync.Map

func computeKeyColumnChars(field *schema.Field) int {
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
