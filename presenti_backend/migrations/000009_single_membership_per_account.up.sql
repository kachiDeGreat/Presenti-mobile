-- One organization per account.
--
-- Before this rule existed an account could create several organizations.
-- Keep the earliest membership for each account and drop the duplicates so the
-- unique index can be created. Organizations left with no members are
-- unreachable (no endpoint can return them), so they are removed too.
WITH ranked AS (
  SELECT id,
         row_number() OVER (PARTITION BY user_id ORDER BY created_at, id) AS rn
  FROM memberships
)
DELETE FROM memberships
WHERE id IN (SELECT id FROM ranked WHERE rn > 1);

DELETE FROM organizations o
WHERE NOT EXISTS (
  SELECT 1 FROM memberships m WHERE m.organization_id = o.id
);

CREATE UNIQUE INDEX IF NOT EXISTS memberships_one_per_account
  ON memberships (user_id);
