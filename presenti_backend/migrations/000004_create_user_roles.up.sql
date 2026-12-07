-- Two account types: workforce members (clock in/out) and field admins (manage
-- an organization). The account role is the default; the authoritative,
-- per-organization role is stored on memberships.role.
ALTER TABLE users
  ADD COLUMN IF NOT EXISTS role VARCHAR(32) NOT NULL DEFAULT 'workforce_member';

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1
    FROM pg_constraint
    WHERE conname = 'users_role_check'
  ) THEN
    ALTER TABLE users
      ADD CONSTRAINT users_role_check
      CHECK (role IN ('workforce_member', 'field_admin'));
  END IF;
END
$$;

-- Google Sign-In: the stable subject identifier from the verified ID token.
ALTER TABLE users
  ADD COLUMN IF NOT EXISTS google_sub VARCHAR(255) NULL;

CREATE UNIQUE INDEX IF NOT EXISTS users_google_sub_key
  ON users (google_sub)
  WHERE google_sub IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_users_role ON users (role);
