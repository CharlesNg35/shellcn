package store

import (
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// wherePrefix keeps rows whose column starts with prefix, exactly and case
// sensitively on every backend: comparing a substr leaves no wildcard to
// escape, unlike LIKE.
func wherePrefix(q *gorm.DB, column, prefix string) *gorm.DB {
	return q.Where("substr(?, 1, ?) = ?", clause.Column{Name: column}, utf8.RuneCountInString(prefix), prefix)
}
