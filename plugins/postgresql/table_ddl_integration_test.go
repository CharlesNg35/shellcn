package postgresql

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

func TestTableDDLIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	sess, err := connect(ctx, plugin.ConnectConfig{Config: integrationConfig(ctx, t), Net: plugintest.DirectTransport()})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	pool, err := s.poolFor(ctx, "")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	if _, err := pool.Exec(ctx, `
DROP SCHEMA IF EXISTS ddl_it CASCADE;
CREATE SCHEMA ddl_it;
CREATE TABLE ddl_it.owners (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY);
CREATE TABLE ddl_it.pets (
  id bigserial PRIMARY KEY,
  owner_id bigint REFERENCES ddl_it.owners(id) ON DELETE CASCADE,
  tag text NOT NULL UNIQUE,
  weight numeric(6,2) DEFAULT 0 CHECK (weight >= 0),
  heavy boolean GENERATED ALWAYS AS (weight > 50) STORED
);
CREATE INDEX pets_weight_idx ON ddl_it.pets (weight);
COMMENT ON TABLE ddl_it.pets IS 'Pets it''s';
COMMENT ON COLUMN ddl_it.pets.tag IS 'Collar tag';
CREATE VIEW ddl_it.heavy_pets AS SELECT id FROM ddl_it.pets WHERE heavy;
`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	defer func() { _, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS ddl_it CASCADE`) }()

	rc := plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "ddl_it", "table": "pets"}, nil, nil)
	out, err := tableDDL(rc)
	if err != nil {
		t.Fatalf("table ddl: %v", err)
	}
	ddl := fmt.Sprint(out.(plugin.TableRow)["definition"])
	for _, want := range []string{
		`CREATE TABLE "ddl_it"."pets" (`,
		`"id" bigserial NOT NULL`,
		`"tag" text NOT NULL`,
		`"weight" numeric(6,2) DEFAULT 0`,
		`"heavy" boolean GENERATED ALWAYS AS ((weight > (50)::numeric)) STORED`,
		`CONSTRAINT "pets_pkey" PRIMARY KEY (id)`,
		`CONSTRAINT "pets_tag_key" UNIQUE (tag)`,
		`CHECK (weight >= 0::numeric)`,
		`FOREIGN KEY (owner_id) REFERENCES ddl_it.owners(id) ON DELETE CASCADE`,
		`CREATE INDEX pets_weight_idx ON ddl_it.pets USING btree (weight);`,
		`COMMENT ON TABLE "ddl_it"."pets" IS 'Pets it''s';`,
		`COMMENT ON COLUMN "ddl_it"."pets"."tag" IS 'Collar tag';`,
	} {
		if !strings.Contains(ddl, want) {
			t.Errorf("DDL lacks %q:\n%s", want, ddl)
		}
	}
	if strings.Contains(ddl, "pets_pkey ON") || strings.Contains(ddl, "pets_tag_key ON") {
		t.Errorf("constraint-backed indexes must not be repeated:\n%s", ddl)
	}
	if _, err := pool.Exec(ctx, "DROP VIEW ddl_it.heavy_pets; DROP TABLE ddl_it.pets; "+ddl+"\nCREATE VIEW ddl_it.heavy_pets AS SELECT id FROM ddl_it.pets WHERE heavy;"); err != nil {
		t.Errorf("DDL does not replay: %v\n%s", err, ddl)
	}

	owners, err := tableDDL(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "ddl_it", "table": "owners"}, nil, nil))
	if err != nil {
		t.Fatalf("owners ddl: %v", err)
	}
	if got := fmt.Sprint(owners.(plugin.TableRow)["definition"]); !strings.Contains(got, `"id" bigint GENERATED ALWAYS AS IDENTITY NOT NULL`) {
		t.Errorf("identity column missing:\n%s", got)
	}

	view, err := viewDefinition(plugin.NewRequestContext(ctx, plugin.User{}, s, map[string]string{"schema": "ddl_it", "table": "heavy_pets"}, nil, nil))
	if err != nil {
		t.Fatalf("view definition: %v", err)
	}
	if got := fmt.Sprint(view.(plugin.TableRow)["definition"]); !strings.HasPrefix(got, `CREATE OR REPLACE VIEW "ddl_it"."heavy_pets" AS`) {
		t.Errorf("view definition = %q", got)
	}
}
