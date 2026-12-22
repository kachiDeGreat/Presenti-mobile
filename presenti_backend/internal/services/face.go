package services

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"presenti/internal/config"
	"presenti/internal/faceinfer"
	"presenti/internal/models"
	"presenti/internal/repo"
	"presenti/internal/tasks"

	"github.com/jackc/pgx/v5"
)

const minFaceQuality = 0.4

type FaceService struct {
	faceRepo *repo.FaceRepository
	analyzer FaceAnalyzer
	cfg      *config.Config
	jobs     *tasks.Client
}

func NewFaceService(
	faceRepo *repo.FaceRepository,
	analyzer FaceAnalyzer,
	cfg *config.Config,
	jobs *tasks.Client,
) *FaceService {
	return &FaceService{faceRepo: faceRepo, analyzer: analyzer, cfg: cfg, jobs: jobs}
}

func (s *FaceService) ChallengeTTL() time.Duration {
	return s.cfg.FaceChallengeTTL
}

func (s *FaceService) VerificationTTL() time.Duration {
	return s.cfg.FaceVerificationTTL
}

// CreateChallenge issues a short-lived, single-use, user-bound action
// challenge. One movement action is chosen at random so a pre-recorded video
// cannot satisfy every challenge.
func (s *FaceService) CreateChallenge(
	ctx context.Context,
	userID string,
	purpose string,
) (*models.FaceChallenge, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrFaceChallengeInvalid
	}

	purpose = strings.ToLower(strings.TrimSpace(purpose))
	if purpose == "" {
		purpose = models.FacePurposeVerify
	}
	if purpose != models.FacePurposeVerify && purpose != models.FacePurposeEnroll {
		return nil, ErrFaceInvalidPurpose
	}

	count := challengeActionCount
	if purpose == models.FacePurposeEnroll {
		count = len(faceinfer.ChallengeActionVocabulary())
	}

	actions := pickChallengeActions(count)

	return s.faceRepo.CreateChallenge(ctx, &models.FaceChallenge{
		UserID:    uid,
		Purpose:   purpose,
		Actions:   actions,
		ExpiresAt: time.Now().UTC().Add(s.cfg.FaceChallengeTTL),
	})
}

// challengeActionCount is how many distinct directed actions a verification
// challenge asks for. Two keeps the capture inside a 1.5-3 second clip at the
// current frame sampling rate while giving 12 possible ordered challenges.
// Enrollment challenges ask for the whole vocabulary (4 actions).
const challengeActionCount = 2

// pickChallengeActions draws count distinct directed actions in random order.
// look_straight is never issued: it is the implicit alignment precondition the
// timeline must start with.
func pickChallengeActions(count int) []string {
	pool := faceinfer.ChallengeActionVocabulary()

	for i := len(pool) - 1; i > 0; i-- {
		j := secureRandIndex(i + 1)
		pool[i], pool[j] = pool[j], pool[i]
	}

	if count <= 0 || count > len(pool) {
		count = len(pool)
	}

	return pool[:count]
}

// resolveChallenge loads a challenge and asserts it belongs to the user, has
// the expected purpose, is unexpired and unused, then atomically burns it.
func (s *FaceService) resolveChallenge(
	ctx context.Context,
	uid uuid.UUID,
	challengeID string,
	purpose string,
) (*models.FaceChallenge, error) {
	challengeID = strings.TrimSpace(challengeID)
	if challengeID == "" {
		return nil, ErrFaceChallengeInvalid
	}

	challenge, err := s.faceRepo.GetChallengeByID(ctx, challengeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrFaceChallengeInvalid
		}
		return nil, err
	}

	if challenge.UserID != uid {
		return nil, ErrFaceChallengeInvalid
	}

	if challenge.Purpose != purpose {
		return nil, ErrFaceChallengeInvalid
	}

	if challenge.ConsumedAt != nil {
		return nil, ErrFaceChallengeConsumed
	}

	if time.Now().UTC().After(challenge.ExpiresAt) {
		return nil, ErrFaceChallengeExpired
	}

	consumed, err := s.faceRepo.ConsumeChallenge(ctx, challengeID, uid.String())
	if err != nil {
		return nil, err
	}
	if !consumed {
		return nil, ErrFaceChallengeConsumed
	}

	return challenge, nil
}

