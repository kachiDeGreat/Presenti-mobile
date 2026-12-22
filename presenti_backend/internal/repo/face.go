package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"presenti/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type FaceRepository struct {
	pool *pgxpool.Pool
}

func NewFaceRepository(pool *pgxpool.Pool) *FaceRepository {
	return &FaceRepository{pool: pool}
}

func (r *FaceRepository) UpsertEnrollment(
	ctx context.Context,
	enrollment *models.FaceEnrollment,
) (*models.FaceEnrollment, error) {
	row := r.pool.QueryRow(ctx, `
		INSERT INTO user_face_enrollments (
			user_id,
			embedding_ciphertext,
			embedding_nonce,
			embedding_dim,
			model_version,
			key_version,
			calibration
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id) DO UPDATE SET
			embedding_ciphertext = EXCLUDED.embedding_ciphertext,
			embedding_nonce = EXCLUDED.embedding_nonce,
			embedding_dim = EXCLUDED.embedding_dim,
			model_version = EXCLUDED.model_version,
			key_version = EXCLUDED.key_version,
			calibration = EXCLUDED.calibration,
			updated_at = CURRENT_TIMESTAMP
		RETURNING id, user_id, embedding_ciphertext, embedding_nonce,
			embedding_dim, model_version, key_version, calibration, created_at, updated_at
	`,
		uuidToPG(enrollment.UserID),
		enrollment.EmbeddingCiphertext,
		enrollment.EmbeddingNonce,
		enrollment.EmbeddingDim,
		enrollment.ModelVersion,
		enrollment.KeyVersion,
		enrollment.Calibration,
	)

	var out models.FaceEnrollment
	var id, userID pgtype.UUID
	if err := row.Scan(
		&id,
		&userID,
		&out.EmbeddingCiphertext,
		&out.EmbeddingNonce,
		&out.EmbeddingDim,
		&out.ModelVersion,
		&out.KeyVersion,
		&out.Calibration,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	out.ID = uuidFromPG(id)
	out.UserID = uuidFromPG(userID)

	return &out, nil
}

func (r *FaceRepository) GetEnrollmentByUserID(
	ctx context.Context,
	userID string,
) (*models.FaceEnrollment, error) {
	parsed, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		SELECT id, user_id, embedding_ciphertext, embedding_nonce,
			embedding_dim, model_version, key_version, calibration, created_at, updated_at
		FROM user_face_enrollments
		WHERE user_id = $1
	`, parsed)

	var out models.FaceEnrollment
	var id, uid pgtype.UUID
	if err := row.Scan(
		&id,
		&uid,
		&out.EmbeddingCiphertext,
		&out.EmbeddingNonce,
		&out.EmbeddingDim,
		&out.ModelVersion,
		&out.KeyVersion,
		&out.Calibration,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	out.ID = uuidFromPG(id)
	out.UserID = uuidFromPG(uid)

	return &out, nil
}

func (r *FaceRepository) DeleteEnrollmentByUserID(
	ctx context.Context,
	userID string,
) error {
	parsed, err := parseUUID(userID)
	if err != nil {
		return err
	}

	_, err = r.pool.Exec(ctx, `
		DELETE FROM user_face_enrollments WHERE user_id = $1
	`, parsed)
	return err
}

// SetMembershipFaceFlag keeps the cached memberships.is_face_enrolled /
// face_enrolled_at columns in sync with the enrollment table.
func (r *FaceRepository) SetMembershipFaceFlag(
	ctx context.Context,
	userID string,
	enrolled bool,
) error {
	parsed, err := parseUUID(userID)
	if err != nil {
		return err
	}

	if enrolled {
		_, err = r.pool.Exec(ctx, `
			UPDATE memberships
			SET is_face_enrolled = TRUE,
				face_enrolled_at = COALESCE(face_enrolled_at, CURRENT_TIMESTAMP),
				updated_at = CURRENT_TIMESTAMP
			WHERE user_id = $1
		`, parsed)
		return err
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE memberships
		SET is_face_enrolled = FALSE,
			face_enrolled_at = NULL,
			updated_at = CURRENT_TIMESTAMP
		WHERE user_id = $1
	`, parsed)
	return err
}

