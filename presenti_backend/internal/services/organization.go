package services

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"presenti/internal/models"
	"presenti/internal/repo"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	organizationCodePattern = regexp.MustCompile(`^[A-Z0-9]{4,20}$`)
	countryCodePattern      = regexp.MustCompile(`^[A-Z]{2}$`)
)

type OrganizationService struct {
	orgRepo    *repo.OrganizationRepository
	memberRepo *repo.MemberRepository
}

func NewOrganizationService(
	orgRepo *repo.OrganizationRepository,
	memberRepo *repo.MemberRepository,
) *OrganizationService {
	return &OrganizationService{
		orgRepo:    orgRepo,
		memberRepo: memberRepo,
	}
}

type CreateOrganizationInput struct {
	Name             string
	Branch           string
	Code             string
	Country          string
	Region           *string
	City             *string
	Timezone         string
	Phone            string
	VerificationMode string
	SSIDHint         string
	TargetBSSID      string
	Latitude         float64
	Longitude        float64
	RadiusMeters     int32
	Departments      []string
	Schedule         models.Schedule
}

func normalizeOrganizationCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func (s *OrganizationService) Create(
	ctx context.Context,
	actor *models.User,
	input CreateOrganizationInput,
) (*models.Organization, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	code := normalizeOrganizationCode(input.Code)
	if !organizationCodePattern.MatchString(code) {
		return nil, nil, ErrInvalidOrganizationCode
	}

	mode := input.VerificationMode
	if mode == "" {
		mode = models.VerificationModeGeofenceOnly
	}

	if mode != models.VerificationModeHybrid &&
		mode != models.VerificationModeGeofenceOnly {
		return nil, nil, ErrInvalidVerificationMode
	}

	if input.RadiusMeters < 0 || input.RadiusMeters > 10000 {
		return nil, nil, ErrInvalidRadius
	}

	country := strings.ToUpper(strings.TrimSpace(input.Country))
	if !countryCodePattern.MatchString(country) {
		return nil, nil, ErrInvalidCountry
	}

	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "UTC"
	}

	if _, err := time.LoadLocation(timezone); err != nil {
		return nil, nil, ErrInvalidTimezone
	}

	schedule := input.Schedule
	schedule.Normalize()

	if err := schedule.Validate(); err != nil {
		return nil, nil, err
	}

	policy, err := json.Marshal(schedule)
	if err != nil {
		return nil, nil, err
	}

	departments := normalizeDepartments(input.Departments)

	org := &models.Organization{
		Code:             code,
		Name:             strings.TrimSpace(input.Name),
		Branch:           strings.TrimSpace(input.Branch),
		Country:          country,
		Region:           input.Region,
		City:             input.City,
		Timezone:         timezone,
		AdminName:        actor.FullName(),
		AdminEmail:       actor.Email,
		AdminPhone:       strings.TrimSpace(input.Phone),
		VerificationMode: mode,
		SSIDHint:         strings.TrimSpace(input.SSIDHint),
		TargetBSSID:      strings.TrimSpace(input.TargetBSSID),
		Latitude:         input.Latitude,
		Longitude:        input.Longitude,
		RadiusMeters:     input.RadiusMeters,
		IsCalibrated:     input.RadiusMeters > 0,
		PolicySettings:   policy,
		ScheduleMode:     schedule.Mode,
	}

	if _, err := s.memberRepo.GetActiveForUser(ctx, actor.ID.String()); err == nil {
		return nil, nil, ErrAlreadyInOrganization
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}

	created, err := s.orgRepo.Create(ctx, org, departments)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "organizations_code_lower_key" {
				return nil, nil, ErrOrganizationCodeTaken
			}

			return nil, nil, ErrAlreadyInOrganization
		}

		return nil, nil, err
	}

	admin := &models.Membership{
		OrganizationID: created.ID,
		UserID:         actor.ID,
		Role:           models.RoleFieldAdmin,
		Status:         models.MembershipActive,
		FullName:       actor.FullName(),
		Phone:          phoneOrEmpty(actor.PhoneNumber),
	}

	if _, err := s.memberRepo.Create(ctx, admin); err != nil {
		return nil, nil, err
	}

	return created, departments, nil
}

// Departments returns the department names configured for an organization.
func (s *OrganizationService) Departments(
	ctx context.Context,
	organizationID string,
) ([]string, error) {
	return s.orgRepo.ListDepartments(ctx, organizationID)
}

func (s *OrganizationService) GetByID(
	ctx context.Context,
	organizationID string,
	actorID string,
) (*models.Organization, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	org, err := s.orgRepo.GetByID(ctx, organizationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, err
	}

	if _, err := s.RequireMembership(ctx, organizationID, actorID); err != nil {
		return nil, nil, err
	}

	departments, err := s.orgRepo.ListDepartments(ctx, organizationID)
	if err != nil {
		return nil, nil, err
	}

	return org, departments, nil
}

// GetForUser returns the caller's organization. Every account belongs to at
// most one, so this is the canonical "my organization" lookup.
func (s *OrganizationService) GetForUser(
	ctx context.Context,
	userID string,
) (*models.Organization, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, err := s.memberRepo.GetActiveForUser(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrMembershipNotFound
		}

		return nil, nil, err
	}

	org, err := s.orgRepo.GetByID(ctx, member.OrganizationID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, err
	}

	departments, err := s.orgRepo.ListDepartments(ctx, org.ID.String())
	if err != nil {
		return nil, nil, err
	}

	return org, departments, nil
}

