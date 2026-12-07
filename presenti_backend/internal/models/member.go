package models

import (
	"time"
	"uuid"
)

const (
	MembershipActive    = "ACTIVE"
	MembershipSuspended = "SUSPENDED"
	MembershipBlocked   = "BLOCKED"
)

// Membership is the join between an account and an organization. The role on
// this row is the authoritative role for that organization.
type Membership struct {
	ID              uuid.UUID  `json:"id" db:"id"`
	OrganizationID  uuid.UUID  `json:"organizationId" db:"organization_id"`
	UserID          uuid.UUID  `json:"userId" db:"user_id"`
	Role            string     `json:"role" db:"role"`
	Status          string     `json:"status" db:"status"`
	Department      string     `json:"department" db:"department"`
	FullName        string     `json:"fullName" db:"full_name"`
	Phone           string     `json:"phone" db:"phone"`
	BoundDeviceID   *string    `json:"boundDeviceId" db:"bound_device_id"`
	FacePhotoURL    *string    `json:"-" db:"face_photo_url"`
	FaceEmbedding   []byte     `json:"-" db:"face_embedding"`
	IsFaceEnrolled  bool       `json:"isFaceEnrolled" db:"is_face_enrolled"`
	FaceEnrolledAt  *time.Time `json:"faceEnrolledAt,omitempty" db:"face_enrolled_at"`
	AssignedShiftID *string    `json:"assignedShiftId,omitempty" db:"assigned_shift_id"`
	TamperingStrike int32      `json:"tamperingStrikes" db:"tampering_strikes"`
	FlagReason      *string    `json:"flagReason,omitempty" db:"flag_reason"`
	Email           string     `json:"-" db:"email"`
	CreatedAt       time.Time  `json:"createdAt" db:"created_at"`
	UpdatedAt       time.Time  `json:"updatedAt" db:"updated_at"`
}

// MemberResponse mirrors the mobile client's `ChurchMember` shape.
type MemberResponse struct {
	ID               uuid.UUID  `json:"id"`
	FullName         string     `json:"fullName"`
	Email            string     `json:"email,omitempty"`
	Phone            string     `json:"phone"`
	PhotoURL         string     `json:"photoURL,omitempty"`
	Department       string     `json:"department"`
	Role             string     `json:"role"`
	Status           string     `json:"status"`
	BoundDeviceID    string     `json:"boundDeviceId"`
	RegisteredAt     time.Time  `json:"registeredAt"`
	IsFaceEnrolled   bool       `json:"isFaceEnrolled"`
	FaceEnrolledAt   *time.Time `json:"faceEnrolledAt,omitempty"`
	AssignedShiftID  string     `json:"assignedShiftId,omitempty"`
	TamperingStrikes int32      `json:"tamperingStrikes"`
	FlagReason       string     `json:"flagReason,omitempty"`
	OrganizationID   uuid.UUID  `json:"organizationId"`
}

// ToResponse renders a membership for API responses. includeFacePhoto opts in
// to the enrolled reference photo (only the owner should receive it).
func (m *Membership) ToResponse(includeFacePhoto bool) MemberResponse {
	resp := MemberResponse{
		ID:               m.ID,
		FullName:         m.FullName,
		Email:            m.Email,
		Phone:            m.Phone,
		Department:       m.Department,
		Role:             m.Role,
		Status:           m.Status,
		RegisteredAt:     m.CreatedAt,
		IsFaceEnrolled:   m.IsFaceEnrolled,
		FaceEnrolledAt:   m.FaceEnrolledAt,
		TamperingStrikes: m.TamperingStrike,
		OrganizationID:   m.OrganizationID,
	}

	if m.BoundDeviceID != nil {
		resp.BoundDeviceID = *m.BoundDeviceID
	}

	if m.AssignedShiftID != nil {
		resp.AssignedShiftID = *m.AssignedShiftID
	}

	if m.FlagReason != nil {
		resp.FlagReason = *m.FlagReason
	}

	if includeFacePhoto && m.FacePhotoURL != nil {
		resp.PhotoURL = *m.FacePhotoURL
	}

	return resp
}

type DeviceBinding struct {
	DeviceID       string    `json:"deviceId" db:"device_id"`
	OrganizationID uuid.UUID `json:"organizationId" db:"organization_id"`
	UserID         uuid.UUID `json:"userId" db:"user_id"`
	BoundAt        time.Time `json:"boundAt" db:"bound_at"`
}
