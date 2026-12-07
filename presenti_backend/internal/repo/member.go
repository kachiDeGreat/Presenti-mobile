package repo

import (
	"context"
	"uuid"

	"presenti/internal/db/sqlc"
	"presenti/internal/models"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type MemberRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewMemberRepository(pool *pgxpool.Pool) *MemberRepository {
	return &MemberRepository{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

func (r *MemberRepository) Create(
	ctx context.Context,
	member *models.Membership,
) (*models.Membership, error) {
	row, err := r.queries.CreateMembership(ctx, sqlc.CreateMembershipParams{
		OrganizationID: uuidToPG(member.OrganizationID),
		UserID:         uuidToPG(member.UserID),
		Role:           member.Role,
		Status:         member.Status,
		Department:     member.Department,
		FullName:       member.FullName,
		Phone:          member.Phone,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) GetByID(
	ctx context.Context,
	id string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetMembershipByID(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) GetForUserInOrg(
	ctx context.Context,
	organizationID string,
	userID string,
) (*models.Membership, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	user, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetMembershipForUserInOrg(ctx, sqlc.GetMembershipForUserInOrgParams{
		OrganizationID: org,
		UserID:         user,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) GetActiveForUser(
	ctx context.Context,
	userID string,
) (*models.Membership, error) {
	parsed, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetActiveMembershipForUser(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) GetByDeviceID(
	ctx context.Context,
	deviceID string,
) (*models.Membership, error) {
	row, err := r.queries.GetMembershipByDeviceID(ctx, &deviceID)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) ListByOrg(
	ctx context.Context,
	organizationID string,
	status string,
) ([]*models.Membership, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	var rows []sqlc.Membership

	if status == "" {
		rows, err = r.queries.ListMembershipsByOrg(ctx, org)
	} else {
		rows, err = r.queries.ListMembershipsByOrgAndStatus(ctx, sqlc.ListMembershipsByOrgAndStatusParams{
			OrganizationID: org,
			Status:         status,
		})
	}

	if err != nil {
		return nil, err
	}

	emails, err := r.queries.ListMembershipEmails(ctx, org)
	if err != nil {
		return nil, err
	}

	emailByMembership := make(map[uuid.UUID]string, len(emails))
	for _, row := range emails {
		emailByMembership[uuidFromPG(row.MembershipID)] = row.Email
	}

	members := make([]*models.Membership, 0, len(rows))
	for _, row := range rows {
		member := mapMembership(row)
		member.Email = emailByMembership[member.ID]
		members = append(members, member)
	}

	return members, nil
}

func (r *MemberRepository) CountByOrg(
	ctx context.Context,
	organizationID string,
) (int64, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return 0, err
	}

	return r.queries.CountMembershipsByOrg(ctx, org)
}

func (r *MemberRepository) UpdateStatus(
	ctx context.Context,
	id string,
	status string,
	flagReason *string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.UpdateMembershipStatus(ctx, sqlc.UpdateMembershipStatusParams{
		ID:         parsed,
		Status:     status,
		FlagReason: flagReason,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) UpdateProfile(
	ctx context.Context,
	id string,
	department string,
	fullName string,
	phone string,
	assignedShiftID *string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.UpdateMembershipProfile(ctx, sqlc.UpdateMembershipProfileParams{
		ID:              parsed,
		Department:      department,
		FullName:        fullName,
		Phone:           phone,
		AssignedShiftID: assignedShiftID,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) UpdateFace(
	ctx context.Context,
	id string,
	facePhotoURL *string,
	faceEmbedding []byte,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.UpdateMembershipFace(ctx, sqlc.UpdateMembershipFaceParams{
		ID:            parsed,
		FacePhotoUrl:  facePhotoURL,
		FaceEmbedding: faceEmbedding,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) ClearFace(
	ctx context.Context,
	id string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.ClearMembershipFace(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) SetDevice(
	ctx context.Context,
	id string,
	deviceID *string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.SetMembershipDevice(ctx, sqlc.SetMembershipDeviceParams{
		ID:            parsed,
		BoundDeviceID: deviceID,
	})
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) ResetDevice(
	ctx context.Context,
	id string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.ResetMembershipDevice(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) IncrementStrikes(
	ctx context.Context,
	id string,
) (*models.Membership, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.IncrementTamperingStrikes(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapMembership(row), nil
}

func (r *MemberRepository) Delete(ctx context.Context, id string) error {
	parsed, err := parseUUID(id)
	if err != nil {
		return err
	}

	return r.queries.DeleteMembership(ctx, parsed)
}

func (r *MemberRepository) UpsertDeviceBinding(
	ctx context.Context,
	deviceID string,
	organizationID string,
	userID string,
) error {
	org, err := parseUUID(organizationID)
	if err != nil {
		return err
	}

	user, err := parseUUID(userID)
	if err != nil {
		return err
	}

	return r.queries.UpsertDeviceBinding(ctx, sqlc.UpsertDeviceBindingParams{
		DeviceID:       deviceID,
		OrganizationID: org,
		UserID:         user,
	})
}

func (r *MemberRepository) DeleteDeviceBinding(
	ctx context.Context,
	deviceID string,
) error {
	return r.queries.DeleteDeviceBinding(ctx, deviceID)
}

func mapMembership(row sqlc.Membership) *models.Membership {
	member := &models.Membership{
		ID:              uuidFromPG(row.ID),
		OrganizationID:  uuidFromPG(row.OrganizationID),
		UserID:          uuidFromPG(row.UserID),
		Role:            row.Role,
		Status:          row.Status,
		Department:      row.Department,
		FullName:        row.FullName,
		Phone:           row.Phone,
		BoundDeviceID:   row.BoundDeviceID,
		FacePhotoURL:    row.FacePhotoUrl,
		FaceEmbedding:   row.FaceEmbedding,
		IsFaceEnrolled:  row.IsFaceEnrolled,
		FaceEnrolledAt:  nullableTime(row.FaceEnrolledAt),
		AssignedShiftID: row.AssignedShiftID,
		TamperingStrike: row.TamperingStrikes,
		FlagReason:      row.FlagReason,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	}

	return member
}

// UUIDPtr converts an optional uuid column value.
func UUIDPtr(value pgtype.UUID) *uuid.UUID {
	return uuidPtr(value)
}
