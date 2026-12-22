DROP TABLE IF EXISTS face_evidence;

DROP INDEX IF EXISTS idx_face_verifications_user_status;

ALTER TABLE face_verifications
  DROP CONSTRAINT IF EXISTS face_verifications_status_check;

ALTER TABLE face_verifications
  DROP COLUMN IF EXISTS status;
