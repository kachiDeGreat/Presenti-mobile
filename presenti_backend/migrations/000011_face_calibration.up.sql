-- Recording per-user pitch/yaw calibration at enrollment requires the
-- challenged 4-action enrollment flow; pre-flow dev enrollments are not
-- compatible, so clear the face tables and start fresh.
DELETE FROM face_verifications;
DELETE FROM face_challenges;
DELETE FROM user_face_enrollments;
UPDATE memberships SET is_face_enrolled = FALSE WHERE is_face_enrolled = TRUE;

ALTER TABLE user_face_enrollments
  ADD COLUMN IF NOT EXISTS calibration JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS idx_face_verifications_challenge
  ON face_verifications (challenge_id);
