-- A membership links an account to an organization and carries the authority
-- the account has *inside that organization* (an account can be a field admin
-- in one organization and a workforce member in another).
CREATE TABLE IF NOT EXISTS memberships (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  organization_id UUID NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  role VARCHAR(32) NOT NULL DEFAULT 'workforce_member',
  status VARCHAR(20) NOT NULL DEFAULT 'ACTIVE',
  department VARCHAR(80) NOT NULL DEFAULT '',
  full_name VARCHAR(120) NOT NULL DEFAULT '',
  phone VARCHAR(30) NOT NULL DEFAULT '',
  bound_device_id VARCHAR(128) NULL,
  face_photo_url TEXT NULL,
  face_embedding JSONB NULL,
  is_face_enrolled BOOLEAN NOT NULL DEFAULT FALSE,
  face_enrolled_at TIMESTAMPTZ NULL,
  assigned_shift_id VARCHAR(40) NULL,
  tampering_strikes INTEGER NOT NULL DEFAULT 0,
  flag_reason TEXT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT memberships_role_check
    CHECK (role IN ('workforce_member', 'field_admin')),
  CONSTRAINT memberships_status_check
    CHECK (status IN ('ACTIVE', 'SUSPENDED', 'BLOCKED')),
  CONSTRAINT memberships_org_user_unique UNIQUE (organization_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_memberships_organization_id
  ON memberships (organization_id);

CREATE INDEX IF NOT EXISTS idx_memberships_user_id
  ON memberships (user_id);

-- 1-worker-1-phone: a physical device may only be bound to one membership.
CREATE UNIQUE INDEX IF NOT EXISTS memberships_bound_device_unique
  ON memberships (bound_device_id)
  WHERE bound_device_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS device_bindings (
  device_id VARCHAR(128) PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  bound_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_device_bindings_user_id
  ON device_bindings (user_id);
