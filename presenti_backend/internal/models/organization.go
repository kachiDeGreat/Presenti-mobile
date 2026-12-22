package models

import (
	"encoding/json"
	"time"
	"uuid"
)

const (
	VerificationModeHybrid       = "HYBRID"
	VerificationModeGeofenceOnly = "GEOFENCE_ONLY"
)

// Organization is the Presenti tenant. Field names mirror the mobile client's
// `Organization` type so responses can be consumed without remapping.
type Organization struct {
	ID                           uuid.UUID `json:"id" db:"id"`
	Code                         string    `json:"churchCode" db:"code"`
	Name                         string    `json:"churchName" db:"name"`
	Branch                       string    `json:"branchName" db:"branch"`
	Country                      string    `json:"country" db:"country"`
	Region                       *string   `json:"region,omitempty" db:"region"`
	City                         *string   `json:"city,omitempty" db:"city"`
	Timezone                     string    `json:"timezone" db:"timezone"`
	AdminName                    string    `json:"adminName" db:"admin_name"`
	AdminEmail                   string    `json:"adminEmail" db:"admin_email"`
	AdminPhone                   string    `json:"adminPhone" db:"admin_phone"`
	VerificationMode             string    `json:"verificationMode" db:"verification_mode"`
	SSIDHint                     string    `json:"ssidHint" db:"ssid_hint"`
	TargetBSSID                  string    `json:"targetBssid" db:"target_bssid"`
	Latitude                     float64   `json:"latitude" db:"latitude"`
	Longitude                    float64   `json:"longitude" db:"longitude"`
	RadiusMeters                 int32     `json:"radiusMeters" db:"radius_meters"`
	IsCalibrated                 bool      `json:"isCalibrated" db:"is_calibrated"`
	PolicySettings               []byte    `json:"policySettings" db:"policy_settings"`
	ScheduleMode                 string    `json:"scheduleMode" db:"schedule_mode"`
	FaceVerificationRequired     bool      `json:"faceVerificationRequired" db:"face_verification_required"`
	AllowDeviceBiometricFallback bool      `json:"allowDeviceBiometricFallback" db:"allow_device_biometric_fallback"`
	CreatedAt                    time.Time `json:"createdAt" db:"created_at"`
	UpdatedAt                    time.Time `json:"updatedAt" db:"updated_at"`
}

// BeaconConfig and GeoFallback preserve the nested shape the mobile app uses.
type BeaconConfig struct {
	SSIDHint         string `json:"ssidHint"`
	TargetBSSID      string `json:"targetBssid"`
	VerificationMode string `json:"verificationMode,omitempty"`
}

type GeoFallback struct {
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	RadiusMeters int32   `json:"radiusMeters"`
	IsConfigured bool    `json:"isConfigured"`
	IsCalibrated bool    `json:"isCalibrated"`
}

// OrganizationResponse is the wire representation returned to the app.
type OrganizationResponse struct {
	ID                           uuid.UUID    `json:"id"`
	ChurchName                   string       `json:"churchName"`
	BranchName                   string       `json:"branchName"`
	ChurchCode                   string       `json:"churchCode"`
	Country                      string       `json:"country"`
	Region                       string       `json:"region,omitempty"`
	City                         string       `json:"city,omitempty"`
	Timezone                     string       `json:"timezone"`
	AdminName                    string       `json:"adminName,omitempty"`
	AdminEmail                   string       `json:"adminEmail,omitempty"`
	AdminPhone                   string       `json:"adminPhone,omitempty"`
	Departments                  []string     `json:"departments"`
	BeaconConfig                 BeaconConfig `json:"beaconConfig"`
	GeoFallback                  GeoFallback  `json:"geoFallback"`
	IsCalibrated                 bool         `json:"isCalibrated"`
	VerificationMode             string       `json:"verificationMode"`
	ScheduleMode                 string       `json:"scheduleMode"`
	Schedule                     Schedule     `json:"schedule"`
	FaceVerificationRequired     bool         `json:"faceVerificationRequired"`
	AllowDeviceBiometricFallback bool         `json:"allowDeviceBiometricFallback"`
	CreatedAt                    time.Time    `json:"createdAt"`
}

func (o *Organization) ToResponse(departments []string) OrganizationResponse {
	if departments == nil {
		departments = []string{}
	}

	var schedule Schedule
	if len(o.PolicySettings) > 0 {
		_ = json.Unmarshal(o.PolicySettings, &schedule)
	}

	response := OrganizationResponse{
		ID:          o.ID,
		ChurchName:  o.Name,
		BranchName:  o.Branch,
		ChurchCode:  o.Code,
		Country:     o.Country,
		Timezone:    o.Timezone,
		AdminName:   o.AdminName,
		AdminEmail:  o.AdminEmail,
		AdminPhone:  o.AdminPhone,
		Departments: departments,
		BeaconConfig: BeaconConfig{
			SSIDHint:         o.SSIDHint,
			TargetBSSID:      o.TargetBSSID,
			VerificationMode: o.VerificationMode,
		},
		GeoFallback: GeoFallback{
			Latitude:     o.Latitude,
			Longitude:    o.Longitude,
			RadiusMeters: o.RadiusMeters,
			IsConfigured: o.RadiusMeters > 0,
			IsCalibrated: o.IsCalibrated,
		},
		IsCalibrated:                 o.IsCalibrated,
		VerificationMode:             o.VerificationMode,
		ScheduleMode:                 o.ScheduleMode,
		Schedule:                     schedule,
		FaceVerificationRequired:     o.FaceVerificationRequired,
		AllowDeviceBiometricFallback: o.AllowDeviceBiometricFallback,
		CreatedAt:                    o.CreatedAt,
	}

	if o.Region != nil {
		response.Region = *o.Region
	}

	if o.City != nil {
		response.City = *o.City
	}

	return response
}

type Department struct {
	ID             uuid.UUID `json:"id" db:"id"`
	OrganizationID uuid.UUID `json:"organizationId" db:"organization_id"`
	Name           string    `json:"name" db:"name"`
	CreatedAt      time.Time `json:"createdAt" db:"created_at"`
}
