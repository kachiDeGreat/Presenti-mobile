-- Reverting cannot restore deleted memberships or organizations; it only
-- removes the constraint.
DROP INDEX IF EXISTS memberships_one_per_account;
