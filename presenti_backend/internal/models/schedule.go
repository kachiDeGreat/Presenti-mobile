package models

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Schedule modes. Which pair is legal depends on EnableMultiShift.
const (
	ScheduleModeUnified   = "UNIFIED"
	ScheduleModePerDay    = "PER_DAY"
	ScheduleModeSameDaily = "SAME_DAILY"
	ScheduleModeVaryByDay = "VARY_BY_DAY"
)

var shiftIDPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)

// ErrScheduleInvalid wraps every schedule validation failure.
var ErrScheduleInvalid = errors.New("invalid schedule")

func scheduleError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrScheduleInvalid, fmt.Sprintf(format, args...))
}

// ClockMinutes parses "HH:MM" (24h) into minutes since midnight.
func ClockMinutes(value string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, false
	}

	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, false
	}

	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, false
	}

	return hour*60 + minute, true
}

// DayWindow is a per-weekday window used when EnableMultiShift is false and
// Mode is PER_DAY.
type DayWindow struct {
	WindowOpen       string `json:"window_open"`
	OnTimeCutoff     string `json:"on_time_cutoff"`
	SignOutOpen      string `json:"sign_out_open,omitempty"`
	MandatorySignOut bool   `json:"mandatory_sign_out"`
}

// Shift is one named window in a multi-shift organization. IDs are stable and
// referenced by memberships.assigned_shift_id.
type Shift struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Enabled                  bool   `json:"enabled"`
	Open                     string `json:"open"`
	Cutoff                   string `json:"cutoff"`
	SignOut                  string `json:"sign_out,omitempty"`
	RequireSignOutAtShiftEnd bool   `json:"require_sign_out_at_shift_end"`
}

// Schedule is the canonical organization arrival policy, stored verbatim in
// organizations.policy_settings (JSONB). Field names are snake_case on the
// wire and in storage.
type Schedule struct {
	EnableMultiShift bool   `json:"enable_multi_shift"`
	Mode             string `json:"mode"`
	AllowLateCheckIn bool   `json:"allow_late_check_in"`
	ServiceDays      []int  `json:"service_days,omitempty"`

	// UNIFIED (EnableMultiShift == false)
	WindowOpen       string `json:"window_open,omitempty"`
	OnTimeCutoff     string `json:"on_time_cutoff,omitempty"`
	SignOutOpen      string `json:"sign_out_open,omitempty"`
	MandatorySignOut bool   `json:"mandatory_sign_out,omitempty"`

	// PER_DAY (EnableMultiShift == false)
	PerDay map[string]DayWindow `json:"per_day,omitempty"`

	// SAME_DAILY / VARY_BY_DAY (EnableMultiShift == true)
	Shifts       []Shift             `json:"shifts,omitempty"`
	PerDayShifts map[string][]string `json:"per_day_shifts,omitempty"`
}

// Normalize trims, upper-cases identifiers and derives service_days for
// VARY_BY_DAY so there is a single source of truth for the active days.
func (s *Schedule) Normalize() {
	s.Mode = strings.ToUpper(strings.TrimSpace(s.Mode))

	s.WindowOpen = strings.TrimSpace(s.WindowOpen)
	s.OnTimeCutoff = strings.TrimSpace(s.OnTimeCutoff)
	s.SignOutOpen = strings.TrimSpace(s.SignOutOpen)

	if s.PerDay != nil {
		normalized := make(map[string]DayWindow, len(s.PerDay))
		for key, day := range s.PerDay {
			day.WindowOpen = strings.TrimSpace(day.WindowOpen)
			day.OnTimeCutoff = strings.TrimSpace(day.OnTimeCutoff)
			day.SignOutOpen = strings.TrimSpace(day.SignOutOpen)
			normalized[strings.TrimSpace(key)] = day
		}

		s.PerDay = normalized
	}

	for i := range s.Shifts {
		s.Shifts[i].ID = strings.ToUpper(strings.TrimSpace(s.Shifts[i].ID))
		s.Shifts[i].Name = strings.TrimSpace(s.Shifts[i].Name)
		s.Shifts[i].Open = strings.TrimSpace(s.Shifts[i].Open)
		s.Shifts[i].Cutoff = strings.TrimSpace(s.Shifts[i].Cutoff)
		s.Shifts[i].SignOut = strings.TrimSpace(s.Shifts[i].SignOut)
	}

	if s.PerDayShifts != nil {
		normalized := make(map[string][]string, len(s.PerDayShifts))
		for key, ids := range s.PerDayShifts {
			cleaned := make([]string, 0, len(ids))
			for _, id := range ids {
				cleaned = append(cleaned, strings.ToUpper(strings.TrimSpace(id)))
			}

			normalized[strings.TrimSpace(key)] = cleaned
		}

		s.PerDayShifts = normalized
	}

	if s.EnableMultiShift && s.Mode == ScheduleModeVaryByDay {
		days := make([]int, 0, len(s.PerDayShifts))
		for key := range s.PerDayShifts {
			day, err := strconv.Atoi(key)
			if err != nil {
				continue
			}

			days = append(days, day)
		}

		sort.Ints(days)
		s.ServiceDays = days
	}

	if s.ServiceDays != nil {
		days := append([]int(nil), s.ServiceDays...)
		sort.Ints(days)
		s.ServiceDays = days
	}
}

