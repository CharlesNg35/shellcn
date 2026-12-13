package store

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/charlesng35/shellcn/internal/app"
	"github.com/charlesng35/shellcn/internal/models"
)

// allModels is the full set of GORM models AutoMigrate manages. Additive schema
// changes are applied automatically; destructive changes are never automatic.
func allModels() []any {
	return []any{
		&models.User{}, &models.Connection{}, &models.Credential{}, &models.Grant{},
		&models.ConnectionFolder{}, &models.ConnectionPlacement{}, &models.CredentialGrant{},
		&models.AuditEntry{}, &models.PluginStorageItem{}, &models.Preference{},
		&models.AgentEnrollment{}, &models.PolicyRule{}, &models.Invitation{},
		&models.Recording{}, &models.ProtocolSetting{}, &models.AIProviderConfig{},
		&models.AIConversation{}, &models.AIMessage{}, &models.LiveStateLease{},
		&models.QueryHistoryEntry{}, &models.SavedQuery{}, &models.CatalogVersion{},
		&models.RevokedSession{},
		&models.DownloadTicket{},
	}
}

// Driver selects the SQL engine. SQLite is the zero-config single-binary default.
type Driver string

const (
	DriverSQLite   Driver = "sqlite"
	DriverPostgres Driver = "postgres"
	DriverMySQL    Driver = "mysql"
)

// Config configures the control-plane store.
type Config struct {
	Driver Driver
	// DSN is the connection string. For SQLite this is a file path (or
	// "file::memory:?cache=shared" for tests).
	DSN string
	// LogSQL enables GORM's SQL logger at info level.
	LogSQL bool
}

// Open connects using a pure-Go driver, runs AutoMigrate, and wires the repos.
func Open(cfg Config) (*Store, error) {
	dialector, err := dialector(cfg)
	if err != nil {
		return nil, err
	}

	logLevel := logger.Warn
	if cfg.LogSQL {
		logLevel = logger.Info
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		Logger:                                   gormLogger(logLevel),
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", cfg.Driver, err)
	}

	if cfg.Driver == DriverSQLite || cfg.Driver == "" {
		if err := configureSQLitePool(db, sqlitePath(cfg)); err != nil {
			return nil, err
		}
	}

	if err := registerKeyLengthCheck(db); err != nil {
		return nil, fmt.Errorf("register key length check: %w", err)
	}

	migrate := db
	if cfg.Driver == DriverMySQL {
		migrate = db.Set("gorm:table_options", mysqlTableOptions(db))
	}
	if err := migrate.AutoMigrate(allModels()...); err != nil {
		return nil, fmt.Errorf("auto-migrate: %w", err)
	}

	return newGormStore(db), nil
}

func gormLogger(level logger.LogLevel) logger.Interface {
	return gormLoggerWithWriter(log.New(os.Stdout, "\r\n", log.LstdFlags), level)
}

func gormLoggerWithWriter(w logger.Writer, level logger.LogLevel) logger.Interface {
	return logger.New(w, logger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  level,
		IgnoreRecordNotFoundError: true,
		Colorful:                  true,
	})
}

func sqlitePath(cfg Config) string {
	if cfg.DSN == "" {
		return app.DefaultDatabaseDSN
	}
	return cfg.DSN
}

func dialector(cfg Config) (gorm.Dialector, error) {
	switch cfg.Driver {
	case DriverSQLite, "":
		dsn, err := sqliteDSN(sqlitePath(cfg))
		if err != nil {
			return nil, err
		}
		return sqlite.Open(dsn), nil
	case DriverPostgres:
		return postgres.Open(cfg.DSN), nil
	case DriverMySQL:
		return newMySQLDialector(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported driver %q", cfg.Driver)
	}
}

// newGormStore wires the GORM-backed repositories.
func newGormStore(db *gorm.DB) *Store {
	return withCatalogVersions(&Store{
		Users:                &gormUserStore{db: db},
		Connections:          &gormConnectionStore{db: db},
		ConnectionFolders:    &gormConnectionFolderStore{db: db},
		ConnectionPlacements: &gormConnectionPlacementStore{db: db},
		Credentials:          &gormCredentialStore{db: db},
		Grants:               &gormGrantStore{db: db},
		CredentialGrants:     &gormCredentialGrantStore{db: db},
		Audit:                &gormAuditStore{db: db},
		PluginStorage:        &gormPluginStorageStore{db: db},
		Preferences:          &gormPreferenceStore{db: db},
		Enrollments:          &gormEnrollmentStore{db: db},
		Policies:             &gormPolicyStore{db: db},
		Invitations:          &gormInvitationStore{db: db},
		Recordings:           &gormRecordingStore{db: db},
		ProtocolSettings:     &gormProtocolSettingStore{db: db},
		AIProviders:          &gormAIProviderStore{db: db},
		AIConversations:      &gormAIConversationStore{db: db},
		AIMessages:           &gormAIMessageStore{db: db},
		LiveStateLeases:      &gormLiveStateLeaseStore{db: db},
		RevokedSessions:      &gormRevokedSessionStore{db: db},
		DownloadTickets:      &gormDownloadTicketStore{db: db},
		QueryHistory:         &gormQueryHistoryStore{db: db},
		SavedQueries:         &gormSavedQueryStore{db: db},
		CatalogVersions:      &gormCatalogVersionStore{db: db},
		close: func() error {
			sqlDB, err := db.DB()
			if err != nil {
				return err
			}
			return sqlDB.Close()
		},
	})
}