func (r *FaceRepository) CreateChallenge(
	ctx context.Context,
	challenge *models.FaceChallenge,
) (*models.FaceChallenge, error) {
	actions, err := json.Marshal(challenge.Actions)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO face_challenges (user_id, purpose, actions, expires_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, user_id, purpose, actions, expires_at, consumed_at, created_at
	`,
		uuidToPG(challenge.UserID),
		challenge.Purpose,
		actions,
		timestamptzToPG(challenge.ExpiresAt),
	)

	return scanChallenge(row)
}

func (r *FaceRepository) GetChallengeByID(
	ctx context.Context,
	id string,
) (*models.FaceChallenge, error) {
	parsed, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		SELECT id, user_id, purpose, actions, expires_at, consumed_at, created_at
		FROM face_challenges
		WHERE id = $1
	`, parsed)

	return scanChallenge(row)
}

// ConsumeChallenge atomically marks a challenge as used. It only succeeds for
// the owning user and only while the challenge is unexpired and unused.
func (r *FaceRepository) ConsumeChallenge(
	ctx context.Context,
	id string,
	userID string,
) (bool, error) {
	challengeID, err := parseUUID(id)
	if err != nil {
		return false, err
	}
	uid, err := parseUUID(userID)
	if err != nil {
		return false, err
	}

	tag, err := r.pool.Exec(ctx, `
		UPDATE face_challenges
		SET consumed_at = CURRENT_TIMESTAMP
		WHERE id = $1
		  AND user_id = $2
		  AND consumed_at IS NULL
		  AND expires_at > CURRENT_TIMESTAMP
	`, challengeID, uid)
	if err != nil {
		return false, err
	}

	return tag.RowsAffected() == 1, nil
}