// ShiftByID returns the definition of a shift, if present.
func (s Schedule) ShiftByID(id string) (Shift, bool) {
	for _, shift := range s.Shifts {
		if shift.ID == id {
			return shift, true
		}
	}

	return Shift{}, false
}

// Validate enforces the full schema. It assumes Normalize has been applied.
func (s *Schedule) Validate() error {
	if s.EnableMultiShift {
		return s.validateShiftMode()
	}

	return s.validateFixedMode()
}

func (s *Schedule) validateFixedMode() error {
	switch s.Mode {
	case ScheduleModeUnified:
	case ScheduleModePerDay:
	default:
		return scheduleError("mode must be UNIFIED or PER_DAY when enable_multi_shift is false")
	}

	if len(s.Shifts) > 0 || len(s.PerDayShifts) > 0 {
		return scheduleError("shifts and per_day_shifts are not allowed when enable_multi_shift is false")
	}

	if err := validateServiceDays(s.ServiceDays); err != nil {
		return err
	}

	if s.Mode == ScheduleModeUnified {
		if s.PerDay != nil && len(s.PerDay) > 0 {
			return scheduleError("per_day is not allowed when mode is UNIFIED")
		}

		if err := validateWindow(s.WindowOpen, s.OnTimeCutoff, "window_open"); err != nil {
			return err
		}

		return validateSignOut(
			s.MandatorySignOut,
			s.SignOutOpen,
			"sign_out_open",
		)
	}

	if len(s.PerDay) == 0 {
		return scheduleError("per_day is required when mode is PER_DAY")
	}

	for _, day := range s.ServiceDays {
		key := strconv.Itoa(day)
		window, ok := s.PerDay[key]
		if !ok {
			return scheduleError("per_day is missing an entry for day %s", key)
		}

		if err := validateWindow(
			window.WindowOpen,
			window.OnTimeCutoff,
			fmt.Sprintf("per_day[%s].window_open", key),
		); err != nil {
			return err
		}

		if err := validateSignOut(
			window.MandatorySignOut,
			window.SignOutOpen,
			fmt.Sprintf("per_day[%s].sign_out_open", key),
		); err != nil {
			return err
		}
	}

	for key := range s.PerDay {
		day, err := strconv.Atoi(key)
		if err != nil || day < 0 || day > 6 {
			return scheduleError("per_day key %q must be 0-6", key)
		}
	}

	return nil
}

