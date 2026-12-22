package services

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"presenti/internal/models"
	"presenti/internal/repo"
	"presenti/internal/utils"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type AttendanceService struct {
	attendanceRepo  *repo.AttendanceRepository
	memberRepo      *repo.MemberRepository
	orgRepo         *repo.OrganizationRepository
	presenceService *PresenceService
	faceService     *FaceService
}

func NewAttendanceService(
	attendanceRepo *repo.AttendanceRepository,
	memberRepo *repo.MemberRepository,
	orgRepo *repo.OrganizationRepository,
	presenceService *PresenceService,
	faceService *FaceService,
) *AttendanceService {
	return &AttendanceService{
		attendanceRepo:  attendanceRepo,
		memberRepo:      memberRepo,
		orgRepo:         orgRepo,
		presenceService: presenceService,
		faceService:     faceService,
	}
}

// PunchInput is the evidence collected on the device at clock-in.
type PunchInput struct {
	OrganizationID     string
	ClientPunchID      string
	Latitude           *float64
	Longitude          *float64
	BSSID              string
	DeviceID           string
	PunchedAt          time.Time
	BiometricVerified  bool
	FaceVerified       bool
	FaceConfidence     *float64
	FaceVerificationID string
}

type SignOutInput struct {
	OrganizationID string
	ClientPunchID  string
	Latitude       *float64
	Longitude      *float64
	BSSID          string
	DeviceID       string
	SignedOutAt    time.Time
}

func (s *AttendanceService) ClockIn(
	ctx context.Context,
	actorID string,
	input PunchInput,
) (*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	member, org, err := s.resolveMembership(ctx, actorID, input.OrganizationID)
	if err != nil {
		return nil, err
	}

	// Idempotency first: a replayed offline punch must return the original row.
	if input.ClientPunchID != "" {
		existing, err := s.attendanceRepo.GetByClientPunch(ctx, input.ClientPunchID)
		if err == nil {
			return existing, nil
		}

		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	punchedAt := input.PunchedAt
	if punchedAt.IsZero() {
		punchedAt = time.Now().UTC()
	}

	loc := orgLocation(org)

	presence, err := s.presenceService.Verify(org, PresenceInput{
		Latitude:  input.Latitude,
		Longitude: input.Longitude,
		BSSID:     input.BSSID,
	})
	if err != nil {
		return nil, err
	}

	status, allowed, reason := utils.EvaluatePunch(
		utils.ParsePolicySettings(org.PolicySettings),
		punchedAt.In(loc),
		shiftID(member),
	)
	if !allowed {
		return nil, &WindowError{Reason: reason}
	}

	boundMember, err := s.bindDevice(ctx, member, input.DeviceID)
	if err != nil {
		return nil, err
	}

	// Server-authoritative face decision. Client-supplied face_verified claims
	// are never trusted while face verification is required.
	faceVerified := input.FaceVerified
	faceConfidence := input.FaceConfidence
	var faceVerificationID *uuid.UUID

	if org.FaceVerificationRequired {
		switch {
		case input.FaceVerificationID != "":
			proof, proofErr := s.faceService.ConsumeVerification(ctx, actorID, input.FaceVerificationID)
			if proofErr != nil {
				return nil, proofErr
			}
			faceVerified = true
			faceConfidence = nil
			id := proof.ID
			faceVerificationID = &id
		case org.AllowDeviceBiometricFallback && input.BiometricVerified:
			// Explicit org-enabled fallback: recorded as device biometric, not
			// as face verification.
			faceVerified = false
			faceConfidence = nil
		default:
			return nil, ErrFaceVerificationRequired
		}
	} else if input.FaceVerificationID != "" {
		proof, proofErr := s.faceService.ConsumeVerification(ctx, actorID, input.FaceVerificationID)
		if proofErr != nil {
			return nil, proofErr
		}
		faceVerified = true
		faceConfidence = nil
		id := proof.ID
		faceVerificationID = &id
	}

	serviceDate := serviceDateOf(punchedAt, loc)

	clientPunchID := input.ClientPunchID
	if clientPunchID == "" {
		clientPunchID = boundMember.ID.String() + ":" + serviceDate.Format("2006-01-02")
	}

	record := &models.Attendance{
		OrganizationID:     boundMember.OrganizationID,
		MembershipID:       boundMember.ID,
		UserID:             boundMember.UserID,
		ServiceDate:        serviceDate,
		PunchedAt:          punchedAt,
		AttendanceStatus:   status,
		VerificationMethod: presence.Method,
		BSSIDDetected:      optionalString(presence.BSSIDDetected),
		Latitude:           input.Latitude,
		Longitude:          input.Longitude,
		DistanceMeters:     presence.DistanceMeters,
		DeviceID:           optionalString(input.DeviceID),
		BiometricVerified:  input.BiometricVerified,
		FaceVerified:       faceVerified,
		FaceConfidence:     faceConfidence,
		FaceVerificationID: faceVerificationID,
		ClientPunchID:      clientPunchID,
	}

	created, err := s.attendanceRepo.Create(ctx, record)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if existing, lookupErr := s.attendanceRepo.GetByClientPunch(
				ctx,
				clientPunchID,
			); lookupErr == nil {
				return existing, nil
			}

			return nil, ErrAlreadyPunchedToday
		}

		return nil, err
	}

	return created, nil
}

