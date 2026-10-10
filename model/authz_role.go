package model

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AuthzRole struct {
	Id          uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Key         string `json:"key" gorm:"size:64;uniqueIndex;not null"`
	Name        string `json:"name" gorm:"size:100;not null"`
	Description string `json:"description" gorm:"type:text"`
	BuiltIn     bool   `json:"built_in"`
	Enabled     bool   `json:"enabled"`
	Sort        int    `json:"sort"`
	CreatedAt   int64  `json:"created_at" gorm:"autoCreateTime;column:created_at"`
	UpdatedAt   int64  `json:"updated_at" gorm:"autoUpdateTime;column:updated_at"`
}

func (AuthzRole) TableName() string {
	return "authz_roles"
}

// AuthzUserRole is an explicit grant of a role, never an implicit admin baseline.
type AuthzUserRole struct {
	UserID  int    `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	RoleKey string `json:"role_key" gorm:"primaryKey;size:64;index"`
}

type AuthzState struct {
	ID               int   `gorm:"primaryKey;autoIncrement:false"`
	Version          int64 `gorm:"not null"`
	MigrationVersion int   `gorm:"not null"`
}

// BeginAuthorizationChange serializes policy and membership changes. The write
// also acquires SQLite's writer lock before reading the authorization snapshot.
func BeginAuthorizationChange(tx *gorm.DB) error {
	return tx.Model(&AuthzState{}).Where("id = ?", 1).
		Update("version", gorm.Expr("version + ?", 1)).Error
}

func InitializeAuthorizationState(tx *gorm.DB) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&AuthzState{ID: 1, Version: 1}).Error
}
