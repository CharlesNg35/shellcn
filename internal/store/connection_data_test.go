package store

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/charlesng35/shellcn/internal/models"
)

// keptOnConnectionDelete lists the connection-scoped tables whose rows outlive
// a deleted connection, and why. Every other table with a connection_id column
// must be emptied by DeleteConnectionData.
var keptOnConnectionDelete = map[string]string{
	"connections":       "the row itself is deleted by ConnectionStore.Delete",
	"audit_entries":     "the audit trail is evidence of what happened",
	"recordings":        "session recordings are evidence; they carry the connection name",
	"agent_enrollments": "revoked by the server, kept as a record of the install token",
}

// The test seeds one row per connection-scoped model, for the deleted
// connection and for another one, straight through the database. A model
// added later is covered without editing the test: it fails until the model
// is cleaned up or listed in keptOnConnectionDelete with a reason.
func TestDeleteConnectionDataEmptiesEveryConnectionScopedTable(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{
		Logger:                                   logger.Discard,
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(allModels()...); err != nil {
		t.Fatal(err)
	}
	st := newGormStore(db)

	type scoped struct {
		model  any
		column string
	}
	tables := map[string]scoped{}
	for _, m := range allModels() {
		s := parseSchema(t, db, m)
		field := connectionField(s)
		if field == nil {
			continue
		}
		tables[s.Table] = scoped{model: m, column: field.DBName}
		for _, conn := range []string{"gone", "kept"} {
			if err := db.Create(seedRow(reflect.TypeOf(m).Elem(), field.Name, conn)).Error; err != nil {
				t.Fatalf("seed %s: %v", s.Table, err)
			}
		}
	}
	for table := range keptOnConnectionDelete {
		if _, ok := tables[table]; !ok {
			t.Errorf("keptOnConnectionDelete names %s, which is not a connection-scoped table", table)
		}
	}

	for _, conn := range []string{"gone", "kept"} {
		conv := models.AIConversation{ID: "conv-" + conn, ConnectionID: conn, OwnerID: "u"}
		if err := db.Create(&conv).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&models.AIMessage{ID: "msg-" + conn, ConversationID: conv.ID, Content: "my password is hunter2"}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := st.DeleteConnectionData(ctx, "gone"); err != nil {
		t.Fatal(err)
	}

	for table, sc := range tables {
		var gone, kept int64
		db.Model(sc.model).Where(sc.column+" = ?", "gone").Count(&gone)
		db.Model(sc.model).Where(sc.column+" = ?", "kept").Count(&kept)
		if kept == 0 {
			t.Errorf("%s: the other connection's rows were deleted", table)
		}
		if _, keep := keptOnConnectionDelete[table]; keep {
			continue
		}
		if gone != 0 {
			t.Errorf("%s keeps %d rows of a deleted connection: delete them in DeleteConnectionData or list the table in keptOnConnectionDelete with a reason", table, gone)
		}
	}
	for conv, want := range map[string]int64{"conv-gone": 0, "conv-kept": 1} {
		var n int64
		db.Model(&models.AIMessage{}).Where("conversation_id = ?", conv).Count(&n)
		if n != want {
			t.Errorf("%s has %d AI messages after the delete, want %d", conv, n, want)
		}
	}
}

// Detection goes by database column, not Go field name, so a field mapped
// with `gorm:"column:connection_id"` under another name still counts.
func TestConnectionFieldIsFoundByColumn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	type renamed struct {
		ID     string
		Server string `gorm:"column:connection_id"`
	}
	type unrelated struct {
		ID           string
		ConnectionTo string
	}
	if f := connectionField(parseSchema(t, db, &renamed{})); f == nil || f.Name != "Server" {
		t.Fatalf("renamed column: %+v", f)
	}
	if f := connectionField(parseSchema(t, db, &unrelated{})); f != nil {
		t.Fatalf("unrelated model counted as connection-scoped: %s", f.Name)
	}
}

func parseSchema(t *testing.T, db *gorm.DB, model any) *schema.Schema {
	t.Helper()
	s, err := schema.Parse(model, &sync.Map{}, db.NamingStrategy)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// connectionField is the column that ties a row to a connection: the
// connections table's own id, or a connection_id column on any other table.
func connectionField(s *schema.Schema) *schema.Field {
	if s.Table == "connections" {
		return s.LookUpField("id")
	}
	return s.FieldsByDBName["connection_id"]
}

// seedRow builds a row whose every string column is unique, so primary keys,
// unique indexes and non-empty checks all hold, tied to one connection.
func seedRow(typ reflect.Type, connectionField, connectionID string) any {
	v := reflect.New(typ)
	e := v.Elem()
	for i := range typ.NumField() {
		f := e.Field(i)
		if !typ.Field(i).IsExported() || f.Kind() != reflect.String {
			continue
		}
		f.SetString(fmt.Sprintf("%s-%s-%d", connectionID, typ.Field(i).Name, i))
	}
	e.FieldByName(connectionField).SetString(connectionID)
	return v.Interface()
}