func (s *AttendanceService) ClockOut(
	ctx context.Context,
	actorID string,
	input SignOutInput,
) (*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	member, org, err := s.resolveMembership(ctx, actorID, input.OrganizationID)
	if err != nil {
		return nil, err
	}

	signedOutAt := input.SignedOutAt
	if signedOutAt.IsZero() {
		signedOutAt = time.Now().UTC()
	}

	loc := orgLocation(org)
	localSignOut := signedOutAt.In(loc)

	if _, err := s.presenceService.Verify(org, PresenceInput{
		Latitude:  input.Latitude,
		Longitude: input.Longitude,
		BSSID:     input.BSSID,
	}); err != nil {
		return nil, err
	}

	settings := utils.ParsePolicySettings(org.PolicySettings)
	if allowed, reason := utils.SignOutAllowed(settings, localSignOut, shiftID(member)); !allowed {
		return nil, &WindowError{Reason: reason}
	}

	record, err := s.attendanceRepo.GetForMembershipDate(
		ctx,
		member.ID.String(),
		serviceDateOf(signedOutAt, loc),
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotPunchedToday
		}

		return nil, err
	}

	if record.SignedOutAt != nil {
		return nil, ErrAlreadySignedOut
	}

	return s.attendanceRepo.SignOut(ctx, record.ID.String(), signedOutAt)
}

func (s *AttendanceService) Today(
	ctx context.Context,
	actorID string,
	organizationID string,
) (*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, org, err := s.resolveMembership(ctx, actorID, organizationID)
	if err != nil {
		return nil, err
	}

	record, err := s.attendanceRepo.GetForMembershipDate(
		ctx,
		member.ID.String(),
		serviceDateOf(time.Now().UTC(), orgLocation(org)),
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}

		return nil, err
	}

	return record, nil
}

func (s *AttendanceService) ListForOrgDay(
	ctx context.Context,
	organizationID string,
	actorID string,
	serviceDate time.Time,
) ([]*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.requireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, err
	}

	return s.attendanceRepo.ListByOrgDate(ctx, organizationID, serviceDate)
}

func (s *AttendanceService) ListForOrgRange(
	ctx context.Context,
	organizationID string,
	actorID string,
	from time.Time,
	to time.Time,
) ([]*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.requireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, err
	}

	return s.attendanceRepo.ListByOrgRange(ctx, organizationID, from, to)
}

func (s *AttendanceService) ListForSelf(
	ctx context.Context,
	actorID string,
	organizationID string,
) ([]*models.Attendance, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, _, err := s.resolveMembership(ctx, actorID, organizationID)
	if err != nil {
		return nil, err
	}

	return s.attendanceRepo.ListByMembership(ctx, member.ID.String())
}

