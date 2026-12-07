-- Organization location, contact timezone and the two shift schedule modes.
ALTER TABLE organizations
  ADD COLUMN IF NOT EXISTS country VARCHAR(56) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS region VARCHAR(120),
  ADD COLUMN IF NOT EXISTS city VARCHAR(120),
  ADD COLUMN IF NOT EXISTS timezone VARCHAR(64) NOT NULL DEFAULT 'UTC';

-- schedule_mode now also carries the shift flavours. MULTI_SHIFT is kept for
-- legacy rows; new writes use SAME_DAILY / VARY_BY_DAY.
ALTER TABLE organizations
  DROP CONSTRAINT IF EXISTS organizations_schedule_mode_check;

ALTER TABLE organizations
  ADD CONSTRAINT organizations_schedule_mode_check
  CHECK (
    schedule_mode IN (
      'UNIFIED',
      'PER_DAY',
      'SAME_DAILY',
      'VARY_BY_DAY',
      'MULTI_SHIFT'
    )
  );

CREATE INDEX IF NOT EXISTS idx_organizations_country
  ON organizations (country);
