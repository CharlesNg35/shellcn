package mysql

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestMySQLQuoteLiteralRoundTripsInBothModesIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_MYSQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_MYSQL_INTEGRATION=1 to run against MySQL or MariaDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sess, err := connect(ctx, plugin.ConnectConfig{Config: integrationConfig(ctx, t), Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)

	values := []string{`plain`, `o'brien`, `a\b`, `end\`, `\'; SELECT 1; --`, `ünï'\"`}
	for _, noBackslashEscapes := range []bool{false, true} {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatalf("conn: %v", err)
		}
		mode := "''"
		if noBackslashEscapes {
			mode = "'NO_BACKSLASH_ESCAPES'"
		}
		if _, err := conn.ExecContext(ctx, "SET SESSION sql_mode = "+mode); err != nil {
			t.Fatalf("set sql_mode: %v", err)
		}
		for _, v := range values {
			var got string
			if err := conn.QueryRowContext(ctx, "SELECT "+literalQuoter{noBackslashEscapes: noBackslashEscapes}.quote(v)).Scan(&got); err != nil {
				t.Fatalf("noBackslashEscapes=%v select %q: %v", noBackslashEscapes, v, err)
			}
			if got != v {
				t.Fatalf("noBackslashEscapes=%v: literal for %q read back as %q", noBackslashEscapes, v, got)
			}
		}
		_ = conn.Close()
	}
}
