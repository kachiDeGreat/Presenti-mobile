package services

import (
	"strings"

	"presenti/internal/models"
	"presenti/internal/utils"
)

// PresenceInput is the evidence a device presents at punch time.
type PresenceInput struct {
	Latitude  *float64
	Longitude *float64
	BSSID     string
}

// PresenceResult explains how presence was confirmed.
type PresenceResult struct {
	Method         string
	DistanceMeters *float64
	BSSIDDetected  string
}

type PresenceService struct{}

func NewPresenceService() *PresenceService {
	return &PresenceService{}
}

func normalizeBSSID(value string) string {
	cleaned := strings.ToLower(strings.TrimSpace(value))
	cleaned = strings.ReplaceAll(cleaned, ":", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")

	return cleaned
}

// Verify checks the submitted evidence against the organization's configured
// anchors. Router BSSID wins when configured (Android), otherwise the GPS
// geofence is used. Unconfigured anchors fail closed.
func (s *PresenceService) Verify(
	org *models.Organization,
	input PresenceInput,
) (*PresenceResult, error) {
	target := normalizeBSSID(org.TargetBSSID)

	if org.VerificationMode == models.VerificationModeHybrid && target != "" {
		detected := normalizeBSSID(input.BSSID)
		if detected != "" && detected == target {
			return &PresenceResult{
				Method:        models.MethodWifiBSSID,
				BSSIDDetected: strings.TrimSpace(input.BSSID),
			}, nil
		}
	}

	if org.RadiusMeters <= 0 {
		return nil, ErrPresenceUnconfigured
	}

	if input.Latitude == nil || input.Longitude == nil {
		return nil, ErrInvalidCoordinates
	}

	inside, distance := utils.WithinGeofence(
		org.Latitude,
		org.Longitude,
		float64(org.RadiusMeters),
		*input.Latitude,
		*input.Longitude,
	)

	if !inside {
		return nil, ErrOutsideGeofence
	}

	return &PresenceResult{
		Method:         models.MethodGeoFallback,
		DistanceMeters: &distance,
	}, nil
}