// SyncResult summarises an offline queue flush.
type SyncResult struct {
	Accepted int `json:"accepted"`
	Skipped  int `json:"skipped"`
	Failed   int `json:"failed"`
}

// SyncPunches replays queued offline punches. Duplicates are skipped rather
// than failing the whole batch.
func (s *AttendanceService) SyncPunches(
	ctx context.Context,
	actorID string,
	punches []PunchInput,
) (*SyncResult, error) {
	result := &SyncResult{}

	for _, punch := range punches {
		if punch.ClientPunchID != "" {
			existing, err := s.attendanceRepo.GetByClientPunch(ctx, punch.ClientPunchID)
			if err == nil && existing != nil {
				result.Skipped++
				continue
			}

			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}

		if _, err := s.ClockIn(ctx, actorID, punch); err != nil {
			var pgErr *pgconn.PgError
			switch {
			case errors.Is(err, ErrAlreadyPunchedToday):
				result.Skipped++
			case errors.As(err, &pgErr):
				result.Failed++
			default:
				result.Failed++
			}

			continue
		}

		result.Accepted++
	}

	return result, nil
}

func (s *AttendanceService) resolveMembership(
	ctx context.Context,
	actorID string,
	organizationID string,
) (*models.Membership, *models.Organization, error) {
	var (
		member *models.Membership
		err    error
	)

	if organizationID == "" {
		member, err = s.memberRepo.GetActiveForUser(ctx, actorID)
	} else {
		member, err = s.memberRepo.GetForUserInOrg(ctx, organizationID, actorID)
	}

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrMembershipNotFound
		}

		return nil, nil, err
	}

	if member.Status != models.MembershipActive {
		return nil, nil, ErrMembershipInactive
	}

	org, err := s.orgRepo.GetByID(ctx, member.OrganizationID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, err
	}

	return member, org, nil
}

func (s *AttendanceService) bindDevice(
	ctx context.Context,
	member *models.Membership,
	deviceID string,
) (*models.Membership, error) {
	if deviceID == "" {
		// No device identity supplied: skip binding enforcement rather than
		// blocking a legitimate punch.
		return member, nil
	}

	if member.BoundDeviceID == nil {
		bound, err := s.memberRepo.GetByDeviceID(ctx, deviceID)
		if err == nil && bound.ID != member.ID {
			return nil, ErrDeviceBoundToOther
		}

		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}

		updated, err := s.memberRepo.SetDevice(ctx, member.ID.String(), &deviceID)
		if err != nil {
			return nil, err
		}

		if err := s.memberRepo.UpsertDeviceBinding(
			ctx,
			deviceID,
			member.OrganizationID.String(),
			member.UserID.String(),
		); err != nil {
			return nil, err
		}

		return updated, nil
	}

	if *member.BoundDeviceID != deviceID {
		return nil, ErrDeviceBoundToOther
	}

	return member, nil
}

func (s *AttendanceService) requireAdmin(
	ctx context.Context,
	organizationID string,
	actorID string,
) (*models.Membership, error) {
	actor, err := s.memberRepo.GetForUserInOrg(ctx, organizationID, actorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotOrganizationAdmin
		}

		return nil, err
	}

	if actor.Role != models.RoleFieldAdmin ||
		actor.Status != models.MembershipActive {
		return nil, ErrNotOrganizationAdmin
	}

	return actor, nil
}

func shiftID(member *models.Membership) string {
	if member.AssignedShiftID == nil {
		return ""
	}

	return *member.AssignedShiftID
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

// orgLocation resolves the organization's IANA timezone, falling back to UTC.
func orgLocation(org *models.Organization) *time.Location {
	if org != nil && strings.TrimSpace(org.Timezone) != "" {
		if loc, err := time.LoadLocation(org.Timezone); err == nil {
			return loc
		}
	}

	return time.UTC
}

// serviceDateOf collapses an instant to the DATE stored in attendance.
func serviceDateOf(at time.Time, loc *time.Location) time.Time {
	local := at.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}
