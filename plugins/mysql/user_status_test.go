package mysql

import (
	"strings"
	"testing"
)

func TestUserStatusReadsMariaDBLockFromGlobalPriv(t *testing.T) {
	mysql8 := userStatusFor(map[string]bool{"user.account_locked": true, "user.password_expired": true, "user.password_lifetime": true})
	if mysql8.from != "mysql.user u" || !strings.Contains(mysql8.columns, "u.account_locked = 'Y' AS locked") {
		t.Fatalf("MySQL reads mysql.user: %+v", mysql8)
	}

	maria := userStatusFor(map[string]bool{"user.password_expired": true, "user.password_lifetime": true, "global_priv.priv": true})
	if !strings.Contains(maria.from, "LEFT JOIN mysql.global_priv g") {
		t.Fatalf("MariaDB must join global_priv: %+v", maria)
	}
	for _, want := range []string{"JSON_VALUE(g.Priv, '$.account_locked')", "NULLIF(CAST(JSON_VALUE(g.Priv, '$.password_lifetime') AS SIGNED), -1)", "u.password_expired = 'Y'"} {
		if !strings.Contains(maria.columns, want) {
			t.Fatalf("MariaDB status lacks %s: %s", want, maria.columns)
		}
	}

	unknown := userStatusFor(map[string]bool{})
	if unknown.columns != "NULL AS locked, NULL AS password_expired, NULL AS password_lifetime" {
		t.Fatalf("a server without the columns reports them unknown: %s", unknown.columns)
	}
}
