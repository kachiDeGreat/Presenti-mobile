package models

import (
	"time"
	"uuid"
)

// Account roles. These describe the account itself; per-organization authority
// lives on the membership row the user holds inside that organization.
const (
	RoleWorkforceMember = "workforce_member"
	RoleFieldAdmin      = "field_admin"
)

// IsValidRole reports whether the value is one of the supported account roles.
func IsValidRole(role string) bool {
	return role == RoleWorkforceMember || role == RoleFieldAdmin
}

type User struct {
	ID           uuid.UUID `json:"id" db:"id"`
	FirstName    string    `json:"first_name" db:"first_name"`
	LastName     string    `json:"last_name" db:"last_name"`
	Email        string    `json:"email" db:"email"`
	PhoneNumber  *string   `json:"phone_number,omitempty" db:"phone_number"`
	PasswordHash string    `json:"-" db:"password_hash"`
	Role         string    `json:"role" db:"role"`
	GoogleSub    *string   `json:"-" db:"google_sub"`
	Active       bool      `json:"active" db:"active"`
	Verified     bool      `json:"verified" db:"verified"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}

// FullName returns the display name used by the mobile client.
func (u *User) FullName() string {
	if u == nil {
		return ""
	}

	if u.LastName == "" {
		return u.FirstName
	}

	return u.FirstName + " " + u.LastName
}

type EmailVerification struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	UserID      uuid.UUID  `json:"user_id" db:"user_id"`
	OTPHash     string     `json:"-" db:"otp_hash"`
	TokenHash   string     `json:"-" db:"token_hash"`
	ExpiresAt   time.Time  `json:"expires_at" db:"expires_at"`
	VerifiedAt  *time.Time `json:"verified_at,omitempty" db:"verified_at"`
	Attempts    int32      `json:"attempts" db:"attempts"`
	LockedUntil *time.Time `json:"locked_until,omitempty" db:"locked_until"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
}

type PasswordReset struct {
	ID        uuid.UUID  `json:"id" db:"id"`
	UserID    uuid.UUID  `json:"user_id" db:"user_id"`
	ExpiresAt time.Time  `json:"expires_at" db:"expires_at"`
	UsedAt    *time.Time `json:"used_at,omitempty" db:"used_at"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
}

type LoggedInResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	// ExpiresIn is the access token lifetime in seconds.
	ExpiresIn int `json:"expires_in"`
	// RefreshExpiresIn is the refresh token lifetime in seconds. This is the
	// value that reflects remember_me: 24 hours by default, 30 days when set.
	RefreshExpiresIn int       `json:"refresh_expires_in"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

// NewLoggedInResponse builds a session payload.
//
// accessExpiresIn is the access token lifetime in seconds, which is what
// clients use to schedule a silent refresh. refreshExpiresAt is the absolute
// expiry of the refresh token, which clients persist to decide how long the
// session survives a cold start.
func NewLoggedInResponse(
	accessToken string,
	refreshToken string,
	accessExpiresIn int,
	refreshExpiresAt time.Time,
) *LoggedInResponse {
	refreshExpiresIn := int(time.Until(refreshExpiresAt).Round(time.Second).Seconds())
	if refreshExpiresIn < 0 {
		refreshExpiresIn = 0
	}

	return &LoggedInResponse{
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		TokenType:        "Bearer",
		ExpiresIn:        accessExpiresIn,
		RefreshExpiresIn: refreshExpiresIn,
		RefreshExpiresAt: refreshExpiresAt.UTC(),
	}
}
