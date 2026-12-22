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

type AttendanceRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewAttendanceRepository(pool *pgxpool.Pool) *AttendanceRepository {
	return &AttendanceRepository{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

func (r *AttendanceRepository) Create(
	ctx context.Context,
	record *models.Attendance,
) (*models.Attendance, error) {
	row, err := r.queries.CreateAttendance(ctx, sqlc.CreateAttendanceParams{
		OrganizationID:     uuidToPG(record.OrganizationID),
		MembershipID:       uuidToPG(record.MembershipID),
		UserID:             uuidToPG(record.UserID),
		ServiceDate:        dateToPG(record.ServiceDate),
		PunchedAt:          timestamptzToPG(record.PunchedAt),
		AttendanceStatus:   record.AttendanceStatus,
		VerificationMethod: record.VerificationMethod,
		BssidDetected:      record.BSSIDDetected,
		Latitude:           record.Latitude,
		Longitude:          record.Longitude,
		DistanceMeters:     record.DistanceMeters,
		DeviceID:           record.DeviceID,
		BiometricVerified:  record.BiometricVerified,
		FaceVerified:       record.FaceVerified,
		FaceConfidence:     record.FaceConfidence,
		FaceVerificationID: optionalUUIDToPG(record.FaceVerificationID),
		ClientPunchID:      record.ClientPunchID,
	})
	if err != nil {
		return nil, err
	}

	return mapAttendance(row), nil
}

func (r *AttendanceRepository) GetByID(
	ctx context.Context,
	id string,
) (*models.Attendance, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetAttendanceByID(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapAttendance(row), nil
}

func (r *AttendanceRepository) GetByClientPunch(
	ctx context.Context,
	clientPunchID string,
) (*models.Attendance, error) {
	row, err := r.queries.GetAttendanceByClientPunch(ctx, clientPunchID)
	if err != nil {
		return nil, err
	}

	return mapAttendance(row), nil
}

func (r *AttendanceRepository) GetForMembershipDate(
	ctx context.Context,
	membershipID string,
	serviceDate time.Time,
) (*models.Attendance, error) {
	parsed, err := parseUUID(membershipID)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.GetAttendanceForMembershipDate(ctx, sqlc.GetAttendanceForMembershipDateParams{
		MembershipID: parsed,
		ServiceDate:  dateToPG(serviceDate),
	})
	if err != nil {
		return nil, err
	}

	return mapAttendance(row), nil
}

func (r *AttendanceRepository) SignOut(
	ctx context.Context,
	id string,
	at time.Time,
) (*models.Attendance, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.SignOutAttendance(ctx, sqlc.SignOutAttendanceParams{
		ID:          parsed,
		SignedOutAt: timestamptzToPG(at),
	})
	if err != nil {
		return nil, err
	}

	return mapAttendance(row), nil
}

func (r *AttendanceRepository) ListByOrgDate(
	ctx context.Context,
	organizationID string,
	serviceDate time.Time,
) ([]*models.Attendance, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	rows, err := r.queries.ListAttendanceByOrgDate(ctx, sqlc.ListAttendanceByOrgDateParams{
		OrganizationID: org,
		ServiceDate:    dateToPG(serviceDate),
	})
	if err != nil {
		return nil, err
	}

	return mapAttendanceRows(rows), nil
}

func (r *AttendanceRepository) ListByOrgRange(
	ctx context.Context,
	organizationID string,
	from time.Time,
	to time.Time,
) ([]*models.Attendance, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	rows, err := r.queries.ListAttendanceByOrgRange(ctx, sqlc.ListAttendanceByOrgRangeParams{
		OrganizationID: org,
		FromDate:       dateToPG(from),
		ToDate:         dateToPG(to),
	})
	if err != nil {
		return nil, err
	}

	return mapAttendanceRows(rows), nil
}

func (r *AttendanceRepository) ListByMembership(
	ctx context.Context,
	membershipID string,
) ([]*models.Attendance, error) {
	parsed, err := parseUUID(membershipID)
	if err != nil {
		return nil, err
	}

	rows, err := r.queries.ListAttendanceByMembership(ctx, parsed)
	if err != nil {
		return nil, err
	}

	return mapAttendanceRows(rows), nil
}

func (r *AttendanceRepository) CountByOrgDate(
	ctx context.Context,
	organizationID string,
	serviceDate time.Time,
) (int64, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return 0, err
	}

	return r.queries.CountAttendanceByOrgDate(ctx, sqlc.CountAttendanceByOrgDateParams{
		OrganizationID: org,
		ServiceDate:    dateToPG(serviceDate),
	})
}

func (r *AttendanceRepository) CreateNotification(
	ctx context.Context,
	notification *models.Notification,
) (*models.Notification, error) {
	row, err := r.queries.CreateNotification(ctx, sqlc.CreateNotificationParams{
		OrganizationID: uuidToPG(notification.OrganizationID),
		AdminUserID:    optionalUUIDToPG(notification.AdminUserID),
		Type:           notification.Type,
		MembershipID:   optionalUUIDToPG(notification.MembershipID),
		MemberName:     notification.MemberName,
		Department:     notification.Department,
		Reason:         notification.Reason,
		Strikes:        notification.Strikes,
	})
	if err != nil {
		return nil, err
	}

	return mapNotification(row), nil
}

func (r *AttendanceRepository) ListNotifications(
	ctx context.Context,
	organizationID string,
	adminUserID string,
	limit int32,
) ([]*models.Notification, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return nil, err
	}

	admin, err := parseUUID(adminUserID)
	if err != nil {
		return nil, err
	}

	rows, err := r.queries.ListNotificationsForAdmin(ctx, sqlc.ListNotificationsForAdminParams{
		OrganizationID: org,
		AdminUserID:    admin,
		LimitCount:     limit,
	})
	if err != nil {
		return nil, err
	}

	notifications := make([]*models.Notification, 0, len(rows))
	for _, row := range rows {
		notifications = append(notifications, mapNotification(row))
	}

	return notifications, nil
}

func (r *AttendanceRepository) MarkNotificationRead(
	ctx context.Context,
	id string,
) (bool, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return false, err
	}

	affected, err := r.queries.MarkNotificationRead(ctx, parsed)
	if err != nil {
		return false, err
	}

	return affected > 0, nil
}

