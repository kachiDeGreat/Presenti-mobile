DROP INDEX IF EXISTS idx_organizations_country;

ALTER TABLE organizations
  DROP CONSTRAINT IF EXISTS organizations_schedule_mode_check;

ALTER TABLE organizations
  ADD CONSTRAINT organizations_schedule_mode_check
  CHECK (schedule_mode IN ('UNIFIED', 'PER_DAY', 'MULTI_SHIFT'));

ALTER TABLE organizations
  DROP COLUMN IF EXISTS timezone,
  DROP COLUMN IF EXISTS city,
  DROP COLUMN IF EXISTS region,
  DROP COLUMN IF EXISTS country;
