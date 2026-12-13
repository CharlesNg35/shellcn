package models

import "time"

// QueryStatus is the outcome of a query-editor run recorded in history.
type QueryStatus string

const (
	QueryStatusOK        QueryStatus = "ok"
	QueryStatusError     QueryStatus = "error"
	QueryStatusCancelled QueryStatus = "cancelled"
)

// QueryHistoryEntry is one run of a query editor, private to the user who ran
// it. Queries may embed secrets, so the text is stored only as ciphertext.
type QueryHistoryEntry struct {
	ID              string `gorm:"primaryKey"`
	OwnerID         string `gorm:"index:idx_query_history_owner_conn,priority:1;not null"`
	ConnectionID    string `gorm:"index:idx_query_history_owner_conn,priority:2;not null"`
	Scope           string `gorm:"size:200"`
	QueryCiphertext []byte
	Status          QueryStatus
	ElapsedMS       int64
	RowCount        int64
	Statements      int
	CreatedAt       time.Time `gorm:"index"`
}

func (QueryHistoryEntry) TableName() string { return "query_history_entries" }

// SavedQuery is a named query a user keeps for one connection.
type SavedQuery struct {
	ID              string `gorm:"primaryKey"`
	OwnerID         string `gorm:"index:idx_saved_query_owner_conn,priority:1;not null"`
	ConnectionID    string `gorm:"index:idx_saved_query_owner_conn,priority:2;not null"`
	Name            string `gorm:"size:120"`
	Scope           string `gorm:"size:200"`
	QueryCiphertext []byte
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (SavedQuery) TableName() string { return "saved_queries" }

// QueryHistoryItem is the client view of a history entry with the decrypted text.
type QueryHistoryItem struct {
	ID         string      `json:"id"`
	Scope      string      `json:"scope"`
	Query      string      `json:"query"`
	Status     QueryStatus `json:"status"`
	ElapsedMS  int64       `json:"elapsedMs"`
	RowCount   int64       `json:"rowCount"`
	Statements int         `json:"statements"`
	CreatedAt  time.Time   `json:"createdAt"`
}

// SavedQueryItem is the client view of a saved query with the decrypted text.
type SavedQueryItem struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Scope     string    `json:"scope"`
	Query     string    `json:"query"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
