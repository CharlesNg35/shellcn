package store

import "gorm.io/gorm"

// RawDB reaches under the repositories so a test can plant rows the store
// itself would refuse.
func RawDB(s *Store) *gorm.DB { return s.AIProviders.(*gormAIProviderStore).db }
