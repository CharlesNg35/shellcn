package models

import "time"

// DownloadTicket is a captured route invocation a browser redeems once with a
// plain GET. Only the SHA-256 of the ticket is stored, so a database read
// yields no usable ticket.
type DownloadTicket struct {
	TicketHash   string            `gorm:"primaryKey;size:64"`
	Purpose      string            `gorm:"size:32;not null"`
	UserID       string            `gorm:"not null"`
	ConnectionID string            `gorm:"not null"`
	RouteID      string            `gorm:"not null"`
	Session      string            `gorm:"size:64"`
	Params       map[string]string `gorm:"serializer:json"`
	Body         []byte
	ExpiresAt    time.Time `gorm:"index"`
	CreatedAt    time.Time
}

func (DownloadTicket) TableName() string { return "download_tickets" }
