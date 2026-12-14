package postgresql

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A secret column stays masked in the query console however it is selected:
// by name, under an alias, or inside a whole row of its table.
func TestPostgreSQLQueryMasksSecretColumnsBySourceIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_POSTGRESQL_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_POSTGRESQL_INTEGRATION=1 to run against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s := connectIntegration(ctx, t, integrationConfig(ctx, t), map[string]any{"read_only": false})
	table := fmt.Sprintf("it_mask_%d", time.Now().UnixNano())
	const secret = "zq-hidden-token-1"
	editor := openEditor(ctx, t, s)
	mustRun(t, editor, fmt.Sprintf(`CREATE TABLE public.%s (id int, api_token text); INSERT INTO public.%[1]s VALUES (1, '%s')`, table, secret))
	t.Cleanup(func() {
		pool, _ := s.poolFor(context.Background(), "")
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public."+table)
	})
	for _, query := range []string{
		"SELECT id, api_token FROM public.%s",
		"SELECT id, api_token AS t FROM public.%s",
		"SELECT c FROM public.%s c",
		"SELECT array_agg(c) FROM public.%s c",
	} {
		q := fmt.Sprintf(query, table)
		if rows := fmt.Sprint(mustRun(t, editor, q)["rows"]); strings.Contains(rows, secret) {
			t.Errorf("%s shows the secret: %s", q, rows)
		}
	}
	if rows := fmt.Sprint(mustRun(t, editor, fmt.Sprintf("SELECT id FROM public.%s c", table))["rows"]); !strings.Contains(rows, "1") {
		t.Errorf("a plain column was masked: %s", rows)
	}
}
