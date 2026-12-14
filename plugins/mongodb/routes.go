package mongodb

import (
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type actionResult struct {
	OK bool `json:"ok"`
}

type confirmationError struct {
	message string
}

func (e confirmationError) Error() string { return e.message }

func (confirmationError) Is(target error) bool { return target == plugin.ErrNeedsConfirmation }

const mongoNamePattern = `^[^$/\\\x00][^/\\\x00]*$`

func routes() []plugin.Route {
	return []plugin.Route{
		{ID: "mongodb.server.list", Method: plugin.MethodGet, Path: "/server", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.server.list", Handle: serverList},
		{ID: "mongodb.server.status", Method: plugin.MethodGet, Path: "/server/status", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.server.status", Handle: serverStatus},
		{ID: "mongodb.server.metrics", Method: plugin.MethodWS, Path: "/server/metrics", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.server.metrics", Stream: serverMetrics},
		{ID: "mongodb.health.list", Method: plugin.MethodGet, Path: "/health", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.health.list", Handle: healthList},
		{ID: "mongodb.current_ops.list", Method: plugin.MethodGet, Path: "/current-ops", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.current_ops.list", Handle: listCurrentOps},
		{ID: "mongodb.resource.watch", Method: plugin.MethodWS, Path: "/watch/{kind}", Permission: "mongodb.server.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.resource.watch", Stream: watchResource},
		{ID: "mongodb.databases.tree", Method: plugin.MethodGet, Path: "/tree/databases", Permission: "mongodb.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.databases.tree", Handle: treeDatabases},
		{ID: "mongodb.databases.list", Method: plugin.MethodGet, Path: "/databases", Permission: "mongodb.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.databases.list", Handle: listDatabases},
		{ID: "mongodb.database.create", Method: plugin.MethodPost, Path: "/databases", Permission: "mongodb.databases.write", Risk: plugin.RiskWrite, AuditEvent: "mongodb.database.create", Input: databaseCreateSchema(), Handle: createDatabase},
		{ID: "mongodb.database.drop", Method: plugin.MethodDelete, Path: "/databases/{database}", Permission: "mongodb.databases.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "mongodb.database.drop", Handle: dropDatabase},
		{ID: "mongodb.database.overview", Method: plugin.MethodGet, Path: "/databases/{database}/overview", Permission: "mongodb.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.database.overview", Handle: databaseOverview},
		{ID: "mongodb.collections.tree", Method: plugin.MethodGet, Path: "/tree/collections", Permission: "mongodb.collections.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.collections.tree", Handle: treeCollections},
		{ID: "mongodb.collections.list", Method: plugin.MethodGet, Path: "/collections", Permission: "mongodb.collections.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.collections.list", Handle: listCollections},
		{ID: "mongodb.collection.stats", Method: plugin.MethodGet, Path: "/collections/{database}/{collection}/stats", Permission: "mongodb.collections.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.collection.stats", Handle: collectionStats},
		{ID: "mongodb.collection.validation", Method: plugin.MethodGet, Path: "/collections/{database}/{collection}/validation", Permission: "mongodb.collections.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.collection.validation", Handle: collectionValidation},
		{ID: "mongodb.indexes.list", Method: plugin.MethodGet, Path: "/collections/{database}/{collection}/indexes", Permission: "mongodb.indexes.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.indexes.list", Handle: listIndexes},
		{ID: "mongodb.index.create", Method: plugin.MethodPost, Path: "/collections/{database}/{collection}/indexes", Permission: "mongodb.indexes.write", Risk: plugin.RiskWrite, AuditEvent: "mongodb.index.create", Input: indexCreateSchema(), Handle: createIndex},
		{ID: "mongodb.index.drop", Method: plugin.MethodDelete, Path: "/collections/{database}/{collection}/indexes/{name}", Permission: "mongodb.indexes.delete", Risk: plugin.RiskDestructive, AuditEvent: "mongodb.index.drop", Handle: dropIndex},
		{ID: "mongodb.documents.list", Method: plugin.MethodGet, Path: "/collections/{database}/{collection}/documents", Permission: "mongodb.documents.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.documents.list", Handle: listDocuments},
		{ID: "mongodb.documents.columns", Method: plugin.MethodGet, Path: "/collections/{database}/{collection}/columns", Permission: "mongodb.documents.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.documents.columns", Handle: documentColumns},
		{ID: "mongodb.document.read", Method: plugin.MethodGet, Path: "/documents/{id}", Permission: "mongodb.documents.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.document.read", Handle: readDocument},
		{ID: "mongodb.document.source", Method: plugin.MethodGet, Path: "/documents/{id}/source", Permission: "mongodb.documents.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.document.read", Handle: readDocumentSource},
		{ID: "mongodb.collection.create", Method: plugin.MethodPost, Path: "/databases/{database}/collections", Permission: "mongodb.collections.write", Risk: plugin.RiskWrite, AuditEvent: "mongodb.collection.create", Input: collectionCreateSchema(), Handle: createCollection},
		{ID: "mongodb.collection.drop", Method: plugin.MethodDelete, Path: "/collections/{database}/{collection}", Permission: "mongodb.collections.delete", Risk: plugin.RiskDestructive, Critical: true, AuditEvent: "mongodb.collection.drop", Handle: dropCollection},
		{ID: "mongodb.document.create", Method: plugin.MethodPost, Path: "/collections/{database}/{collection}/documents", Permission: "mongodb.documents.write", Risk: plugin.RiskWrite, AuditEvent: "mongodb.document.create", Input: documentCreateSchema(), Handle: createDocument},
		{ID: "mongodb.document.update", Method: plugin.MethodPut, Path: "/documents/{id}", Permission: "mongodb.documents.write", Risk: plugin.RiskWrite, AuditEvent: "mongodb.document.update", Handle: updateDocument},
		{ID: "mongodb.document.delete", Method: plugin.MethodDelete, Path: "/documents/{id}", Permission: "mongodb.documents.delete", Risk: plugin.RiskDestructive, AuditEvent: "mongodb.document.delete", Handle: deleteDocument},
		{ID: "mongodb.command", Method: plugin.MethodWS, Path: "/command", Permission: "mongodb.command.execute", Risk: plugin.RiskPrivileged, AuditEvent: "mongodb.command", Stream: commandStream},
		{ID: "mongodb.completion", Method: plugin.MethodGet, Path: "/completion", Permission: "mongodb.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.completion", Handle: completionRoute},
		{ID: "mongodb.console.databases", Method: plugin.MethodGet, Path: "/console/databases", Permission: "mongodb.databases.read", Risk: plugin.RiskSafe, AuditEvent: "mongodb.console.databases", Handle: consoleDatabases},
	}
}

func mongoSession(rc *plugin.RequestContext) (*Session, error) {
	return unwrap(rc.Session)
}

func collectionIdent(rc *plugin.RequestContext) (string, string, error) {
	database, err := safeName(rc.Param("database"), "database")
	if err != nil {
		return "", "", err
	}
	collection, err := safeName(rc.Param("collection"), "collection")
	if err != nil {
		return "", "", err
	}
	return database, collection, nil
}

func safeName(name, label string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: %s is required", plugin.ErrInvalidInput, label)
	}
	if strings.ContainsAny(name, "\x00/\\") || strings.HasPrefix(name, "$") {
		return "", fmt.Errorf("%w: %s is invalid", plugin.ErrInvalidInput, label)
	}
	return name, nil
}

func isInternalDatabase(name string) bool {
	return name == "admin" || name == "config" || name == "local"
}

func ensureWritable(s *Session) error {
	return plugin.CheckWritable(s.opts.ReadOnly)
}

func mongoErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return plugin.ErrNotFound
	}
	return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
}
