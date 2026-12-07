-- name: CreateMembership :one
INSERT INTO memberships (
    organization_id,
    user_id,
    role,
    status,
    department,
    full_name,
    phone
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetMembershipByID :one
SELECT *
FROM memberships
WHERE id = sqlc.arg(id);

-- name: GetMembershipForUserInOrg :one
SELECT *
FROM memberships
WHERE organization_id = sqlc.arg(organization_id)
  AND user_id = sqlc.arg(user_id);

-- name: GetActiveMembershipForUser :one
SELECT *
FROM memberships
WHERE user_id = sqlc.arg(user_id)
  AND status = 'ACTIVE'
ORDER BY created_at
LIMIT 1;

-- name: ListMembershipsByOrg :many
SELECT *
FROM memberships
WHERE organization_id = sqlc.arg(organization_id)
ORDER BY full_name;

-- name: ListMembershipsByOrgAndStatus :many
SELECT *
FROM memberships
WHERE organization_id = sqlc.arg(organization_id)
  AND status = sqlc.arg(status)
ORDER BY full_name;

-- name: CountMembershipsByOrg :one
SELECT count(*) AS total
FROM memberships
WHERE organization_id = sqlc.arg(organization_id);

-- name: UpdateMembershipStatus :one
UPDATE memberships
SET
    status = sqlc.arg(status),
    flag_reason = sqlc.arg(flag_reason),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UpdateMembershipProfile :one
UPDATE memberships
SET
    department = sqlc.arg(department),
    full_name = sqlc.arg(full_name),
    phone = sqlc.arg(phone),
    assigned_shift_id = sqlc.arg(assigned_shift_id),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UpdateMembershipFace :one
UPDATE memberships
SET
    face_photo_url = sqlc.arg(face_photo_url),
    face_embedding = sqlc.arg(face_embedding),
    is_face_enrolled = TRUE,
    face_enrolled_at = CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ClearMembershipFace :one
UPDATE memberships
SET
    face_photo_url = NULL,
    face_embedding = NULL,
    is_face_enrolled = FALSE,
    face_enrolled_at = NULL,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetMembershipDevice :one
UPDATE memberships
SET
    bound_device_id = sqlc.arg(bound_device_id),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ResetMembershipDevice :one
UPDATE memberships
SET
    bound_device_id = NULL,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: IncrementTamperingStrikes :one
UPDATE memberships
SET
    tampering_strikes = tampering_strikes + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteMembership :exec
DELETE FROM memberships
WHERE id = sqlc.arg(id);

-- name: GetMembershipByDeviceID :one
SELECT *
FROM memberships
WHERE bound_device_id = sqlc.arg(bound_device_id);

-- name: ListMembershipEmails :many
SELECT m.id AS membership_id, u.email
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.organization_id = sqlc.arg(organization_id);

-- name: UpsertDeviceBinding :exec
INSERT INTO device_bindings (device_id, organization_id, user_id)
VALUES (sqlc.arg(device_id), sqlc.arg(organization_id), sqlc.arg(user_id))
ON CONFLICT (device_id) DO UPDATE
SET
    organization_id = EXCLUDED.organization_id,
    user_id = EXCLUDED.user_id,
    bound_at = CURRENT_TIMESTAMP;

-- name: DeleteDeviceBinding :exec
DELETE FROM device_bindings
WHERE device_id = sqlc.arg(device_id);
