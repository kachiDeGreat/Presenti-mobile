-- One row per worker per service date. client_punch_id makes offline queue
-- flushing idempotent: a replayed punch is a no-op instead of a duplicate.
CREATE TABLE IF NOT EXISTS attendance (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  organization_id UUID NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  membership_id UUID NOT NULL REFERENCES memberships (id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  service_date DATE NOT NULL,
  punched_at TIMESTAMPTZ NOT NULL,
  signed_out_at TIMESTAMPTZ NULL,
  attendance_status VARCHAR(20) NOT NULL DEFAULT 'ON_TIME',
  verification_method VARCHAR(20) NOT NULL,
  bssid_detected VARCHAR(32) NULL,
  latitude DOUBLE PRECISION NULL,
  longitude DOUBLE PRECISION NULL,
  distance_meters DOUBLE PRECISION NULL,
  device_id VARCHAR(128) NULL,
  biometric_verified BOOLEAN NOT NULL DEFAULT FALSE,
  face_verified BOOLEAN NOT NULL DEFAULT FALSE,
  face_confidence DOUBLE PRECISION NULL,
  client_punch_id VARCHAR(128) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT attendance_status_check
    CHECK (attendance_status IN ('ON_TIME', 'LATE')),
  CONSTRAINT attendance_method_check
    CHECK (verification_method IN ('WIFI_BSSID', 'GEO_FALLBACK')),
  CONSTRAINT attendance_org_member_date_unique
    UNIQUE (organization_id, membership_id, service_date),
  CONSTRAINT attendance_client_punch_unique UNIQUE (client_punch_id)
);

CREATE INDEX IF NOT EXISTS idx_attendance_organization_date
  ON attendance (organization_id, service_date DESC);

CREATE INDEX IF NOT EXISTS idx_attendance_membership_id
  ON attendance (membership_id);

-- Admin feed entries: tamper strikes and security alerts.
CREATE TABLE IF NOT EXISTS notifications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid (),
  organization_id UUID NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  admin_user_id UUID NULL REFERENCES users (id) ON DELETE CASCADE,
  type VARCHAR(40) NOT NULL DEFAULT 'SECURITY_ALERT',
  membership_id UUID NULL REFERENCES memberships (id) ON DELETE CASCADE,
  member_name VARCHAR(120) NOT NULL DEFAULT '',
  department VARCHAR(80) NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  strikes INTEGER NOT NULL DEFAULT 0,
  read_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notifications_org_created
  ON notifications (organization_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_notifications_admin_unread
  ON notifications (admin_user_id)
  WHERE read_at IS NULL;
