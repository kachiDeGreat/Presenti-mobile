-- Server-side 1:1 face verification.
--
-- Biometric templates live in user_face_enrollments encrypted application-side
-- (AES-256-GCM); the database only ever sees ciphertext + nonce.
-- Challenges are short-lived, single-use and bound to the authenticated user.
-- face_verifications is both the verification audit trail and the source of the
-- short-lived proof consumed by attendance clock-in.

CREATE TABLE IF NOT EXISTS user_face_enrollments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  user_id UUID NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
  embedding_ciphertext BYTEA NOT NULL,
  embedding_nonce BYTEA NOT NULL,
  embedding_dim INT NOT NULL DEFAULT 128,
  model_version VARCHAR(100) NOT NULL,
  key_version INT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS face_challenges (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  purpose VARCHAR(30) NOT NULL DEFAULT 'verify',
  actions JSONB NOT NULL DEFAULT '[]'::jsonb,
  expires_at TIMESTAMPTZ NOT NULL,
  consumed_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT face_challenge_purpose_check
    CHECK (purpose IN ('verify', 'enroll'))
);

CREATE INDEX IF NOT EXISTS idx_face_challenges_user
  ON face_challenges (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS face_verifications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  challenge_id UUID NULL REFERENCES face_challenges (id) ON DELETE SET NULL,
  purpose VARCHAR(30) NOT NULL DEFAULT 'verify',
  verified BOOLEAN NOT NULL DEFAULT FALSE,
  reason VARCHAR(60) NOT NULL DEFAULT '',
  similarity DOUBLE PRECISION NULL,
  liveness DOUBLE PRECISION NULL,
  model_version VARCHAR(100) NOT NULL DEFAULT '',
  -- Only successful verifications get an expiry and can be consumed once by
  -- attendance clock-in.
  expires_at TIMESTAMPTZ NULL,
  consumed_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_face_verifications_user
  ON face_verifications (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_face_verifications_expiry
  ON face_verifications (user_id, expires_at)
  WHERE consumed_at IS NULL;

-- Organization face policy. Face verification is mandatory by default; device
-- biometric fallback is opt-in per organization and still recorded on the
-- attendance row (face_verified = false, biometric_verified = true).
ALTER TABLE organizations
  ADD COLUMN IF NOT EXISTS face_verification_required BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN IF NOT EXISTS allow_device_biometric_fallback BOOLEAN NOT NULL DEFAULT FALSE;

-- Attendance links to the server-issued verification proof it consumed.
ALTER TABLE attendance
  ADD COLUMN IF NOT EXISTS face_verification_id UUID NULL
  REFERENCES face_verifications (id) ON DELETE SET NULL;
