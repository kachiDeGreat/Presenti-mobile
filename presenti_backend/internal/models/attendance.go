package models

import (
	"time"
	"uuid"
)

const (
	AttendanceOnTime = "ON_TIME"
	AttendanceLate   = "LATE"

	MethodWifiBSSID   = "WIFI_BSSID"
	MethodGeoFallback = "GEO_FALLBACK"

	NotificationClockTampering = "CLOCK_TAMPERING"
	NotificationSecurityAlert  = "SECURITY_ALERT"
)

type Attendance struct {
	ID                 uuid.UUID  `json:"id" db:"id"`
	OrganizationID     uuid.UUID  `json:"organizationId" db:"organization_id"`
	MembershipID       uuid.UUID  `json:"membershipId" db:"membership_id"`
	UserID             uuid.UUID  `json:"userId" db:"user_id"`
	ServiceDate        time.Time  `json:"serviceDate" db:"service_date"`
	PunchedAt          time.Time  `json:"punchedAt" db:"punched_at"`
	SignedOutAt        *time.Time `json:"signedOutAt,omitempty" db:"signed_out_at"`
	AttendanceStatus   string     `json:"attendanceStatus" db:"attendance_status"`
	VerificationMethod string     `json:"verificationMethod" db:"verification_method"`
	BSSIDDetected      *string    `json:"bssidDetected,omitempty" db:"bssid_detected"`
	Latitude           *float64   `json:"latitude,omitempty" db:"latitude"`
	Longitude          *float64   `json:"longitude,omitempty" db:"longitude"`
	DistanceMeters     *float64   `json:"distanceMeters,omitempty" db:"distance_meters"`
	DeviceID           *string    `json:"deviceId,omitempty" db:"device_id"`
	BiometricVerified  bool       `json:"biometricVerified" db:"biometric_verified"`
	FaceVerified       bool       `json:"faceVerified" db:"face_verified"`
	FaceConfidence     *float64   `json:"faceConfidence,omitempty" db:"face_confidence"`
	FaceVerificationID *uuid.UUID `json:"faceVerificationId,omitempty" db:"face_verification_id"`
	ClientPunchID      string     `json:"clientPunchId" db:"client_punch_id"`
	CreatedAt          time.Time  `json:"createdAt" db:"created_at"`
}

// AttendanceResponse mirrors the mobile client's `TodayPunchRecord`.
type AttendanceResponse struct {
	ID                 uuid.UUID  `json:"id"`
	MemberID           uuid.UUID  `json:"memberId"`
	ServiceDate        string     `json:"serviceDate"`
	PunchedAt          time.Time  `json:"punchedAt"`
	DisplayTime        string     `json:"displayTime"`
	SignedOutAt        *time.Time `json:"signedOutAt,omitempty"`
	SignOutDisplayTime string     `json:"signOutDisplayTime,omitempty"`
	AttendanceStatus   string     `json:"attendanceStatus"`
	VerificationMethod string     `json:"verificationMethod"`
	BSSIDDetected      string     `json:"bssidDetected,omitempty"`
	Latitude           *float64   `json:"latitude,omitempty"`
	Longitude          *float64   `json:"longitude,omitempty"`
	DistanceMeters     *float64   `json:"distanceMeters,omitempty"`
	DeviceID           string     `json:"deviceId,omitempty"`
	FaceVerified       bool       `json:"faceVerified"`
	FaceConfidence     *float64   `json:"faceConfidence,omitempty"`
	FaceVerificationID *uuid.UUID `json:"faceVerificationId,omitempty"`
	ClientPunchID      string     `json:"clientPunchId"`
	Status             string     `json:"status"`
}

const displayTimeLayout = "03:04:05 PM"

func (a *Attendance) ToResponse() AttendanceResponse {
	resp := AttendanceResponse{
		ID:                 a.ID,
		MemberID:           a.MembershipID,
		ServiceDate:        a.ServiceDate.Format("2006-01-02"),
		PunchedAt:          a.PunchedAt,
		DisplayTime:        a.PunchedAt.Format(displayTimeLayout),
		SignedOutAt:        a.SignedOutAt,
		AttendanceStatus:   a.AttendanceStatus,
		VerificationMethod: a.VerificationMethod,
		Latitude:           a.Latitude,
		Longitude:          a.Longitude,
		DistanceMeters:     a.DistanceMeters,
		FaceVerified:       a.FaceVerified,
		FaceConfidence:     a.FaceConfidence,
		FaceVerificationID: a.FaceVerificationID,
		ClientPunchID:      a.ClientPunchID,
		Status:             "SYNCED",
	}

	if a.BSSIDDetected != nil {
		resp.BSSIDDetected = *a.BSSIDDetected
	}

	if a.DeviceID != nil {
		resp.DeviceID = *a.DeviceID
	}

	if a.SignedOutAt != nil {
		resp.SignOutDisplayTime = a.SignedOutAt.Format(displayTimeLayout)
	}

	return resp
}

type Notification struct {
	ID             uuid.UUID  `json:"id" db:"id"`
	OrganizationID uuid.UUID  `json:"organizationId" db:"organization_id"`
	AdminUserID    *uuid.UUID `json:"adminUserId,omitempty" db:"admin_user_id"`
	Type           string     `json:"type" db:"type"`
	MembershipID   *uuid.UUID `json:"membershipId,omitempty" db:"membership_id"`
	MemberName     string     `json:"memberName" db:"member_name"`
	Department     string     `json:"department" db:"department"`
	Reason         string     `json:"reason" db:"reason"`
	Strikes        int32      `json:"strikes" db:"strikes"`
	ReadAt         *time.Time `json:"readAt,omitempty" db:"read_at"`
	CreatedAt      time.Time  `json:"createdAt" db:"created_at"`
}
