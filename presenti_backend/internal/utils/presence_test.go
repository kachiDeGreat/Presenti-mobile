package utils

import (
	"testing"
	"time"

	"presenti/internal/models"
)

func TestDistanceMeters(t *testing.T) {
	if got := DistanceMeters(6.4478, 3.4723, 6.4478, 3.4723); got != 0 {
		t.Fatalf("identical points should be 0, got %v", got)
	}

	got := DistanceMeters(0, 0, 1, 0)
	if got < 111000 || got > 111500 {
		t.Fatalf("unexpected distance for one degree of latitude: %v", got)
	}
}

func TestWithinGeofence(t *testing.T) {
	inside, distance := WithinGeofence(6.4478, 3.4723, 100, 6.4478, 3.4724)
	if !inside {
		t.Fatalf("expected point inside the fence, distance=%v", distance)
	}

	outside, _ := WithinGeofence(6.4478, 3.4723, 10, 6.5, 3.6)
	if outside {
		t.Fatal("expected distant point outside the fence")
	}

	unconfigured, _ := WithinGeofence(6.4478, 3.4723, 0, 6.4478, 3.4723)
	if unconfigured {
		t.Fatal("a zero radius means unconfigured and must not pass")
	}
}

func at(day time.Weekday, hour, minute int) time.Time {
	// 2026-12-06 is a Sunday, so offset from it.
	base := time.Date(2026, 12, 6, hour, minute, 0, 0, time.UTC)
	return base.AddDate(0, 0, int(day))
}

func TestUnifiedWindow(t *testing.T) {
	schedule := models.Schedule{
		Mode:             models.ScheduleModeUnified,
		WindowOpen:       "07:00",
		OnTimeCutoff:     "07:30",
		SignOutOpen:      "17:00",
		MandatorySignOut: true,
		ServiceDays:      []int{0, 3, 6},
	}

	status, allowed, _ := EvaluatePunch(schedule, at(time.Sunday, 7, 15), "")
	if !allowed || status != models.AttendanceOnTime {
		t.Fatalf("expected on-time, got %q allowed=%v", status, allowed)
	}

	_, allowed, reason := EvaluatePunch(schedule, at(time.Sunday, 7, 31), "")
	if allowed || reason == "" {
		t.Fatalf("expected blocked after cutoff, got allowed=%v reason=%q", allowed, reason)
	}

	_, allowed, reason = EvaluatePunch(schedule, at(time.Monday, 7, 15), "")
	if allowed || reason == "" {
		t.Fatalf("Monday is not a service day, got allowed=%v reason=%q", allowed, reason)
	}
}

func TestUnifiedAllowsLate(t *testing.T) {
	schedule := models.Schedule{
		Mode:             models.ScheduleModeUnified,
		WindowOpen:       "07:00",
		OnTimeCutoff:     "07:30",
		AllowLateCheckIn: true,
	}

	status, allowed, _ := EvaluatePunch(schedule, at(time.Sunday, 8, 5), "")
	if !allowed || status != models.AttendanceLate {
		t.Fatalf("expected late, got %q allowed=%v", status, allowed)
	}
}

func TestPerDayWindows(t *testing.T) {
	schedule := models.Schedule{
		Mode:        models.ScheduleModePerDay,
		ServiceDays: []int{0, 3},
		PerDay: map[string]models.DayWindow{
			"0": {WindowOpen: "08:00", OnTimeCutoff: "08:15", SignOutOpen: "12:00", MandatorySignOut: true},
			"3": {WindowOpen: "18:00", OnTimeCutoff: "18:30"},
		},
	}

	status, allowed, _ := EvaluatePunch(schedule, at(time.Sunday, 8, 10), "")
	if !allowed || status != models.AttendanceOnTime {
		t.Fatalf("expected on-time Sunday, got %q allowed=%v", status, allowed)
	}

	_, allowed, reason := EvaluatePunch(schedule, at(time.Wednesday, 8, 10), "")
	if allowed {
		t.Fatal("Wednesday 08:10 is outside its 18:00 window and must be blocked")
	}
	if reason == "" {
		t.Fatal("expected a reason")
	}

	// Tuesday is not in service_days at all.
	_, allowed, _ = EvaluatePunch(schedule, at(time.Tuesday, 8, 10), "")
	if allowed {
		t.Fatal("Tuesday is not a service day")
	}
}

