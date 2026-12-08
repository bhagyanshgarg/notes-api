// Package model holds the types shared by every layer.
package model

import "time"

type Note struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Title     string    `gorm:"size:200;not null" json:"title"`
	Body      string    `gorm:"type:text" json:"body"`
	Pinned    bool      `json:"pinned"`
	UserID    uint      `gorm:"not null;default:0;index" json:"user_id"` // owner; 0 = created before owners existed
	Priority  string    `gorm:"size:10;not null;default:medium" json:"priority"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
