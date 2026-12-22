-- Face enroll/verify become asynchronous: the API stores a pending verification
-- row plus the uploaded evidence and enqueues an Asynq job; the worker runs
-- inference, updates the row and deletes the evidence.
ALTER TABLE face_verifications
  ADD COLUMN IF NOT EXISTS status VARCHAR(20) NOT NULL DEFAULT 'pending';

UPDATE face_verifications
SET status = CASE WHEN verified THEN 'verified' ELSE 'rejected' END;

ALTER TABLE face_verifications
  DROP CONSTRAINT IF EXISTS face_verifications_status_check;

ALTER TABLE face_verifications
  ADD CONSTRAINT face_verifications_status_check
  CHECK (status IN ('pending', 'verified', 'rejected', 'failed'));

CREATE INDEX IF NOT EXISTS idx_face_verifications_user_status
  ON face_verifications (user_id, status);

CREATE TABLE IF NOT EXISTS face_evidence (
  verification_id UUID PRIMARY KEY REFERENCES face_verifications (id) ON DELETE CASCADE,
  filename TEXT NOT NULL,
  content BYTEA NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_face_evidence_created
  ON face_evidence (created_at);
