package store

import (
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm/schema"
)

const (
	innodbMaxKeyBytes = 3072
	utf8mb4Bytes      = 4
	fixedColumnBytes  = 8
)

var varcharType = regexp.MustCompile(`^varchar\((\d+)\)$`)

// MySQL cannot index a TEXT column without a prefix length, and InnoDB caps a
// key at 3072 bytes, so every key column must map to a bounded type that fits.
func TestEveryKeyFitsMySQL(t *testing.T) {
	precision := 3
	dialector := keyedMySQL{mysql.New(mysql.Config{DefaultDatetimePrecision: &precision}).(*mysql.Dialector)}
	cache := &sync.Map{}
	for _, model := range allModels() {
		sch, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		keys := map[string][]*schema.Field{"primary key": sch.PrimaryFields}
		for _, idx := range sch.ParseIndexes() {
			for _, opt := range idx.Fields {
				keys[idx.Name] = append(keys[idx.Name], opt.Field)
			}
		}
		for name, fields := range keys {
			total := 0
			for _, f := range fields {
				n, err := keyBytes(dialector.DataTypeOf(f))
				if err != nil {
					t.Errorf("%s %s: column %s: %v", sch.Table, name, f.DBName, err)
					continue
				}
				total += n
			}
			if total > innodbMaxKeyBytes {
				t.Errorf("%s %s: %d bytes, over the %d-byte InnoDB key limit", sch.Table, name, total, innodbMaxKeyBytes)
			}
		}
	}
}

func keyBytes(columnType string) (int, error) {
	if m := varcharType.FindStringSubmatch(columnType); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n * utf8mb4Bytes, nil
	}
	switch columnType {
	case "longtext", "mediumtext", "text", "longblob", "mediumblob", "blob":
		return 0, fmt.Errorf("%s cannot be indexed without a length; give the field a size", columnType)
	}
	return fixedColumnBytes, nil
}
