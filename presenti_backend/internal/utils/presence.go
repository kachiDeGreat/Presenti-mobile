package utils

import (
	"encoding/json"
	"math"
	"strconv"
	"time"

	"presenti/internal/models"
)

const earthRadiusMeters = 6371000.0

// Window is the resolved travel window for one service day.
type Window struct {
	Enabled          bool
	Reason           string
	Open             string
	Cutoff           string
	SignOut          string
	AllowLate        bool
	MandatorySignOut bool
}

// ParsePolicySettings decodes the stored JSONB. Invalid or empty payloads yield
// zero-value settings rather than an error, so a misconfigured organization is
// handled by the evaluator instead of crashing a punch.
func ParsePolicySettings(raw []byte) models.Schedule {
	var schedule models.Schedule

	if len(raw) == 0 {
		return schedule
	}

	if err := json.Unmarshal(raw, &schedule); err != nil {
		return models.Schedule{}
	}

	return schedule
}

// DistanceMeters returns the great-circle distance between two coordinates.
func DistanceMeters(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180

	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad

	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*
			math.Sin(dLon/2)*math.Sin(dLon/2)

	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))

	return earthRadiusMeters * c
}

// WithinGeofence reports whether the point is inside the configured radius.
// A radius of zero means the geofence is unconfigured.
func WithinGeofence(
	orgLat, orgLon, orgRadius float64,
	lat, lon float64,
) (bool, float64) {
	if orgRadius <= 0 {
		return false, 0
	}

	distance := DistanceMeters(orgLat, orgLon, lat, lon)

	return distance <= orgRadius, distance
}

func dayKey(day time.Weekday) string {
	return strconv.Itoa(int(day))
}

func containsDay(days []int, day time.Weekday) bool {
	for _, candidate := range days {
		if candidate == int(day) {
			return true
		}
	}

	return false
}

// WindowForDay resolves the window that applies to a punch.
//
// at must already be in the organization's timezone; callers convert before
// calling. shiftID is the worker's assigned shift and is only used by the
// multi-shift modes.
func WindowForDay(
	schedule models.Schedule,
	day time.Weekday,
	shiftID string,
) Window {
	// An unconfigured organization keeps the historical lenient behaviour: any
	// punch is accepted so a policy mistake cannot lock everyone out.
	if schedule.Mode == "" {
		return Window{Enabled: true}
	}

	if len(schedule.ServiceDays) > 0 && !containsDay(schedule.ServiceDays, day) {
		return Window{
			Enabled: false,
			Reason:  "Today is not a service day",
		}
	}

	window := Window{Enabled: true, AllowLate: schedule.AllowLateCheckIn}

	key := dayKey(day)

	switch schedule.Mode {
	case models.ScheduleModeUnified:
		window.Open = schedule.WindowOpen
		window.Cutoff = schedule.OnTimeCutoff
		window.SignOut = schedule.SignOutOpen
		window.MandatorySignOut = schedule.MandatorySignOut

	case models.ScheduleModePerDay:
		entry, ok := schedule.PerDay[key]
		if !ok {
			return Window{
				Enabled: false,
				Reason:  "No attendance window is configured for today",
			}
		}

		window.Open = entry.WindowOpen
		window.Cutoff = entry.OnTimeCutoff
		window.SignOut = entry.SignOutOpen
		window.MandatorySignOut = entry.MandatorySignOut

	case models.ScheduleModeSameDaily, models.ScheduleModeVaryByDay:
		shift, ok, reason := resolveShift(schedule, key, shiftID)
		if !ok {
			return Window{Enabled: false, Reason: reason}
		}

		window.Open = shift.Open
		window.Cutoff = shift.Cutoff
		window.SignOut = shift.SignOut
		window.MandatorySignOut = shift.RequireSignOutAtShiftEnd

	default:
		return Window{
			Enabled: false,
			Reason:  "The organization attendance policy is not configured",
		}
	}

	return window
}

func resolveShift(
	schedule models.Schedule,
	key string,
	shiftID string,
) (models.Shift, bool, string) {
	if shiftID == "" {
		return models.Shift{}, false, "No shift is assigned to your account"
	}

	shift, ok := schedule.ShiftByID(shiftID)
	if !ok {
		return models.Shift{}, false, "Your assigned shift no longer exists"
	}

	if !shift.Enabled {
		return models.Shift{}, false, "Your shift is currently disabled"
	}

	if schedule.Mode == models.ScheduleModeVaryByDay {
		listed := false
		for _, id := range schedule.PerDayShifts[key] {
			if id == shift.ID {
				listed = true
				break
			}
		}

		if !listed {
			return models.Shift{}, false, shift.Name + " is not scheduled today"
		}
	}

	return shift, true, ""
}

// EvaluatePunch decides whether a punch is punctual, late, or outside the
// window entirely. at must be in the organization's timezone.
func EvaluatePunch(
	schedule models.Schedule,
	at time.Time,
	shiftID string,
) (status string, allowed bool, reason string) {
	window := WindowForDay(schedule, at.Weekday(), shiftID)

	if !window.Enabled {
		return "", false, window.Reason
	}

	open, hasOpen := models.ClockMinutes(window.Open)
	cutoff, hasCutoff := models.ClockMinutes(window.Cutoff)

	if !hasOpen || !hasCutoff {
		// Unconfigured windows must not block attendance.
		return models.AttendanceOnTime, true, ""
	}

	nowMinutes := at.Hour()*60 + at.Minute()

	if nowMinutes < open {
		return "", false, "Attendance opens at " + window.Open
	}

	if nowMinutes <= cutoff {
		return models.AttendanceOnTime, true, ""
	}

	if window.AllowLate {
		return models.AttendanceLate, true, ""
	}

	return "", false, "The attendance window closed at " + window.Cutoff
}

// SignOutAllowed reports whether a sign-out punch is permitted right now.
func SignOutAllowed(
	schedule models.Schedule,
	at time.Time,
	shiftID string,
) (bool, string) {
	window := WindowForDay(schedule, at.Weekday(), shiftID)

	if !window.Enabled {
		return false, window.Reason
	}

	starts, hasStart := models.ClockMinutes(window.SignOut)
	if !hasStart {
		// No sign-out window configured: sign-out is always permitted.
		return true, ""
	}

	nowMinutes := at.Hour()*60 + at.Minute()
	if nowMinutes < starts {
		return false, "Sign-out opens at " + window.SignOut
	}

	return true, ""
}
