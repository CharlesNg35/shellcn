package mysql

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestServerRefusalsMapToForbiddenWithTheReason(t *testing.T) {
	for _, code := range []uint16{errNotThreadOwner, errSpecificAccessDenied, errTableAccessDenied} {
		raw := &mysqldriver.MySQLError{Number: code, Message: fmt.Sprintf("refused %d", code)}
		err := mysqlErr(raw)
		if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(err.Error(), raw.Message) {
			t.Fatalf("code %d = %v, want forbidden carrying the server's reason", code, err)
		}
	}
	if err := mysqlErr(&mysqldriver.MySQLError{Number: 2013, Message: "lost"}); !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("a connection error should stay unavailable, got %v", err)
	}
}

func TestProcessQueryOmitsInnoDBTrxWithoutProcess(t *testing.T) {
	with := processQuery("performance_schema.processlist", true, "")
	without := processQuery("information_schema.PROCESSLIST", false, " WHERE p.ID = ?")
	if !strings.Contains(with, "INNODB_TRX") || !strings.Contains(with, "FROM performance_schema.processlist p") {
		t.Fatalf("full query = %s", with)
	}
	if strings.Contains(without, "INNODB_TRX") || !strings.Contains(without, "NULL AS trx_seconds") || !strings.HasSuffix(without, " WHERE p.ID = ?") {
		t.Fatalf("query without PROCESS = %s", without)
	}
}