func (r *AttendanceRepository) MarkAllNotificationsRead(
	ctx context.Context,
	organizationID string,
) (int64, error) {
	org, err := parseUUID(organizationID)
	if err != nil {
		return 0, err
	}

	return r.queries.MarkAllNotificationsRead(ctx, org)
}

func mapAttendance(row sqlc.Attendance) *models.Attendance {
	return &models.Attendance{
		ID:                 uuidFromPG(row.ID),
		OrganizationID:     uuidFromPG(row.OrganizationID),
		MembershipID:       uuidFromPG(row.MembershipID),
		UserID:             uuidFromPG(row.UserID),
		ServiceDate:        row.ServiceDate.Time,
		PunchedAt:          row.PunchedAt.Time,
		SignedOutAt:        nullableTime(row.SignedOutAt),
		AttendanceStatus:   row.AttendanceStatus,
		VerificationMethod: row.VerificationMethod,
		BSSIDDetected:      row.BssidDetected,
		Latitude:           row.Latitude,
		Longitude:          row.Longitude,
		DistanceMeters:     row.DistanceMeters,
		DeviceID:           row.DeviceID,
		BiometricVerified:  row.BiometricVerified,
		FaceVerified:       row.FaceVerified,
		FaceConfidence:     row.FaceConfidence,
		FaceVerificationID: uuidPtr(row.FaceVerificationID),
		ClientPunchID:      row.ClientPunchID,
		CreatedAt:          row.CreatedAt.Time,
	}
}

func mapAttendanceRows(rows []sqlc.Attendance) []*models.Attendance {
	records := make([]*models.Attendance, 0, len(rows))
	for _, row := range rows {
		records = append(records, mapAttendance(row))
	}

	return records
}

func mapNotification(row sqlc.Notification) *models.Notification {
	return &models.Notification{
		ID:             uuidFromPG(row.ID),
		OrganizationID: uuidFromPG(row.OrganizationID),
		AdminUserID:    uuidPtr(row.AdminUserID),
		Type:           row.Type,
		MembershipID:   uuidPtr(row.MembershipID),
		MemberName:     row.MemberName,
		Department:     row.Department,
		Reason:         row.Reason,
		Strikes:        row.Strikes,
		ReadAt:         nullableTime(row.ReadAt),
		CreatedAt:      row.CreatedAt.Time,
	}
}

func timestamptzToPG(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value, Valid: true}
}

func optionalUUIDToPG(value *uuid.UUID) pgtype.UUID {
	if value == nil {
		return pgtype.UUID{}
	}

	return pgtype.UUID{Bytes: [16]byte(*value), Valid: true}
}
