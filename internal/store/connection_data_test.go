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

	tables := map[string]any{}
	for _, m := range allModels() {
		typ := reflect.TypeOf(m).Elem()
		if _, ok := typ.FieldByName("ConnectionID"); !ok && typ != reflect.TypeOf(models.Connection{}) {
			continue
		}
		table := tableName(t, db, m)
		tables[table] = m
		for _, conn := range []string{"gone", "kept"} {
			if err := db.Create(seedRow(typ, conn)).Error; err != nil {
				t.Fatalf("seed %s: %v", table, err)
			}
		}
	}
	for table := range keptOnConnectionDelete {
		if _, ok := tables[table]; !ok {
			t.Errorf("keptOnConnectionDelete names %s, which is not a connection-scoped table", table)
		}
	}

	conv := models.AIConversation{ID: "conv-gone", ConnectionID: "gone", OwnerID: "u"}
	if err := db.Create(&conv).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.AIMessage{ID: "msg-gone", ConversationID: conv.ID, Content: "my password is hunter2"}).Error; err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteConnectionData(ctx, "gone"); err != nil {
		t.Fatal(err)
	}

	for table, m := range tables {
		col := "connection_id"
		if table == "connections" {
			col = "id"
		}
		var gone, kept int64
		db.Model(m).Where(col+" = ?", "gone").Count(&gone)
		db.Model(m).Where(col+" = ?", "kept").Count(&kept)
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
	var messages int64
	db.Model(&models.AIMessage{}).Where("conversation_id = ?", conv.ID).Count(&messages)
	if messages != 0 {
		t.Errorf("the deleted connection's AI messages survived")
	}
}

func tableName(t *testing.T, db *gorm.DB, model any) string {
	t.Helper()
	s, err := schema.Parse(model, &sync.Map{}, db.NamingStrategy)
	if err != nil {
		t.Fatal(err)
	}
	return s.Table
}

// seedRow builds a row whose every string column is unique, so primary keys,
// unique indexes and non-empty checks all hold, tied to one connection.
func seedRow(typ reflect.Type, connectionID string) any {
	v := reflect.New(typ)
	e := v.Elem()
	for i := range typ.NumField() {
		f := e.Field(i)
		if !typ.Field(i).IsExported() || f.Kind() != reflect.String {
			continue
		}
		f.SetString(fmt.Sprintf("%s-%s-%d", connectionID, typ.Field(i).Name, i))
	}
	if typ == reflect.TypeOf(models.Connection{}) {
		e.FieldByName("ID").SetString(connectionID)
	} else {
		e.FieldByName("ConnectionID").SetString(connectionID)
	}
	return v.Interface()
}