func (r *FaceRepository) CreateVerification(
	ctx context.Context,
	verification *models.FaceVerification,
) (*models.FaceVerification, error) {
	var challengeID pgtype.UUID
	if verification.ChallengeID != nil {
		challengeID = uuidToPG(*verification.ChallengeID)
	}

	if verification.Status == "" {
		verification.Status = models.FaceStatusPending
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO face_verifications (
			user_id,
			challenge_id,
			purpose,
			status,
			verified,
			reason,
			similarity,
			liveness,
			model_version,
			expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING `+verificationColumns+`
	`,
		uuidToPG(verification.UserID),
		challengeID,
		verification.Purpose,
		verification.Status,
		verification.Verified,
		verification.Reason,
		verification.Similarity,
		verification.Liveness,
		verification.ModelVersion,
		optionalTimestamptzToPG(verification.ExpiresAt),
	)

	return scanVerification(row)
}

// GetVerificationByID loads a verification row (used for job polling).
func (r *FaceRepository) GetVerificationByID(
	ctx context.Context,
	id string,
) (*models.FaceVerification, error) {
	vid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		SELECT `+verificationColumns+`
		FROM face_verifications
		WHERE id = $1
	`, vid)

	return scanVerification(row)
}

// UpdateVerificationResult stores the worker's outcome for a pending row.
func (r *FaceRepository) UpdateVerificationResult(
	ctx context.Context,
	id string,
	verification *models.FaceVerification,
) (*models.FaceVerification, error) {
	vid, err := parseUUID(id)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		UPDATE face_verifications
		SET
			status = $2,
			verified = $3,
			reason = $4,
			similarity = $5,
			liveness = $6,
			model_version = $7,
			expires_at = $8
		WHERE id = $1
		  AND status = 'pending'
		RETURNING `+verificationColumns+`
	`,
		vid,
		verification.Status,
		verification.Verified,
		verification.Reason,
		verification.Similarity,
		verification.Liveness,
		verification.ModelVersion,
		optionalTimestamptzToPG(verification.ExpiresAt),
	)

	return scanVerification(row)
}

// SaveEvidence stores the uploaded video for a pending verification job.
func (r *FaceRepository) SaveEvidence(
	ctx context.Context,
	verificationID string,
	filename string,
	content []byte,
) error {
	vid, err := parseUUID(verificationID)
	if err != nil {
		return err
	}

	_, err = r.pool.Exec(ctx, `
		INSERT INTO face_evidence (verification_id, filename, content)
		VALUES ($1, $2, $3)
		ON CONFLICT (verification_id) DO UPDATE SET
			filename = EXCLUDED.filename,
			content = EXCLUDED.content,
			created_at = CURRENT_TIMESTAMP
	`, vid, filename, content)

	return err
}

// GetEvidence returns the stored video for a verification job.
func (r *FaceRepository) GetEvidence(
	ctx context.Context,
	verificationID string,
) (string, []byte, error) {
	vid, err := parseUUID(verificationID)
	if err != nil {
		return "", nil, err
	}

	var filename string
	var content []byte
	err = r.pool.QueryRow(ctx, `
		SELECT filename, content
		FROM face_evidence
		WHERE verification_id = $1
	`, vid).Scan(&filename, &content)

	return filename, content, err
}

// DeleteEvidence removes the stored video once the job is finished.
func (r *FaceRepository) DeleteEvidence(
	ctx context.Context,
	verificationID string,
) error {
	vid, err := parseUUID(verificationID)
	if err != nil {
		return err
	}

	_, err = r.pool.Exec(ctx, `
		DELETE FROM face_evidence WHERE verification_id = $1
	`, vid)

	return err
}

// CleanupStaleEvidence fails pending verifications whose evidence is older
// than cutoff and removes that evidence. Returns how many evidence rows were
// deleted.
func (r *FaceRepository) CleanupStaleEvidence(
	ctx context.Context,
	cutoff time.Time,
) (int64, error) {
	if _, err := r.pool.Exec(ctx, `
		UPDATE face_verifications f
		SET status = 'failed', reason = $2
		WHERE f.status = 'pending'
		  AND EXISTS (
			SELECT 1 FROM face_evidence e
			WHERE e.verification_id = f.id AND e.created_at < $1
		  )
	`, cutoff, models.FaceReasonInferenceFailed); err != nil {
		return 0, err
	}

	tag, err := r.pool.Exec(ctx, `
		DELETE FROM face_evidence WHERE created_at < $1
	`, cutoff)
	if err != nil {
		return 0, err
	}

	return tag.RowsAffected(), nil
}

// ConsumeVerification atomically consumes a successful, unexpired proof that
// belongs to the given user. Returns pgx.ErrNoRows when it is not usable.
func (r *FaceRepository) ConsumeVerification(
	ctx context.Context,
	verificationID string,
	userID string,
) (*models.FaceVerification, error) {
	vid, err := parseUUID(verificationID)
	if err != nil {
		return nil, err
	}
	uid, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}

	row := r.pool.QueryRow(ctx, `
		UPDATE face_verifications
		SET consumed_at = CURRENT_TIMESTAMP
		WHERE id = $1
		  AND user_id = $2
		  AND status = 'verified'
		  AND purpose = 'verify'
		  AND verified = TRUE
		  AND consumed_at IS NULL
		  AND expires_at IS NOT NULL
		  AND expires_at > CURRENT_TIMESTAMP
		RETURNING `+verificationColumns+`
	`, vid, uid)

	return scanVerification(row)
}

func scanChallenge(row pgx.Row) (*models.FaceChallenge, error) {
	var out models.FaceChallenge
	var id, userID pgtype.UUID
	var actions []byte
	var expiresAt, createdAt pgtype.Timestamptz
	var consumedAt pgtype.Timestamptz

	if err := row.Scan(
		&id,
		&userID,
		&out.Purpose,
		&actions,
		&expiresAt,
		&consumedAt,
		&createdAt,
	); err != nil {
		return nil, err
	}

	out.ID = uuidFromPG(id)
	out.UserID = uuidFromPG(userID)
	if len(actions) > 0 {
		_ = json.Unmarshal(actions, &out.Actions)
	}
	if out.Actions == nil {
		out.Actions = []string{}
	}
	out.ExpiresAt = expiresAt.Time
	out.ConsumedAt = nullableTime(consumedAt)
	out.CreatedAt = createdAt.Time

	return &out, nil
}

const verificationColumns = `id, user_id, challenge_id, purpose, status, verified, reason,
	similarity, liveness, model_version, expires_at, consumed_at, created_at`

func scanVerification(row pgx.Row) (*models.FaceVerification, error) {
	var out models.FaceVerification
	var id, userID, challengeID pgtype.UUID
	var expiresAt, consumedAt, createdAt pgtype.Timestamptz

	if err := row.Scan(
		&id,
		&userID,
		&challengeID,
		&out.Purpose,
		&out.Status,
		&out.Verified,
		&out.Reason,
		&out.Similarity,
		&out.Liveness,
		&out.ModelVersion,
		&expiresAt,
		&consumedAt,
		&createdAt,
	); err != nil {
		return nil, err
	}

	out.ID = uuidFromPG(id)
	out.UserID = uuidFromPG(userID)
	out.ChallengeID = uuidPtr(challengeID)
	out.ExpiresAt = nullableTime(expiresAt)
	out.ConsumedAt = nullableTime(consumedAt)
	out.CreatedAt = createdAt.Time

	return &out, nil
}

func optionalTimestamptzToPG(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

// Used by tests to detect missing enrollment rows.
var ErrFaceEnrollmentNotFound = errors.New("face enrollment not found")