func secureRandIndex(n int) int {
	if n <= 1 {
		return 0
	}

	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return 0
	}

	return int(binary.BigEndian.Uint32(buf) % uint32(n))
}

// prepare runs the synchronous part of enroll/verify: validate and burn the
// challenge, persist a pending verification row plus the uploaded evidence, and
// enqueue the background analysis job. The client polls GetJob for the outcome.
func (s *FaceService) prepare(
	ctx context.Context,
	userID string,
	purpose string,
	challengeID string,
	filename string,
	video []byte,
) (*models.FaceVerification, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		if purpose == models.FacePurposeEnroll {
			return nil, ErrFaceInvalidEvidence
		}
		return nil, ErrFaceChallengeInvalid
	}

	if err := s.validateEvidenceSize(video); err != nil {
		return nil, err
	}

	if s.jobs == nil {
		return nil, ErrFaceInferenceFailed
	}

	challenge, err := s.resolveChallenge(ctx, uid, challengeID, purpose)
	if err != nil {
		return nil, err
	}

	verification, err := s.faceRepo.CreateVerification(ctx, &models.FaceVerification{
		UserID:      uid,
		ChallengeID: &challenge.ID,
		Purpose:     purpose,
		Status:      models.FaceStatusPending,
		Reason:      models.FaceReasonPending,
	})
	if err != nil {
		return nil, err
	}

	verificationID := verification.ID.String()

	if err := s.faceRepo.SaveEvidence(ctx, verificationID, filename, video); err != nil {
		_, _ = s.faceRepo.UpdateVerificationResult(ctx, verificationID, &models.FaceVerification{
			Status: models.FaceStatusFailed,
			Reason: models.FaceReasonInferenceFailed,
		})
		return nil, err
	}

	if _, err := s.jobs.EnqueueFaceAnalyze(ctx, verificationID); err != nil {
		_ = s.faceRepo.DeleteEvidence(ctx, verificationID)
		_, _ = s.faceRepo.UpdateVerificationResult(ctx, verificationID, &models.FaceVerification{
			Status: models.FaceStatusFailed,
			Reason: models.FaceReasonInferenceFailed,
		})
		return nil, ErrFaceInferenceFailed
	}

	return verification, nil
}

// PrepareEnroll accepts the enrollment evidence and enqueues analysis.
func (s *FaceService) PrepareEnroll(
	ctx context.Context,
	userID string,
	challengeID string,
	filename string,
	video []byte,
) (*models.FaceVerification, error) {
	return s.prepare(ctx, userID, models.FacePurposeEnroll, challengeID, filename, video)
}

// PrepareVerify accepts the verification evidence and enqueues analysis.
func (s *FaceService) PrepareVerify(
	ctx context.Context,
	userID string,
	challengeID string,
	filename string,
	video []byte,
) (*models.FaceVerification, error) {
	return s.prepare(ctx, userID, models.FacePurposeVerify, challengeID, filename, video)
}

// GetJob returns a verification job owned by the caller (for status polling).
func (s *FaceService) GetJob(
	ctx context.Context,
	userID string,
	jobID string,
) (*models.FaceVerification, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrFaceVerificationInvalid
	}

	verification, err := s.faceRepo.GetVerificationByID(ctx, strings.TrimSpace(jobID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrFaceJobNotFound
		}
		return nil, err
	}

	if verification.UserID != uid {
		return nil, ErrFaceJobNotFound
	}

	return verification, nil
}

