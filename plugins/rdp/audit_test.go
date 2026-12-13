package rdp

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type auditRow struct {
	result plugin.AuditResult
	params map[string]string
	err    error
}

func recordAudits(rows *[]auditRow) *plugin.RequestContext {
	return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, nil, nil, nil, nil).
		WithAuditHook(func(_ context.Context, result plugin.AuditResult, params map[string]string, err error) {
			*rows = append(*rows, auditRow{result, params, err})
		})
}

func TestLogonAuditCarriesTheStartProgram(t *testing.T) {
	var rows []auditRow
	rc := recordAudits(&rows)
	auditLogon(rc, rdpOptions{program: `C:\Tools\app.exe`, folder: `C:\Work`}, nil)
	auditLogon(rc, rdpOptions{program: "notepad.exe"}, errors.New("refused"))
	auditLogon(rc, rdpOptions{}, nil)
	if len(rows) != 2 {
		t.Fatalf("%d audit rows, want one per logon that starts a program", len(rows))
	}
	first := rows[0]
	if first.result != plugin.AuditAllowed || first.params["operation"] != "logon" ||
		first.params["start_program"] != `C:\Tools\app.exe` || first.params["start_folder"] != `C:\Work` {
		t.Fatalf("first row = %+v", first)
	}
	second := rows[1]
	if second.result != plugin.AuditError || second.err == nil || second.params["start_program"] != "notepad.exe" {
		t.Fatalf("failed logon row = %+v", second)
	}
	if _, ok := second.params["start_folder"]; ok {
		t.Fatal("an unset folder is not audited")
	}
}

func TestResizeLogonAuditNamesTheProgramItRunsAgain(t *testing.T) {
	var rows []auditRow
	rc := recordAudits(&rows)
	auditResize(rc, rdpOptions{program: "notepad.exe", folder: `C:\Work`}, 1000, 700, nil)
	auditResize(rc, rdpOptions{}, 800, 600, errors.New("refused"))
	if len(rows) != 2 {
		t.Fatalf("%d audit rows, want one per resize logon", len(rows))
	}
	if p := rows[0].params; p["operation"] != "resize-logon" || p["size"] != "1000x700" ||
		p["start_program"] != "notepad.exe" || p["start_folder"] != `C:\Work` {
		t.Fatalf("resize row = %+v", rows[0])
	}
	if _, ok := rows[1].params["start_program"]; ok || rows[1].result != plugin.AuditError {
		t.Fatalf("resize row without a program = %+v", rows[1])
	}
}