// LookupByCode is used by the join screen: it exposes only the fields a worker
// needs to confirm they are joining the right organization.
func (s *OrganizationService) LookupByCode(
	ctx context.Context,
	code string,
) (*models.Organization, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	org, err := s.orgRepo.GetByCode(ctx, normalizeOrganizationCode(code))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, err
	}

	departments, err := s.orgRepo.ListDepartments(ctx, org.ID.String())
	if err != nil {
		return nil, nil, err
	}

	return org, departments, nil
}

func (s *OrganizationService) UpdateAnchors(
	ctx context.Context,
	organizationID string,
	actorID string,
	update repo.OrganizationAnchorUpdate,
) (*models.Organization, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.RequireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, err
	}

	if update.VerificationMode != models.VerificationModeHybrid &&
		update.VerificationMode != models.VerificationModeGeofenceOnly {
		return nil, ErrInvalidVerificationMode
	}

	if update.RadiusMeters < 0 || update.RadiusMeters > 10000 {
		return nil, ErrInvalidRadius
	}

	return s.orgRepo.UpdateAnchors(ctx, organizationID, update)
}

type UpdateOrganizationSettingsInput struct {
	Name                         string
	Branch                       string
	Code                         string
	Country                      string
	Region                       *string
	City                         *string
	Timezone                     string
	Phone                        string
	Schedule                     models.Schedule
	FaceVerificationRequired     *bool
	AllowDeviceBiometricFallback *bool
}

// UpdateSettings replaces the organization's identity, location and arrival
// policy. Anchors and departments have their own endpoints.
func (s *OrganizationService) UpdateSettings(
	ctx context.Context,
	organizationID string,
	actorID string,
	input UpdateOrganizationSettingsInput,
) (*models.Organization, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.RequireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, err
	}

	country := strings.ToUpper(strings.TrimSpace(input.Country))
	if !countryCodePattern.MatchString(country) {
		return nil, ErrInvalidCountry
	}

	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "UTC"
	}

	if _, err := time.LoadLocation(timezone); err != nil {
		return nil, ErrInvalidTimezone
	}

	schedule := input.Schedule
	schedule.Normalize()

	if err := schedule.Validate(); err != nil {
		return nil, err
	}

	policy, err := json.Marshal(schedule)
	if err != nil {
		return nil, err
	}

	current, err := s.orgRepo.GetByID(ctx, organizationID)
	if err != nil {
		return nil, err
	}

	code := normalizeOrganizationCode(input.Code)
	if code == "" {
		code = current.Code
	}

	if !organizationCodePattern.MatchString(code) {
		return nil, ErrInvalidOrganizationCode
	}

	faceRequired := current.FaceVerificationRequired
	if input.FaceVerificationRequired != nil {
		faceRequired = *input.FaceVerificationRequired
	}

	deviceFallback := current.AllowDeviceBiometricFallback
	if input.AllowDeviceBiometricFallback != nil {
		deviceFallback = *input.AllowDeviceBiometricFallback
	}

	updated, err := s.orgRepo.UpdateSettings(ctx, organizationID, repo.OrganizationSettingsUpdate{
		Name:                         strings.TrimSpace(input.Name),
		Branch:                       strings.TrimSpace(input.Branch),
		Code:                         code,
		Country:                      country,
		Region:                       input.Region,
		City:                         input.City,
		Timezone:                     timezone,
		Phone:                        strings.TrimSpace(input.Phone),
		PolicySettings:               policy,
		ScheduleMode:                 schedule.Mode,
		FaceVerificationRequired:     faceRequired,
		AllowDeviceBiometricFallback: deviceFallback,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrOrganizationCodeTaken
		}

		return nil, err
	}

	return updated, nil
}

func (s *OrganizationService) AddDepartment(
	ctx context.Context,
	organizationID string,
	actorID string,
	name string,
) (*models.Organization, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.RequireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, nil, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil, ErrDepartmentUnknown
	}

	if _, err := s.orgRepo.AddDepartment(ctx, organizationID, name); err != nil {
		return nil, nil, err
	}

	org, err := s.orgRepo.GetByID(ctx, organizationID)
	if err != nil {
		return nil, nil, err
	}

	departments, err := s.orgRepo.ListDepartments(ctx, organizationID)
	if err != nil {
		return nil, nil, err
	}

	return org, departments, nil
}

// RequireAdmin resolves the caller's membership and asserts admin authority.
func (s *OrganizationService) RequireAdmin(
	ctx context.Context,
	organizationID string,
	userID string,
) (*models.Membership, error) {
	member, err := s.memberRepo.GetForUserInOrg(ctx, organizationID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotOrganizationAdmin
		}

		return nil, err
	}

	if member.Role != models.RoleFieldAdmin ||
		member.Status != models.MembershipActive {
		return nil, ErrNotOrganizationAdmin
	}

	return member, nil
}

// RequireMembership asserts the caller belongs to the organization at all.
func (s *OrganizationService) RequireMembership(
	ctx context.Context,
	organizationID string,
	userID string,
) (*models.Membership, error) {
	member, err := s.memberRepo.GetForUserInOrg(ctx, organizationID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMembershipNotFound
		}

		return nil, err
	}

	if member.Status != models.MembershipActive {
		return nil, ErrMembershipInactive
	}

	return member, nil
}

func normalizeDepartments(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		name := strings.TrimSpace(value)
		if name == "" {
			continue
		}

		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}

		seen[key] = struct{}{}
		result = append(result, name)
	}

	return result
}

func phoneOrEmpty(value *string) string {
	if value == nil {
		return ""
	}

	return strings.TrimSpace(*value)
}
