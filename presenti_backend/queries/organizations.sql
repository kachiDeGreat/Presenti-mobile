-- name: CreateOrganization :one
INSERT INTO organizations (
    code,
    name,
    branch,
    country,
    region,
    city,
    timezone,
    admin_name,
    admin_email,
    admin_phone,
    verification_mode,
    ssid_hint,
    target_bssid,
    latitude,
    longitude,
    radius_meters,
    is_calibrated,
    policy_settings,
    schedule_mode
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16, $17, $18, $19
)
RETURNING *;

-- name: GetOrganizationByID :one
SELECT *
FROM organizations
WHERE id = $1;

-- name: GetOrganizationByCode :one
SELECT *
FROM organizations
WHERE lower(code) = lower(sqlc.arg(code));

-- name: UpdateOrganizationAnchors :one
UPDATE organizations
SET
    verification_mode = sqlc.arg(verification_mode),
    ssid_hint = sqlc.arg(ssid_hint),
    target_bssid = sqlc.arg(target_bssid),
    latitude = sqlc.arg(latitude),
    longitude = sqlc.arg(longitude),
    radius_meters = sqlc.arg(radius_meters),
    is_calibrated = sqlc.arg(is_calibrated),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UpdateOrganizationSettings :one
UPDATE organizations
SET
    name = sqlc.arg(name),
    branch = sqlc.arg(branch),
    code = sqlc.arg(code),
    country = sqlc.arg(country),
    region = sqlc.arg(region),
    city = sqlc.arg(city),
    timezone = sqlc.arg(timezone),
    admin_phone = sqlc.arg(admin_phone),
    policy_settings = sqlc.arg(policy_settings),
    schedule_mode = sqlc.arg(schedule_mode),
    face_verification_required = sqlc.arg(face_verification_required),
    allow_device_biometric_fallback = sqlc.arg(allow_device_biometric_fallback),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteOrganization :exec
DELETE FROM organizations
WHERE id = sqlc.arg(id);

-- name: CreateDepartment :execrows
INSERT INTO departments (organization_id, name)
VALUES (sqlc.arg(organization_id), sqlc.arg(name))
ON CONFLICT (organization_id, name) DO NOTHING;

-- name: ListDepartments :many
SELECT *
FROM departments
WHERE organization_id = sqlc.arg(organization_id)
ORDER BY name;

-- name: GetDepartmentByName :one
SELECT *
FROM departments
WHERE organization_id = sqlc.arg(organization_id)
  AND lower(name) = lower(sqlc.arg(name));

-- name: DeleteDepartment :execrows
DELETE FROM departments
WHERE organization_id = sqlc.arg(organization_id)
  AND id = sqlc.arg(id);