// ProcessVerification is the worker side of a face job: load the pending row
// and its evidence, run inference, apply the enroll/verify rules and persist
// the terminal outcome. Returning a non-nil error asks Asynq to retry (the row
// stays pending and evidence stays stored); the task handler marks the row
// failed once retries are exhausted.
func (s *FaceService) ProcessVerification(
	ctx context.Context,
	verificationID string,
) error {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()

	verification, err := s.faceRepo.GetVerificationByID(ctx, verificationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}

	if verification.Status != models.FaceStatusPending {
		// Duplicate delivery after completion: just drop leftover evidence.
		_ = s.faceRepo.DeleteEvidence(ctx, verificationID)
		return nil
	}

	filename, video, err := s.faceRepo.GetEvidence(ctx, verificationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s.finish(ctx, verificationID, &models.FaceVerification{
				Status: models.FaceStatusFailed,
				Reason: models.FaceReasonInvalidEvidence,
			})
		}
		return err
	}

	result, analyzeErr := s.analyzer.Analyze(ctx, filename, video)
	if analyzeErr != nil {
		// Retryable: face service unavailable or timed out.
		return ErrFaceInferenceFailed
	}

	switch verification.Purpose {
	case models.FacePurposeEnroll:
		return s.processEnrollment(ctx, verification, result)
	case models.FacePurposeVerify:
		return s.processVerification(ctx, verification, result)
	default:
		return s.finish(ctx, verificationID, &models.FaceVerification{
			Status: models.FaceStatusRejected,
			Reason: models.FaceReasonInvalidRequest,
		})
	}
}

// FailVerification marks a pending job failed after retries are exhausted.
func (s *FaceService) FailVerification(
	ctx context.Context,
	verificationID string,
	reason string,
) error {
	_, err := s.faceRepo.UpdateVerificationResult(ctx, verificationID, &models.FaceVerification{
		Status: models.FaceStatusFailed,
		Reason: reason,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	_ = s.faceRepo.DeleteEvidence(ctx, verificationID)
	return nil
}

// finish persists the terminal outcome and clears the stored video.
func (s *FaceService) finish(
	ctx context.Context,
	verificationID string,
	outcome *models.FaceVerification,
) error {
	if _, err := s.faceRepo.UpdateVerificationResult(ctx, verificationID, outcome); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Already completed by another delivery; still clean up evidence.
			_ = s.faceRepo.DeleteEvidence(ctx, verificationID)
			return nil
		}
		return err
	}

	_ = s.faceRepo.DeleteEvidence(ctx, verificationID)
	return nil
}

