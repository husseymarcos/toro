package models

import "time"

// PersonalAccessToken is a named bearer token for the stateless API and
// MCP surfaces (iOS, agents). Only the SHA-256 hash of the token is
// stored; the plaintext is shown once when the token is created.
type PersonalAccessToken struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"user_id"`
	Name       string     `json:"name"`
	Token      string     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
