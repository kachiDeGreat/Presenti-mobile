-- name: CreateAttendance :one
INSERT INTO attendance (
    organization_id,
    membership_id,
    user_id,
    service_date,
    punched_at,
    attendance_status,
    verification_method,
    bssid_detected,
    latitude,
    longitude,
    distance_meters,
    device_id,
    biometric_verified,
    face_verified,
    face_confidence,
    client_punch_id,
    face_verification_id
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15, $16, $17
)
RETURNING *;

-- name: GetAttendanceByID :one
SELECT *
FROM attendance
WHERE id = sqlc.arg(id);

-- name: GetAttendanceByClientPunch :one
SELECT *
FROM attendance
WHERE client_punch_id = sqlc.arg(client_punch_id);

-- name: GetAttendanceForMembershipDate :one
SELECT *
FROM attendance
WHERE membership_id = sqlc.arg(membership_id)
  AND service_date = sqlc.arg(service_date);

-- name: SignOutAttendance :one
UPDATE attendance
SET signed_out_at = sqlc.arg(signed_out_at)
WHERE id = sqlc.arg(id)
  AND signed_out_at IS NULL
RETURNING *;

-- name: ListAttendanceByOrgDate :many
SELECT *
FROM attendance
WHERE organization_id = sqlc.arg(organization_id)
  AND service_date = sqlc.arg(service_date)
ORDER BY punched_at DESC;

-- name: ListAttendanceByOrgRange :many
SELECT *
FROM attendance
WHERE organization_id = sqlc.arg(organization_id)
  AND service_date BETWEEN sqlc.arg(from_date) AND sqlc.arg(to_date)
ORDER BY punched_at DESC;

-- name: ListAttendanceByMembership :many
SELECT *
FROM attendance
WHERE membership_id = sqlc.arg(membership_id)
ORDER BY service_date DESC;

-- name: CountAttendanceByOrgDate :one
SELECT count(*) AS total
FROM attendance
WHERE organization_id = sqlc.arg(organization_id)
  AND service_date = sqlc.arg(service_date);

-- name: CreateNotification :one
INSERT INTO notifications (
    organization_id,
    admin_user_id,
    type,
    membership_id,
    member_name,
    department,
    reason,
    strikes
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: ListNotificationsForAdmin :many
SELECT *
FROM notifications
WHERE organization_id = sqlc.arg(organization_id)
  AND (admin_user_id IS NULL OR admin_user_id = sqlc.arg(admin_user_id))
ORDER BY created_at DESC
LIMIT sqlc.arg(limit_count);

-- name: MarkNotificationRead :execrows
UPDATE notifications
SET read_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
  AND read_at IS NULL;

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications
SET read_at = CURRENT_TIMESTAMP
WHERE organization_id = sqlc.arg(organization_id)
  AND read_at IS NULL;
