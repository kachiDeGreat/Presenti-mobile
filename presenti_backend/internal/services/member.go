package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"presenti/internal/models"
	"presenti/internal/repo"
	"presenti/internal/utils"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type MemberService struct {
	memberRepo *repo.MemberRepository
	orgRepo    *repo.OrganizationRepository
}

func NewMemberService(
	memberRepo *repo.MemberRepository,
	orgRepo *repo.OrganizationRepository,
) *MemberService {
	return &MemberService{
		memberRepo: memberRepo,
		orgRepo:    orgRepo,
	}
}

// Join attaches the caller to an organization using its join code.
func (s *MemberService) Join(
	ctx context.Context,
	actor *models.User,
	orgCode string,
	department string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.memberRepo.GetActiveForUser(ctx, actor.ID.String()); err == nil {
		return nil, ErrAlreadyInOrganization
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	org, err := s.orgRepo.GetByCode(ctx, strings.ToUpper(strings.TrimSpace(orgCode)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	department = strings.TrimSpace(department)
	if department != "" {
		if _, err := s.orgRepo.HasDepartment(ctx, org.ID.String(), department); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrDepartmentUnknown
			}

			return nil, err
		}
	}

	member, err := s.memberRepo.Create(ctx, &models.Membership{
		OrganizationID: org.ID,
		UserID:         actor.ID,
		Role:           models.RoleWorkforceMember,
		Status:         models.MembershipActive,
		Department:     department,
		FullName:       actor.FullName(),
		Phone:          phoneOrEmpty(actor.PhoneNumber),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrAlreadyMember
		}

		return nil, err
	}

	member.Email = actor.Email

	return member, nil
}

func (s *MemberService) List(
	ctx context.Context,
	organizationID string,
	actorID string,
	status string,
) ([]*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.requireAdmin(ctx, organizationID, actorID); err != nil {
		return nil, err
	}

	if status != "" &&
		status != models.MembershipActive &&
		status != models.MembershipSuspended &&
		status != models.MembershipBlocked {
		return nil, ErrInvalidMembershipStatus
	}

	return s.memberRepo.ListByOrg(ctx, organizationID, status)
}

// GetSelf returns the caller's active membership in an organization.
func (s *MemberService) GetSelf(
	ctx context.Context,
	organizationID string,
	actorID string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, err := s.memberRepo.GetForUserInOrg(ctx, organizationID, actorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrMembershipNotFound
		}

		return nil, err
	}

	return member, nil
}

func (s *MemberService) Get(
	ctx context.Context,
	membershipID string,
	actorID string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, _, err := s.loadForActor(ctx, membershipID, actorID, false)
	return member, err
}

func (s *MemberService) UpdateStatus(
	ctx context.Context,
	membershipID string,
	actorID string,
	status string,
	flagReason *string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if status != models.MembershipActive &&
		status != models.MembershipSuspended &&
		status != models.MembershipBlocked {
		return nil, ErrInvalidMembershipStatus
	}

	if _, _, err := s.loadForActor(ctx, membershipID, actorID, true); err != nil {
		return nil, err
	}

	return s.memberRepo.UpdateStatus(ctx, membershipID, status, flagReason)
}

func (s *MemberService) EnrollFace(
	ctx context.Context,
	membershipID string,
	actorID string,
	facePhotoURL string,
	faceEmbedding []byte,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	member, _, err := s.loadForActor(ctx, membershipID, actorID, false)
	if err != nil {
		return nil, err
	}

	photo := strings.TrimSpace(facePhotoURL)
	if photo == "" {
		return nil, ErrFacePhotoRequired
	}

	// Faces are stored as data URIs or absolute URLs. Cap the inline size well
	// below Postgres' practical row limit.
	if len(photo) > 950_000 {
		return nil, ErrFacePhotoTooLarge
	}

	var photoPtr *string
	if photo != "" {
		photoPtr = &photo
	}

	if member.Role == models.RoleFieldAdmin && member.UserID.String() != actorID {
		return nil, ErrNotOrganizationAdmin
	}

	return s.memberRepo.UpdateFace(ctx, membershipID, photoPtr, faceEmbedding)
}

