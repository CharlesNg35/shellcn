package models

import "time"

// RevokedSession marks a signed-out browser session until its token would
// have expired anyway. Only the token's digest is kept, never the token.
type RevokedSession struct {
	Digest    string    `gorm:"primaryKey;size:64"`
	ExpiresAt time.Time `gorm:"index"`
}
