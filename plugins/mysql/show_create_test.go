package mysql

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestShowCreateTerminated(t *testing.T) {
	for in, want := range map[string]string{
		"CREATE TABLE `t` (\n  `id` int\n) ENGINE=InnoDB": "CREATE TABLE `t` (\n  `id` int\n) ENGINE=InnoDB;",
		"CREATE VIEW v AS select 1;\n":                    "CREATE VIEW v AS select 1;",
		"-- hidden":                                       "-- hidden",
		"":                                                "",
	} {
		if got := terminated(in); got != want {
			t.Errorf("terminated(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShowCreateColumn(t *testing.T) {
	row := plugin.TableRow{"Procedure": "p", "Create Procedure": nil, "sql_mode": ""}
	if got, ok := createColumn(row, []string{"create procedure"}); !ok || got != "" {
		t.Fatalf("NULL body = %q, %v; want hidden", got, ok)
	}
	if _, ok := createColumn(plugin.TableRow{"Table": "t"}, []string{"Create Table"}); ok {
		t.Fatal("missing column must not be found")
	}
	if got, _ := createColumn(plugin.TableRow{"Create View": "CREATE VIEW v"}, []string{"Create Table", "Create View"}); got != "CREATE VIEW v" {
		t.Fatalf("view fallback = %q", got)
	}
}