func (s *Schedule) validateShiftMode() error {
	switch s.Mode {
	case ScheduleModeSameDaily, ScheduleModeVaryByDay:
	default:
		return scheduleError("mode must be SAME_DAILY or VARY_BY_DAY when enable_multi_shift is true")
	}

	if s.WindowOpen != "" || s.OnTimeCutoff != "" || s.SignOutOpen != "" || s.MandatorySignOut {
		return scheduleError("window_open, on_time_cutoff, sign_out_open and mandatory_sign_out are not allowed when enable_multi_shift is true")
	}

	if len(s.PerDay) > 0 {
		return scheduleError("per_day is not allowed when enable_multi_shift is true")
	}

	if len(s.Shifts) == 0 {
		return scheduleError("shifts is required when enable_multi_shift is true")
	}

	seen := make(map[string]struct{}, len(s.Shifts))

	for _, shift := range s.Shifts {
		if !shiftIDPattern.MatchString(shift.ID) {
			return scheduleError("shift id %q must be UPPER_SNAKE (2-40 chars)", shift.ID)
		}

		if _, exists := seen[shift.ID]; exists {
			return scheduleError("duplicate shift id %q", shift.ID)
		}

		seen[shift.ID] = struct{}{}

		if strings.TrimSpace(shift.Name) == "" {
			return scheduleError("shift %q requires a name", shift.ID)
		}

		if err := validateWindow(shift.Open, shift.Cutoff, fmt.Sprintf("shifts[%s].open", shift.ID)); err != nil {
			return err
		}

		if err := validateSignOut(
			shift.RequireSignOutAtShiftEnd,
			shift.SignOut,
			fmt.Sprintf("shifts[%s].sign_out", shift.ID),
		); err != nil {
			return err
		}
	}

	if s.Mode == ScheduleModeSameDaily {
		if len(s.PerDayShifts) > 0 {
			return scheduleError("per_day_shifts is not allowed when mode is SAME_DAILY")
		}

		return validateServiceDays(s.ServiceDays)
	}

	// VARY_BY_DAY
	if len(s.PerDayShifts) == 0 {
		return scheduleError("per_day_shifts is required when mode is VARY_BY_DAY")
	}

	for key, ids := range s.PerDayShifts {
		day, err := strconv.Atoi(key)
		if err != nil || day < 0 || day > 6 {
			return scheduleError("per_day_shifts key %q must be 0-6", key)
		}

		if len(ids) == 0 {
			return scheduleError("per_day_shifts[%s] must list at least one shift", key)
		}

		perDaySeen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if _, ok := seen[id]; !ok {
				return scheduleError("per_day_shifts[%s] references unknown shift %q", key, id)
			}

			if _, dup := perDaySeen[id]; dup {
				return scheduleError("per_day_shifts[%s] lists shift %q twice", key, id)
			}

			perDaySeen[id] = struct{}{}
		}
	}

	if len(s.ServiceDays) == 0 {
		return scheduleError("at least one service day is required")
	}

	return nil
}

func validateServiceDays(days []int) error {
	if len(days) == 0 {
		return scheduleError("service_days must list at least one day (0-6)")
	}

	seen := make(map[int]struct{}, len(days))

	for _, day := range days {
		if day < 0 || day > 6 {
			return scheduleError("service_days values must be 0-6")
		}

		if _, exists := seen[day]; exists {
			return scheduleError("service_days contains day %d twice", day)
		}

		seen[day] = struct{}{}
	}

	return nil
}

func validateWindow(open, cutoff, field string) error {
	openMinutes, ok := ClockMinutes(open)
	if !ok {
		return scheduleError("%s must be HH:MM", field)
	}

	cutoffMinutes, ok := ClockMinutes(cutoff)
	if !ok {
		return scheduleError("%s must be HH:MM", strings.Replace(field, "window_open", "on_time_cutoff", 1))
	}

	if openMinutes >= cutoffMinutes {
		return scheduleError("%s must be earlier than the cutoff", field)
	}

	return nil
}

func validateSignOut(mandatory bool, signOut, field string) error {
	if !mandatory {
		// Sign-out time is optional when sign-out is not enforced.
		if signOut != "" {
			if _, ok := ClockMinutes(signOut); !ok {
				return scheduleError("%s must be HH:MM", field)
			}
		}

		return nil
	}

	if strings.TrimSpace(signOut) == "" {
		return scheduleError("%s is required when sign-out is mandatory", field)
	}

	if _, ok := ClockMinutes(signOut); !ok {
		return scheduleError("%s must be HH:MM", field)
	}

	return nil
}