func (s *MemberService) ClearFace(
	ctx context.Context,
	membershipID string,
	actorID string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, _, err := s.loadForActor(ctx, membershipID, actorID, true); err != nil {
		return nil, err
	}

	return s.memberRepo.ClearFace(ctx, membershipID)
}

func (s *MemberService) ResetDevice(
	ctx context.Context,
	membershipID string,
	actorID string,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, _, err := s.loadForActor(ctx, membershipID, actorID, true)
	if err != nil {
		return nil, err
	}

	if member.BoundDeviceID != nil {
		if err := s.memberRepo.DeleteDeviceBinding(ctx, *member.BoundDeviceID); err != nil {
			return nil, err
		}
	}

	return s.memberRepo.ResetDevice(ctx, membershipID)
}

func (s *MemberService) Delete(
	ctx context.Context,
	membershipID string,
	actorID string,
) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, _, err := s.loadForActor(ctx, membershipID, actorID, true)
	if err != nil {
		return err
	}

	if member.BoundDeviceID != nil {
		if err := s.memberRepo.DeleteDeviceBinding(ctx, *member.BoundDeviceID); err != nil {
			return err
		}
	}

	return s.memberRepo.Delete(ctx, membershipID)
}

// BindDevice enforces the 1-worker-1-phone rule at punch time.
func (s *MemberService) BindDevice(
	ctx context.Context,
	member *models.Membership,
	deviceID string,
) (*models.Membership, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, ErrDeviceNotBound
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

// loadForActor resolves a membership and asserts the caller may touch it.
// Admins of the owning organization may touch any member; otherwise the caller
// must be the member themselves.
func (s *MemberService) loadForActor(
	ctx context.Context,
	membershipID string,
	actorID string,
	adminOnly bool,
) (*models.Membership, *models.Membership, error) {
	member, err := s.memberRepo.GetByID(ctx, membershipID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrMembershipNotFound
		}

		return nil, nil, err
	}

	if !adminOnly && member.UserID.String() == actorID {
		return member, member, nil
	}

	actor, err := s.requireAdmin(ctx, member.OrganizationID.String(), actorID)
	if err != nil {
		return nil, nil, err
	}

	return member, actor, nil
}

func (s *MemberService) requireAdmin(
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

// UpdateMemberInput carries optional profile fields. Nil means "leave as is".
type UpdateMemberInput struct {
	FullName        *string
	Phone           *string
	Department      *string
	AssignedShiftID *string
}

// UpdateProfile lets a field admin edit a member's profile and shift
// assignment. Shift ids are validated against the organization's schedule.
func (s *MemberService) UpdateProfile(
	ctx context.Context,
	membershipID string,
	actorID string,
	input UpdateMemberInput,
) (*models.Membership, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	member, _, err := s.loadForActor(ctx, membershipID, actorID, true)
	if err != nil {
		return nil, err
	}

	fullName := member.FullName
	phone := member.Phone
	department := member.Department
	assignedShift := member.AssignedShiftID

	if input.FullName != nil {
		fullName = strings.TrimSpace(*input.FullName)
		if fullName == "" {
			return nil, ErrInvalidMemberName
		}
	}

	if input.Phone != nil {
		phone = strings.TrimSpace(*input.Phone)
	}

	if input.Department != nil {
		candidate := strings.TrimSpace(*input.Department)
		if candidate != "" {
			if _, err := s.orgRepo.HasDepartment(ctx, member.OrganizationID.String(), candidate); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, ErrDepartmentUnknown
				}

				return nil, err
			}
		}

		department = candidate
	}

	if input.AssignedShiftID != nil {
		candidate := strings.ToUpper(strings.TrimSpace(*input.AssignedShiftID))

		if candidate == "" {
			assignedShift = nil
		} else {
			org, err := s.orgRepo.GetByID(ctx, member.OrganizationID.String())
			if err != nil {
				return nil, err
			}

			schedule := utils.ParsePolicySettings(org.PolicySettings)
			if !schedule.EnableMultiShift {
				return nil, ErrShiftAssignmentNotAllowed
			}

			if _, ok := schedule.ShiftByID(candidate); !ok {
				return nil, ErrUnknownShift
			}

			assignedShift = &candidate
		}
	}

	return s.memberRepo.UpdateProfile(
		ctx,
		membershipID,
		department,
		fullName,
		phone,
		assignedShift,
	)
}
