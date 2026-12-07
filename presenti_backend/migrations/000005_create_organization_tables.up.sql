-- Organizations are the Presenti tenant: a church/branch with its own
-- verification anchors (GPS geofence and/or office router BSSID).
CREATE TABLE IF NOT EXISTS organizations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  code VARCHAR(20) NOT NULL,
  name VARCHAR(120) NOT NULL,
  branch VARCHAR(120) NOT NULL DEFAULT '',
  admin_name VARCHAR(120) NOT NULL DEFAULT '',
  admin_email VARCHAR(254) NOT NULL DEFAULT '',
  admin_phone VARCHAR(30) NOT NULL DEFAULT '',
  verification_mode VARCHAR(20) NOT NULL DEFAULT 'GEOFENCE_ONLY',
  ssid_hint VARCHAR(120) NOT NULL DEFAULT '',
  target_bssid VARCHAR(32) NOT NULL DEFAULT '',
  latitude DOUBLE PRECISION NOT NULL DEFAULT 0,
  longitude DOUBLE PRECISION NOT NULL DEFAULT 0,
  radius_meters INTEGER NOT NULL DEFAULT 0,
  is_calibrated BOOLEAN NOT NULL DEFAULT FALSE,
  -- Mirrors the mobile client's PolicySettings payload (day schedules, shifts,
  -- per-day overrides). Kept as JSONB on purpose: it is read and written whole.
  policy_settings JSONB NOT NULL DEFAULT '{}'::jsonb,
  schedule_mode VARCHAR(20) NOT NULL DEFAULT 'UNIFIED',
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT organizations_verification_mode_check
    CHECK (verification_mode IN ('HYBRID', 'GEOFENCE_ONLY')),
  CONSTRAINT organizations_schedule_mode_check
    CHECK (schedule_mode IN ('UNIFIED', 'PER_DAY', 'MULTI_SHIFT')),
  CONSTRAINT organizations_radius_check
    CHECK (radius_meters >= 0 AND radius_meters <= 10000)
);

CREATE UNIQUE INDEX IF NOT EXISTS organizations_code_lower_key
  ON organizations (lower(code));

CREATE TABLE IF NOT EXISTS departments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  organization_id UUID NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  name VARCHAR(80) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT departments_org_name_unique UNIQUE (organization_id, name)
);

CREATE INDEX IF NOT EXISTS idx_departments_organization_id
  ON departments (organization_id);