func (s *FaceService) processEnrollment(
	ctx context.Context,
	verification *models.FaceVerification,
	result *faceinfer.AnalyzeResult,
) error {
	id := verification.ID.String()
	modelVersion := s.modelVersion(result)

	reject := func(reason string) error {
		return s.finish(ctx, id, &models.FaceVerification{
			Status:       models.FaceStatusRejected,
			Verified:     false,
			Reason:       reason,
			Liveness:     &result.Liveness,
			ModelVersion: modelVersion,
		})
	}

	if reason := s.evaluateQualityAndLiveness(result); reason != "" {
		return reject(reason)
	}

	neutralYaw, neutralPitch, amplitude := faceinfer.Calibrate(result.Yaw, result.Pitch)
	if amplitude["up"] < faceinfer.MinEnrollPitchAmplitude ||
		amplitude["down"] < faceinfer.MinEnrollPitchAmplitude ||
		amplitude["left"] < faceinfer.MinEnrollYawAmplitude ||
		amplitude["right"] < faceinfer.MinEnrollYawAmplitude {
		return reject(models.FaceReasonInsufficientMove)
	}

	if verification.ChallengeID == nil {
		return reject(models.FaceReasonChallengeFailed)
	}

	challenge, err := s.faceRepo.GetChallengeByID(ctx, verification.ChallengeID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reject(models.FaceReasonChallengeFailed)
		}
		return err
	}

	if challenge.Purpose != models.FacePurposeEnroll ||
		!faceinfer.ChallengeSatisfied(challenge.Actions, result.Poses) {
		return reject(models.FaceReasonChallengeFailed)
	}

	calibrationJSON, err := json.Marshal(models.FaceCalibration{
		NeutralPitch: float64(neutralPitch),
		NeutralYaw:   float64(neutralYaw),
		Amplitude:    amplitude,
	})
	if err != nil {
		return reject(models.FaceReasonInferenceFailed)
	}

	plain := EncodeEmbedding(result.Embedding)
	ciphertext, nonce, err := EncryptEmbedding(s.cfg.FaceEncryptionKey, plain)
	if err != nil {
		return s.finish(ctx, id, &models.FaceVerification{
			Status: models.FaceStatusFailed,
			Reason: models.FaceReasonInferenceFailed,
		})
	}

	if _, err := s.faceRepo.UpsertEnrollment(ctx, &models.FaceEnrollment{
		UserID:              verification.UserID,
		EmbeddingCiphertext: ciphertext,
		EmbeddingNonce:      nonce,
		EmbeddingDim:        len(result.Embedding),
		ModelVersion:        modelVersion,
		KeyVersion:          1,
		Calibration:         calibrationJSON,
	}); err != nil {
		return err
	}

	if err := s.faceRepo.SetMembershipFaceFlag(ctx, verification.UserID.String(), true); err != nil {
		return err
	}

	return s.finish(ctx, id, &models.FaceVerification{
		Status:       models.FaceStatusVerified,
		Verified:     true,
		Reason:       models.FaceReasonMatch,
		Liveness:     &result.Liveness,
		ModelVersion: modelVersion,
	})
}

func (s *FaceService) processVerification(
	ctx context.Context,
	verification *models.FaceVerification,
	result *faceinfer.AnalyzeResult,
) error {
	id := verification.ID.String()
	modelVersion := s.modelVersion(result)

	reject := func(reason string, similarity *float64) error {
		return s.finish(ctx, id, &models.FaceVerification{
			Status:       models.FaceStatusRejected,
			Verified:     false,
			Reason:       reason,
			Similarity:   similarity,
			Liveness:     &result.Liveness,
			ModelVersion: modelVersion,
		})
	}

	if reason := s.evaluateQualityAndLiveness(result); reason != "" {
		return reject(reason, nil)
	}

	enrollment, err := s.faceRepo.GetEnrollmentByUserID(ctx, verification.UserID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reject(models.FaceReasonNotEnrolled, nil)
		}
		return err
	}

	if enrollment.ModelVersion != "" && result.ModelVersion != "" &&
		enrollment.ModelVersion != result.ModelVersion {
		// Embeddings from different model versions are not comparable.
		return reject(models.FaceReasonEmbeddingMismatch, nil)
	}

	plain, err := DecryptEmbedding(
		s.cfg.FaceEncryptionKey,
		enrollment.EmbeddingCiphertext,
		enrollment.EmbeddingNonce,
	)
	if err != nil {
		return s.finish(ctx, id, &models.FaceVerification{
			Status: models.FaceStatusFailed,
			Reason: models.FaceReasonInferenceFailed,
		})
	}

	enrolled := DecodeEmbedding(plain)
	similarity := CosineSimilarity(enrolled, result.Embedding)
	if similarity < s.cfg.FaceMatchThreshold {
		return reject(models.FaceReasonEmbeddingMismatch, &similarity)
	}

	if verification.ChallengeID == nil {
		return reject(models.FaceReasonChallengeFailed, &similarity)
	}

	challenge, err := s.faceRepo.GetChallengeByID(ctx, verification.ChallengeID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reject(models.FaceReasonChallengeFailed, &similarity)
		}
		return err
	}

	if challenge.Purpose != models.FacePurposeVerify ||
		!faceinfer.ChallengeSatisfied(challenge.Actions, result.Poses) {
		return reject(models.FaceReasonChallengeFailed, &similarity)
	}

	expiresAt := time.Now().UTC().Add(s.cfg.FaceVerificationTTL)

	return s.finish(ctx, id, &models.FaceVerification{
		Status:       models.FaceStatusVerified,
		Verified:     true,
		Reason:       models.FaceReasonMatch,
		Similarity:   &similarity,
		Liveness:     &result.Liveness,
		ModelVersion: modelVersion,
		ExpiresAt:    &expiresAt,
	})
}

