package postgresql

import "testing"

func TestTableDDLScript(t *testing.T) {
	table := ddlTable{
		Schema:  "public",
		Name:    "orders",
		Comment: "'Customer orders'",
		Columns: []ddlColumn{
			{Name: "id", Type: "bigint", NotNull: true, Identity: "a"},
			{Name: "code", Type: "text", Collation: `pg_catalog."C"`, NotNull: true},
			{Name: "total", Type: "numeric(12,2)", Default: "0"},
			{Name: "doubled", Type: "numeric", Default: "(total * (2)::numeric)", Generated: "s"},
			{Name: "note", Type: "text", Comment: "'it''s free text'"},
		},
		Constraints: []ddlConstraint{
			{Name: "orders_pkey", Definition: "PRIMARY KEY (id)"},
			{Name: "orders_code_key", Definition: "UNIQUE (code)"},
			{Name: "orders_customer_fk", Definition: "FOREIGN KEY (customer_id) REFERENCES customers(id)"},
		},
		Indexes: []string{"CREATE INDEX orders_total_idx ON public.orders USING btree (total)"},
	}
	want := `CREATE TABLE "public"."orders" (
    "id" bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    "code" text COLLATE pg_catalog."C" NOT NULL,
    "total" numeric(12,2) DEFAULT 0,
    "doubled" numeric GENERATED ALWAYS AS ((total * (2)::numeric)) STORED,
    "note" text,
    CONSTRAINT "orders_pkey" PRIMARY KEY (id),
    CONSTRAINT "orders_code_key" UNIQUE (code),
    CONSTRAINT "orders_customer_fk" FOREIGN KEY (customer_id) REFERENCES customers(id)
);

CREATE INDEX orders_total_idx ON public.orders USING btree (total);

COMMENT ON TABLE "public"."orders" IS 'Customer orders';
COMMENT ON COLUMN "public"."orders"."note" IS 'it''s free text';`
	if got := table.script(); got != want {
		t.Fatalf("script mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestTableDDLScriptPartitioned(t *testing.T) {
	table := ddlTable{
		Schema: "app", Name: "events", PartitionKey: "RANGE (created_at)",
		Columns: []ddlColumn{{Name: "created_at", Type: "timestamp with time zone", NotNull: true}},
	}
	want := `CREATE TABLE "app"."events" (
    "created_at" timestamp with time zone NOT NULL
) PARTITION BY RANGE (created_at);`
	if got := table.script(); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTableDDLSerialColumn(t *testing.T) {
	c := ddlColumn{Name: "id", Type: "bigint", NotNull: true, Default: "nextval('s.t_id_seq'::regclass)", Serial: true}
	if got := c.definition(); got != `"id" bigserial NOT NULL` {
		t.Fatalf("serial = %q", got)
	}
	c.Type = "numeric"
	if got := c.definition(); got != `"id" numeric DEFAULT nextval('s.t_id_seq'::regclass) NOT NULL` {
		t.Fatalf("non-integer sequence default = %q", got)
	}
}

func TestViewScript(t *testing.T) {
	if got := viewScript("public", "active", "v", " SELECT 1;\n"); got != "CREATE OR REPLACE VIEW \"public\".\"active\" AS\nSELECT 1;" {
		t.Fatalf("view = %q", got)
	}
	if got := viewScript("public", "mv", "m", "SELECT 2"); got != "CREATE MATERIALIZED VIEW \"public\".\"mv\" AS\nSELECT 2;" {
		t.Fatalf("materialized = %q", got)
	}
}
