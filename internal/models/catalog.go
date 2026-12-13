package models

// CatalogVersion is a counter that moves whenever what a user's connection
// catalog shows may have changed. Scope is CatalogScopeGlobal or a user id.
type CatalogVersion struct {
	Scope   string `gorm:"primaryKey"`
	Version int64
}

func (CatalogVersion) TableName() string { return "catalog_versions" }

// CatalogScopeGlobal is the scope bumped by changes that can reach any user.
const CatalogScopeGlobal = "*"
