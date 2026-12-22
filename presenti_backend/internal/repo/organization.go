package repo

import (
	"context"
	"time"
	"uuid"

	"presenti/internal/db/sqlc"
	"presenti/internal/models"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OrganizationRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewOrganizationRepository(pool *pgxpool.Pool) *OrganizationRepository {
	return &OrganizationRepository{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

func (r *OrganizationRepository) Create(
	ctx context.Context,
	org *models.Organization,
	departments []string,
) (*models.Organization, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	q := r.queries.WithTx(tx)

	created, err := q.CreateOrganization(ctx, sqlc.CreateOrganizationParams{
		Code:             org.Code,
		Name:             org.Name,
		Branch:           org.Branch,
		Country:          org.Country,
		Region:           org.Region,
		City:             org.City,
		Timezone:         org.Timezone,
		AdminName:        org.AdminName,
		AdminEmail:       org.AdminEmail,
		AdminPhone:       org.AdminPhone,
		VerificationMode: org.VerificationMode,
		SsidHint:         org.SSIDHint,
		TargetBssid:      org.TargetBSSID,
		Latitude:         org.Latitude,
		Longitude:        org.Longitude,
		RadiusMeters:     org.RadiusMeters,
		IsCalibrated:     org.IsCalibrated,
		PolicySettings:   org.PolicySettings,
		ScheduleMode:     org.ScheduleMode,
	})
	if err != nil {
		return nil, err
	}

	for _, name := range departments {
		if _, err := q.CreateDepartment(ctx, sqlc.CreateDepartmentParams{
			OrganizationID: created.ID,
			Name:           name,
		}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return mapOrganization(created), nil
}

func (r *OrganizationRepository) GetByID(
	ctx context.Context,
	id string,
) (*models.Organization, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetOrganizationByID(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapOrganization(row), nil
}

func (r *OrganizationRepository) GetByCode(
	ctx context.Context,
	code string,
) (*models.Organization, error) {
	row, err := r.queries.GetOrganizationByCode(ctx, code)
	if err != nil {
		return nil, err
	}

	return mapOrganization(row), nil
}

type OrganizationSettingsUpdate struct {
	Name                         string
	Branch                       string
	Code                         string
	Country                      string
	Region                       *string
	City                         *string
	Timezone                     string
	Phone                        string
	PolicySettings               []byte
	ScheduleMode                 string
	FaceVerificationRequired     bool
	AllowDeviceBiometricFallback bool
}

// UpdateSettings replaces the editable organization settings in one statement
// so profile fields and the attendance policy can never drift apart.
func (r *OrganizationRepository) UpdateSettings(
	ctx context.Context,
	id string,
	update OrganizationSettingsUpdate,
) (*models.Organization, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.UpdateOrganizationSettings(ctx, sqlc.UpdateOrganizationSettingsParams{
		ID:                           parsed,
		Name:                         update.Name,
		Branch:                       update.Branch,
		Code:                         update.Code,
		Country:                      update.Country,
		Region:                       update.Region,
		City:                         update.City,
		Timezone:                     update.Timezone,
		AdminPhone:                   update.Phone,
		PolicySettings:               update.PolicySettings,
		ScheduleMode:                 update.ScheduleMode,
		FaceVerificationRequired:     update.FaceVerificationRequired,
		AllowDeviceBiometricFallback: update.AllowDeviceBiometricFallback,
	})
	if err != nil {
		return nil, err
	}

	return mapOrganization(row), nil
}

type OrganizationAnchorUpdate struct {
	VerificationMode string
	SSIDHint         string
	TargetBSSID      string
	Latitude         float64
	Longitude        float64
	RadiusMeters     int32
	IsCalibrated     bool
}

func (r *OrganizationRepository) UpdateAnchors(
	ctx context.Context,
	id string,
	update OrganizationAnchorUpdate,
) (*models.Organization, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.UpdateOrganizationAnchors(ctx, sqlc.UpdateOrganizationAnchorsParams{
		ID:               parsed,
		VerificationMode: update.VerificationMode,
		SsidHint:         update.SSIDHint,
		TargetBssid:      update.TargetBSSID,
		Latitude:         update.Latitude,
		Longitude:        update.Longitude,
		RadiusMeters:     update.RadiusMeters,
		IsCalibrated:     update.IsCalibrated,
	})
	if err != nil {
		return nil, err
	}

	return mapOrganization(row), nil
}

func (r *OrganizationRepository) Delete(ctx context.Context, id string) error {
	parsed, err := parseUUID(id)
	if err != nil {
		return err
	}

	return r.queries.DeleteOrganization(ctx, parsed)
}

func (r *OrganizationRepository) ListDepartments(
	ctx context.Context,
	organizationID string,
) ([]string, error) {
	parsed, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	rows, err := r.queries.ListDepartments(ctx, parsed)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}

	return names, nil
}

func (r *OrganizationRepository) AddDepartment(
	ctx context.Context,
	organizationID string,
	name string,
) (bool, error) {
	parsed, err := parseUUID(organizationID)
	if err != nil {
		return false, err
	}

	affected, err := r.queries.CreateDepartment(ctx, sqlc.CreateDepartmentParams{
		OrganizationID: parsed,
		Name:           name,
	})
	if err != nil {
		return false, err
	}

	return affected > 0, nil
}

func (r *OrganizationRepository) HasDepartment(
	ctx context.Context,
	organizationID string,
	name string,
) (bool, error) {
	parsed, err := parseUUID(organizationID)
	if err != nil {
		return false, err
	}

	_, err = r.queries.GetDepartmentByName(ctx, sqlc.GetDepartmentByNameParams{
		OrganizationID: parsed,
		Name:           name,
	})
	if err != nil {
		return false, err
	}

	return true, nil
}

func mapOrganization(row sqlc.Organization) *models.Organization {
	return &models.Organization{
		ID:                           uuidFromPG(row.ID),
		Code:                         row.Code,
		Name:                         row.Name,
		Branch:                       row.Branch,
		Country:                      row.Country,
		Region:                       row.Region,
		City:                         row.City,
		Timezone:                     row.Timezone,
		AdminName:                    row.AdminName,
		AdminEmail:                   row.AdminEmail,
		AdminPhone:                   row.AdminPhone,
		VerificationMode:             row.VerificationMode,
		SSIDHint:                     row.SsidHint,
		TargetBSSID:                  row.TargetBssid,
		Latitude:                     row.Latitude,
		Longitude:                    row.Longitude,
		RadiusMeters:                 row.RadiusMeters,
		IsCalibrated:                 row.IsCalibrated,
		PolicySettings:               row.PolicySettings,
		ScheduleMode:                 row.ScheduleMode,
		FaceVerificationRequired:     row.FaceVerificationRequired,
		AllowDeviceBiometricFallback: row.AllowDeviceBiometricFallback,
		CreatedAt:                    row.CreatedAt.Time,
		UpdatedAt:                    row.UpdatedAt.Time,
	}
}

func uuidFromPG(value pgtype.UUID) uuid.UUID {
	return uuid.UUID(value.Bytes)
}

func uuidToPG(value uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: value, Valid: true}
}

func uuidPtr(value pgtype.UUID) *uuid.UUID {
	if !value.Valid {
		return nil
	}

	parsed := uuid.UUID(value.Bytes)
	return &parsed
}

func dateToPG(value time.Time) pgtype.Date {
	return pgtype.Date{Time: value, Valid: true}
}
