package models

import "time"

// Access is the level a grant confers on a shared resource.
type Access string

const (
	AccessView       Access = "view"
	AccessManage     Access = "manage"
	AccessPrivileged Access = "privileged"
)

func ConnectionGrantAccesses() []Access {
	return []Access{AccessView, AccessManage, AccessPrivileged}
}

func CredentialGrantAccesses() []Access {
	return []Access{AccessView}
}

// Connection is stored config describing how to reach one target. It is owned by
// a user, optionally shared, and may carry inline encrypted secrets or reference
// reusable credentials.
type Connection struct {
	ID       string `gorm:"primaryKey"`
	Name     string
	Protocol string `gorm:"index"`
	OwnerID  string `gorm:"index"`
	// Transport is "direct" or "agent".
	Transport string
	Shared    bool

	// Config holds non-secret connection fields (host, port, …).
	Config map[string]any `gorm:"serializer:json"`
	// Secrets holds ciphertext for inline Secret==true fields, keyed by field key.
	// The store only ever sees ciphertext; encryption happens in the service layer.
	Secrets map[string][]byte `gorm:"serializer:json"`

	// Recording is the per-class recording policy (class -> disabled|manual|auto).
	// Absent/empty means recording is off, which is the default.
	Recording map[string]string `gorm:"serializer:json"`
	// RetentionDays caps how long this connection's recordings are kept; 0 = keep.
	RetentionDays int

	AIMode             AIMode
	AIAllowDestructive bool
	AIAutoApprove      bool

	// Environment tags the target's deployment stage so the UI can warn before
	// acting on production.
	Environment Environment

	CreatedAt time.Time
	UpdatedAt time.Time
}

type AIMode string

// Empty AIMode preserves older rows and is treated as read_only.
const (
	AIModeDisabled  AIMode = "disabled"
	AIModeReadOnly  AIMode = "read_only"
	AIModeReadWrite AIMode = "read_write"
)

func (Connection) TableName() string { return "connections" }

type Environment string

const (
	EnvironmentNone    Environment = ""
	EnvironmentDev     Environment = "dev"
	EnvironmentTest    Environment = "test"
	EnvironmentStaging Environment = "staging"
	EnvironmentProd    Environment = "prod"
)

// Valid reports whether e is one of the known environments (or unset).
func (e Environment) Valid() bool {
	switch e {
	case EnvironmentNone, EnvironmentDev, EnvironmentTest, EnvironmentStaging, EnvironmentProd:
		return true
	}
	return false
}

// ConnectionFolder is a per-user sidebar grouping for visible connections.
type ConnectionFolder struct {
	ID        string `gorm:"primaryKey"`
	UserID    string `gorm:"index"`
	ParentID  string `gorm:"index"`
	Name      string
	Color     string
	SortOrder int
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (ConnectionFolder) TableName() string { return "connection_folders" }

// ConnectionPlacement stores a user's folder and ordering preference for one
// accessible connection. FolderID is empty for the root list.
type ConnectionPlacement struct {
	UserID       string `gorm:"primaryKey"`
	ConnectionID string `gorm:"primaryKey"`
	FolderID     string `gorm:"index"`
	SortOrder    int
	Favorite     bool
	// Health is the outcome of the user's last session on the connection:
	// "", ConnectionHealthOK or ConnectionHealthError with its cause.
	// HealthPlugin is the plugin identity (protocol@version) that recorded
	// it: a newer plugin version may refuse a config an older one accepted.
	// HealthResetAt is when an edit of the connection last cleared it; an
	// outcome of a session opened before then is not recorded.
	Health        string
	HealthCause   string
	HealthAt      *time.Time
	HealthPlugin  string
	HealthResetAt *time.Time
	UpdatedAt     time.Time
}

func (ConnectionPlacement) TableName() string { return "connection_placements" }

const (
	ConnectionHealthOK    = "ok"
	ConnectionHealthError = "error"
)

// Grant is an explicit per-connection sharing grant to a subject (user).
type Grant struct {
	ID           string `gorm:"primaryKey"`
	ConnectionID string `gorm:"index;uniqueIndex:idx_grant_conn_subject"`
	SubjectID    string `gorm:"index;uniqueIndex:idx_grant_conn_subject"`
	Access       Access
	CreatedAt    time.Time
}

func (Grant) TableName() string { return "grants" }

// AgentEnrollmentStatus tracks the lifecycle of an agent enrollment.
type AgentEnrollmentStatus string

const (
	EnrollmentPending AgentEnrollmentStatus = "pending"
	EnrollmentOnline  AgentEnrollmentStatus = "online"
	EnrollmentOffline AgentEnrollmentStatus = "offline"
	EnrollmentExpired AgentEnrollmentStatus = "expired"
	EnrollmentRevoked AgentEnrollmentStatus = "revoked"
)

// AgentEnrollment binds an agent install token to one connection + proxy target.
type AgentEnrollment struct {
	ID           string `gorm:"primaryKey"`
	ConnectionID string `gorm:"index"`
	TokenHash    string `gorm:"uniqueIndex"` // never the raw token
	Status       AgentEnrollmentStatus
	// AgentVersion is the build version the agent last reported.
	AgentVersion string
	ExpiresAt    time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (AgentEnrollment) TableName() string { return "agent_enrollments" }

// Preference is a per-user key/value. ConnectionID is set for a value kept on
// one connection, which goes when the connection is deleted.
type Preference struct {
	UserID       string `gorm:"primaryKey"`
	Key          string `gorm:"primaryKey;column:pref_key"`
	ConnectionID string `gorm:"index"`
	Value        string // JSON-encoded value
	UpdatedAt    time.Time
}

func (Preference) TableName() string { return "preferences" }