func TestSameDailyShifts(t *testing.T) {
	schedule := models.Schedule{
		EnableMultiShift: true,
		Mode:             models.ScheduleModeSameDaily,
		ServiceDays:      []int{0, 1, 2, 3, 4, 5, 6},
		Shifts: []models.Shift{
			{ID: "MORNING", Name: "Morning", Enabled: true, Open: "06:00", Cutoff: "06:30", SignOut: "14:00", RequireSignOutAtShiftEnd: true},
			{ID: "NIGHT", Name: "Night", Enabled: false, Open: "21:00", Cutoff: "21:30", SignOut: "05:00"},
		},
	}

	status, allowed, _ := EvaluatePunch(schedule, at(time.Friday, 6, 10), "MORNING")
	if !allowed || status != models.AttendanceOnTime {
		t.Fatalf("expected on-time for MORNING, got %q allowed=%v", status, allowed)
	}

	_, allowed, reason := EvaluatePunch(schedule, at(time.Friday, 21, 10), "NIGHT")
	if allowed || reason == "" {
		t.Fatalf("disabled shift must be blocked, got allowed=%v reason=%q", allowed, reason)
	}

	_, allowed, reason = EvaluatePunch(schedule, at(time.Friday, 6, 10), "")
	if allowed || reason == "" {
		t.Fatalf("missing shift assignment must be blocked, got allowed=%v reason=%q", allowed, reason)
	}

	_, allowed, _ = EvaluatePunch(schedule, at(time.Friday, 6, 10), "AFTERNOON")
	if allowed {
		t.Fatal("unknown shift must be blocked")
	}
}

func TestVaryByDayShifts(t *testing.T) {
	schedule := models.Schedule{
		EnableMultiShift: true,
		Mode:             models.ScheduleModeVaryByDay,
		ServiceDays:      []int{0, 5},
		Shifts: []models.Shift{
			{ID: "MORNING", Name: "Morning", Enabled: true, Open: "06:00", Cutoff: "06:30"},
			{ID: "NIGHT", Name: "Night", Enabled: true, Open: "21:00", Cutoff: "21:30"},
		},
		PerDayShifts: map[string][]string{
			"0": {"MORNING", "NIGHT"},
			"5": {"MORNING"},
		},
	}

	if _, allowed, _ := EvaluatePunch(schedule, at(time.Sunday, 21, 10), "NIGHT"); !allowed {
		t.Fatal("NIGHT is scheduled on Sunday and must be allowed")
	}

	_, allowed, reason := EvaluatePunch(schedule, at(time.Friday, 21, 10), "NIGHT")
	if allowed {
		t.Fatal("NIGHT is not scheduled on Friday and must be blocked")
	}
	if reason != "Night is not scheduled today" {
		t.Fatalf("unexpected reason %q", reason)
	}
}

func TestUnconfiguredScheduleIsLenient(t *testing.T) {
	status, allowed, _ := EvaluatePunch(models.Schedule{}, at(time.Sunday, 3, 0), "")
	if !allowed || status != models.AttendanceOnTime {
		t.Fatalf("empty policy must allow the punch, got %q allowed=%v", status, allowed)
	}
}

func TestSignOutRules(t *testing.T) {
	schedule := models.Schedule{
		Mode:             models.ScheduleModeUnified,
		WindowOpen:       "07:00",
		OnTimeCutoff:     "07:30",
		SignOutOpen:      "17:00",
		MandatorySignOut: true,
	}

	if allowed, _ := SignOutAllowed(schedule, at(time.Sunday, 16, 0), ""); allowed {
		t.Fatal("sign-out before the window must be rejected")
	}

	if allowed, _ := SignOutAllowed(schedule, at(time.Sunday, 17, 30), ""); !allowed {
		t.Fatal("sign-out inside the window must be allowed")
	}

	// Mandatory sign-out with no configured time never happens (validation
	// rejects it), but the evaluator must stay lenient at runtime.
	lenient := models.Schedule{
		Mode:         models.ScheduleModeUnified,
		WindowOpen:   "07:00",
		OnTimeCutoff: "07:30",
	}

	if allowed, _ := SignOutAllowed(lenient, at(time.Sunday, 9, 0), ""); !allowed {
		t.Fatal("sign-out with no window must be allowed")
	}
}

func TestParsePolicySettings(t *testing.T) {
	schedule := ParsePolicySettings([]byte(`{"mode":"UNIFIED","window_open":"06:45","on_time_cutoff":"07:00"}`))
	if schedule.WindowOpen != "06:45" {
		t.Fatalf("expected decoded window, got %+v", schedule)
	}

	invalid := ParsePolicySettings([]byte("{not json"))
	if invalid.Mode != "" {
		t.Fatalf("invalid payload must yield zero settings, got %+v", invalid)
	}
}
