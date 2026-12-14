package store

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm/schema"

	"github.com/charlesng35/shellcn/internal/models"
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

func TestMySQLDSNForcesStrictMode(t *testing.T) {
	got, replaced, err := strictMySQLDSN("u:p@tcp(db:3306)/shellcn?parseTime=true&SQL_MODE=%27ANSI_QUOTES%27")
	if err != nil {
		t.Fatal(err)
	}
	if replaced != "'ANSI_QUOTES'" {
		t.Fatalf("the replaced sql_mode must be reported, got %q", replaced)
	}
	if strings.Contains(strings.ToUpper(got), "SQL_MODE=%27ANSI") {
		t.Fatalf("the upper-case key must not survive to run after ours: %s", got)
	}
	if _, again, _ := strictMySQLDSN(got); again != "" {
		t.Fatalf("an already strict DSN reports nothing replaced, got %q", again)
	}
	cfg, err := mysqldriver.ParseDSN(got)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Params["sql_mode"] != mysqlSQLMode || !cfg.ParseTime || cfg.DBName != "shellcn" || cfg.Addr != "db:3306" {
		t.Fatalf("strict DSN lost or kept the wrong settings: %s", got)
	}
	if _, _, err := strictMySQLDSN("not a dsn"); err == nil {
		t.Fatal("an invalid DSN must fail")
	}
}

// The limits the services enforce must fit the columns MySQL gets, or a value
// they accept would be refused there alone.
func TestModelLimitsFitTheMySQLKeyColumns(t *testing.T) {
	cache := &sync.Map{}
	check := func(model any, column string, limit int) {
		t.Helper()
		sch, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		f := sch.LookUpField(column)
		if f == nil {
			t.Fatalf("%s has no column %s", sch.Table, column)
		}
		if got := keyColumnChars(f); got < limit {
			t.Errorf("%s.%s holds %d characters, below the %d the services accept", sch.Table, column, got, limit)
		}
	}
	check(&models.User{}, "username", models.MaxUsernameLength)
	check(&models.Invitation{}, "email", models.MaxInvitationEmailLength)
	for _, c := range []string{"collection", "plugin", "connection_id", "owner_id", "item_key"} {
		check(&models.PluginStorageItem{}, c, models.MaxPluginStorageScopeLength)
	}
}
