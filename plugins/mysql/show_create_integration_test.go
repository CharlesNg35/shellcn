package mysql

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

func TestMySQLShowCreateIntegration(t *testing.T) {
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

	const database = "shellcn_ddl_it"
	for _, stmt := range []string{
		"DROP DATABASE IF EXISTS " + database,
		"CREATE DATABASE " + database,
		"CREATE TABLE " + database + ".owners (id bigint PRIMARY KEY)",
		"CREATE TABLE " + database + ".pets (id bigint AUTO_INCREMENT PRIMARY KEY, owner_id bigint, tag varchar(40) NOT NULL UNIQUE COMMENT 'Collar tag', KEY pets_owner (owner_id), CONSTRAINT pets_owner_fk FOREIGN KEY (owner_id) REFERENCES " + database + ".owners (id)) COMMENT='Pets'",
		"CREATE VIEW " + database + ".tags AS SELECT tag FROM " + database + ".pets",
		"CREATE PROCEDURE " + database + ".count_pets() BEGIN SELECT COUNT(*) FROM " + database + ".pets; END",
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}
	defer func() { _, _ = s.db.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+database) }()

	definition := func(fn func(*plugin.RequestContext) (any, error), params map[string]string) string {
		t.Helper()
		out, err := fn(plugin.NewRequestContext(ctx, plugin.User{}, s, params, nil, nil))
		if err != nil {
			t.Fatalf("definition %v: %v", params, err)
		}
		return fmt.Sprint(out.(plugin.TableRow)["definition"])
	}

	ddl := definition(tableDDL, map[string]string{"database": database, "table": "pets"})
	for _, want := range []string{"CREATE TABLE `pets`", "PRIMARY KEY (`id`)", "UNIQUE KEY `tag`", "KEY `pets_owner`", "CONSTRAINT `pets_owner_fk` FOREIGN KEY", "COMMENT 'Collar tag'", "COMMENT='Pets';"} {
		if !strings.Contains(ddl, want) {
			t.Errorf("table DDL lacks %q:\n%s", want, ddl)
		}
	}
	if view := definition(viewDefinition, map[string]string{"database": database, "table": "tags"}); !strings.Contains(view, "VIEW `"+database+"`.`tags` AS select") {
		t.Errorf("view definition = %q", view)
	}
	if proc := definition(routineDefinition, map[string]string{"id": database + ":PROCEDURE:count_pets"}); !strings.Contains(proc, "PROCEDURE `count_pets`()") {
		t.Errorf("routine definition = %q", proc)
	}
}
