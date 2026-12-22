DROP INDEX IF EXISTS idx_face_verifications_challenge;

ALTER TABLE user_face_enrollments
  DROP COLUMN IF EXISTS calibration;
