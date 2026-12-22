ALTER TABLE attendance
  DROP COLUMN IF EXISTS face_verification_id;

ALTER TABLE organizations
  DROP COLUMN IF EXISTS allow_device_biometric_fallback,
  DROP COLUMN IF EXISTS face_verification_required;

DROP TABLE IF EXISTS face_verifications;
DROP TABLE IF EXISTS face_challenges;
DROP TABLE IF EXISTS user_face_enrollments;