func (s *FaceService) Status(
	ctx context.Context,
	userID string,
) (bool, *models.FaceEnrollment, error) {
	enrollment, err := s.faceRepo.GetEnrollmentByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil, nil
		}
		return false, nil, err
	}

	return true, enrollment, nil
}

func (s *FaceService) DeleteEnrollment(ctx context.Context, userID string) error {
	if err := s.faceRepo.DeleteEnrollmentByUserID(ctx, userID); err != nil {
		return err
	}

	return s.faceRepo.SetMembershipFaceFlag(ctx, userID, false)
}

// ConsumeVerification validates and burns a successful verification proof for
// attendance clock-in. A proof can only be used once by the user it belongs to.
func (s *FaceService) ConsumeVerification(
	ctx context.Context,
	userID string,
	verificationID string,
) (*models.FaceVerification, error) {
	if strings.TrimSpace(verificationID) == "" {
		return nil, ErrFaceVerificationInvalid
	}

	verification, err := s.faceRepo.ConsumeVerification(ctx, verificationID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrFaceVerificationInvalid
		}
		return nil, err
	}

	return verification, nil
}

func (s *FaceService) validateEvidenceSize(video []byte) error {
	if len(video) == 0 {
		return ErrFaceInvalidEvidence
	}
	if s.cfg.FaceMaxUploadBytes > 0 && int64(len(video)) > s.cfg.FaceMaxUploadBytes {
		return ErrFaceEvidenceTooLarge
	}
	return nil
}

func (s *FaceService) modelVersion(result *faceinfer.AnalyzeResult) string {
	if result != nil && result.ModelVersion != "" {
		return result.ModelVersion
	}
	return s.cfg.FaceModelVersion
}

func (s *FaceService) evaluateQualityAndLiveness(result *faceinfer.AnalyzeResult) string {
	if result == nil {
		return models.FaceReasonNoFace
	}
	if result.FaceCountMax > 1 {
		return models.FaceReasonMultipleFaces
	}
	if len(result.Embedding) == 0 {
		if result.Reason != "" {
			return result.Reason
		}
		return models.FaceReasonNoFace
	}
	if !result.OK {
		if result.Reason != "" {
			return result.Reason
		}
		return models.FaceReasonNoFace
	}
	if result.Quality < minFaceQuality {
		return models.FaceReasonLowQuality
	}
	if result.Liveness < s.cfg.FaceLivenessThreshold {
		return models.FaceReasonLivenessFailed
	}
	return ""
}

func faceReasonMessage(reason string) string {
	switch reason {
	case models.FaceReasonMatch:
		return "Face verified."
	case models.FaceReasonNoFace:
		return "No face detected. Please face the camera and try again."
	case models.FaceReasonMultipleFaces:
		return "Multiple faces detected. Only the account holder should be in frame."
	case models.FaceReasonLowQuality:
		return "The scan was not clear enough. Please try again in better lighting."
	case models.FaceReasonLivenessFailed:
		return "Liveness check failed. Please scan your real face and try again."
	case models.FaceReasonEmbeddingMismatch:
		return "Face did not match the enrolled profile."
	case models.FaceReasonNotEnrolled:
		return "You need to enroll your face first."
	case models.FaceReasonInsufficientMove:
		return "Not enough head movement detected. Move further in each prompted direction and try again."
	case models.FaceReasonChallengeFailed:
		return "Required challenge actions were not detected. Please follow the prompts."
	case models.FaceReasonInvalidEvidence:
		return "The video could not be read. Please record a short clip and try again."
	default:
		return "Face verification failed."
	}
}
