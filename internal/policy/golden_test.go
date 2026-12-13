package policy_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

var (
	goldenRoles = [][]models.Role{
		nil,
		{models.RoleAdmin},
		{models.RoleOperator},
		{models.RoleViewer},
		{"auditor"},
		{"file-uploader"},
		{"wildcard"},
		{"stranger-role"},
		{""},
		{"Admin"},
		{models.RoleViewer, "auditor"},
		{models.RoleViewer, "file-uploader"},
		{"stranger-role", models.RoleOperator},
	}
	goldenPermissions = []string{
		"", "*", "audit.read", "file.upload", "file.delete", "file.*", "connection.list",
		"AUDIT.READ", "audit.read ", "a,b", "rôle.ünïcode",
	}
	goldenRisks = []plugin.RiskLevel{
		plugin.RiskSafe, plugin.RiskWrite, plugin.RiskDestructive, plugin.RiskPrivileged,
		"", "*", "unknown", "SAFE",
	}
	goldenStorePolicies = []models.PolicyRule{
		{ID: "p1", Role: "auditor", Permission: "audit.read", Risk: string(plugin.RiskSafe)},
		{ID: "p2", Role: "file-uploader", Permission: "file.upload", Risk: string(plugin.RiskWrite)},
		{ID: "p3", Role: "wildcard", Permission: "", Risk: "*"},
		{ID: "p4", Role: "auditor", Permission: "file.*", Risk: string(plugin.RiskDestructive)},
		{ID: "p5", Role: models.RoleViewer, Permission: "audit.read", Risk: string(plugin.RiskSafe)},
	}
)

type goldenMode struct {
	name string
	set  func(in *policy.AccessInput)
}

var goldenModes = []goldenMode{
	{"route", func(*policy.AccessInput) {}},
	{"owner", func(in *policy.AccessInput) { in.ConnectionID, in.OwnerID = "c1", in.User.ID }},
	{"stranger", func(in *policy.AccessInput) { in.ConnectionID, in.OwnerID = "c1", "other" }},
	{"orphan", func(in *policy.AccessInput) { in.ConnectionID = "c1" }},
	{"grant-view", grantMode(models.AccessView)},
	{"grant-manage", grantMode(models.AccessManage)},
	{"grant-privileged", grantMode(models.AccessPrivileged)},
	{"grant-unknown", grantMode("unknown")},
}

func grantMode(access models.Access) func(in *policy.AccessInput) {
	return func(in *policy.AccessInput) {
		in.ConnectionID, in.OwnerID, in.HasGrant, in.GrantAccess = "c1", "other", true, access
	}
}

// TestDecisionGolden pins every authorization decision over the seeded roles,
// store-loaded policies, risks, permissions and connection modes, so an engine
// upgrade must reproduce the recorded decisions exactly.
func TestDecisionGolden(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	for i := range goldenStorePolicies {
		if err := st.Policies.Create(ctx, &goldenStorePolicies[i]); err != nil {
			t.Fatalf("create policy: %v", err)
		}
	}
	en := newEnforcer(t)
	if err := en.LoadStorePolicies(ctx, st.Policies); err != nil {
		t.Fatalf("load policies: %v", err)
	}

	var b strings.Builder
	b.WriteString(seedDuplicateResults(t))
	b.WriteString("# modes: ")
	for _, mode := range goldenModes {
		b.WriteString(mode.name + " ")
	}
	b.WriteString("(each enabled, then disabled)\n# + allow, d disabled, r role, n no access, g grant\n")
	for _, roles := range goldenRoles {
		for _, perm := range goldenPermissions {
			for _, risk := range goldenRisks {
				fmt.Fprintf(&b, "roles=%q perm=%q risk=%q ->", roles, perm, risk)
				for _, mode := range goldenModes {
					b.WriteByte(' ')
					for _, disabled := range []bool{false, true} {
						in := policy.AccessInput{
							User:       models.User{ID: "u", Roles: roles, Disabled: disabled},
							Permission: perm,
							Risk:       risk,
						}
						mode.set(&in)
						b.WriteString(decision(en.Authorize(in)))
					}
				}
				b.WriteByte('\n')
			}
		}
	}

	path := filepath.Join("testdata", "decisions.golden")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got := b.String(); got != string(want) {
		gotLines, wantLines := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gotLines) && i < len(wantLines); i++ {
			if gotLines[i] != wantLines[i] {
				t.Fatalf("decision %d differs:\n got: %s\nwant: %s", i, gotLines[i], wantLines[i])
			}
		}
		t.Fatalf("decision count differs: got %d lines, want %d", len(gotLines), len(wantLines))
	}
}

func seedDuplicateResults(t *testing.T) string {
	t.Helper()
	en := newEnforcer(t)
	var b strings.Builder
	fmt.Fprintf(&b, "re-add seeded admin *: %v\n", en.AddRolePolicy(models.RoleAdmin, "*"))
	fmt.Fprintf(&b, "re-add seeded viewer safe: %v\n", en.AddRolePolicy(models.RoleViewer, plugin.RiskSafe))
	fmt.Fprintf(&b, "add twice first: %v\n", en.AddRolePermissionPolicy("dup", "x", plugin.RiskSafe))
	fmt.Fprintf(&b, "add twice second: %v\n", en.AddRolePermissionPolicy("dup", "x", plugin.RiskSafe))
	return b.String()
}

func decision(err error) string {
	if err == nil {
		return "+"
	}
	for _, c := range []struct{ code, text string }{
		{"d", "account disabled"},
		{"r", "role may not perform"},
		{"n", "no access to connection"},
		{"g", "may not perform"},
	} {
		if errors.Is(err, policy.ErrForbidden) && strings.Contains(err.Error(), c.text) {
			return c.code
		}
	}
	return "?" + err.Error()
}
