-- name: GetUserByGoogleSub :one
SELECT
    id,
    first_name,
    last_name,
    email,
    password_hash,
    phone_number,
    role,
    google_sub,
    active,
    verified,
    created_at,
    updated_at
FROM users
WHERE google_sub = $1;

-- name: CreateGoogleUser :one
INSERT INTO users (
    first_name,
    last_name,
    email,
    password_hash,
    phone_number,
    role,
    google_sub,
    active,
    verified
)
VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, TRUE)
RETURNING
    id,
    first_name,
    last_name,
    email,
    password_hash,
    phone_number,
    role,
    google_sub,
    active,
    verified,
    created_at,
    updated_at;

-- name: LinkGoogleAccount :exec
UPDATE users
SET
    google_sub = $2,
    verified = TRUE,
    active = TRUE,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND google_sub IS NULL;

-- name: UpdateUserRole :exec
UPDATE users
SET
    role = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1;
