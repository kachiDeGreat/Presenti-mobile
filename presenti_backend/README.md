# presenti-backend

Go API for Presenti — workforce attendance and physical-presence verification.

Two account types share one authentication system:

| Role | What they do |
|---|---|
| `workforce_member` | Join an organization with a code, enroll a face, clock in/out inside the geofence or Wi-Fi perimeter |
| `field_admin` | Create and configure an organization, manage members, review attendance |

A user's **account role** is the default. The authoritative, per-organization role
lives on `memberships.role`, so the same account can be an admin in one
organization and a workforce member in another.

## Stack

Gin · sqlc (pgx/v5) · PostgreSQL 17 · Redis 7 · Asynq · swag · Air

```
cmd/api              HTTP API (gin + swagger + graceful shutdown)
cmd/worker           asynq consumer + periodic auth cleanup
internal/config      env loading, rate-limit defaults
internal/db          pgxpool + generated sqlc code
internal/handlers    HTTP layer (swagger annotated)
internal/middleware  auth, role gating, CORS, headers, rate limits
internal/models      domain models + API response shapes
internal/repo        SQL via sqlc, returns domain models
internal/services    business rules (auth, presence, attendance, orgs, members)
internal/tasks       asynq client + email worker handlers
internal/utils       JWTs, OTP/token hashing, geofence + shift-window evaluation
migrations/          golang-migrate SQL
queries/             sqlc source queries
docs/                generated swagger
```

## Quick start (Docker)

```bash
cp .env.example .env      # then set JWT_SECRET and OTP_SECRET
make docker-up
```

| Service | URL / connection |
|---|---|
| API | http://localhost:8000/api/v1/ |
| Swagger UI | http://localhost:8000/api/v1/docs/index.html |
| Liveness / readiness | `/livez` · `/readyz` |
| Postgres | `localhost:5432` — `presenti` / `presenti` / `presenti` |
| Redis | `localhost:6379` |
| Mailpit UI | http://localhost:8025 |
| Adminer | http://localhost:8080 |

Migrations run automatically in the one-shot `migrate` service before the API and
worker start. Both Go processes run under Air, so edits rebuild in place.

## Local (no Docker for the Go processes)

```bash
docker compose up -d postgres redis mailpit   # infrastructure only
make migrate-up
make swagger
make dev                                      # air: API + worker
```

### Commands

```bash
make list              # everything below, described
make dev               # API + worker with Air
make dev-api
make dev-worker
make build
make swagger
make test
make test-race
make migrate-up
make migrate-down STEP=1
make migrate-create NAME=add_indexes
make docker-up | docker-down | docker-logs | docker-reset | docker-ps
```

`sqlc` and `swag` are expected on PATH:

```bash
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/swaggo/swag/cmd/swag@latest
```

## Auth

Identical to the reference backend: email + password, 6-digit OTP **or** a
verification token, refresh-token families with reuse detection, asynq-backed
email delivery with an idempotency table, Redis login lockouts, and
`/forgot-password` → `/reset-password`.

```
POST /api/v1/register              {role: workforce_member|field_admin, ...}
POST /api/v1/resend-verification
POST /api/v1/verify-otp
POST /api/v1/verify-token
POST /api/v1/login                 → access + refresh tokens
POST /api/v1/refresh
POST /api/v1/logout
POST /api/v1/forgot-password
POST /api/v1/reset-password
POST /api/v1/auth/google           {id_token, role?}   (503 if GOOGLE_CLIENT_ID is unset)
GET  /api/v1/users/me
```

Access tokens are 15 minutes, refresh tokens 24 hours (30 days with
`remember_me`). The access token carries `user_id` and `role`; the role is a
coarse pre-filter only — organization-level authority is always re-checked
against the caller's membership row.

## Domain

```
POST   /api/v1/organizations                        field admin creates an org
GET    /api/v1/organizations/me                     the caller's organization
GET    /api/v1/organizations/:id
PATCH  /api/v1/organizations/:id                    identity + location + schedule (full replace)
PATCH  /api/v1/organizations/:id/anchors            geofence + router BSSID
POST   /api/v1/organizations/:id/departments
GET    /api/v1/organizations/:id/members
GET    /api/v1/organizations/:id/attendance?date=|from=&to=
GET    /api/v1/organization-codes/:code             join-code preview

POST   /api/v1/memberships/join                     {org_code, department}
GET    /api/v1/members/:id
PATCH  /api/v1/members/:id                          name, phone, department, assigned_shift_id
PATCH  /api/v1/members/:id/status
POST   /api/v1/members/:id/face
DELETE /api/v1/members/:id/face
POST   /api/v1/members/:id/reset-device
DELETE /api/v1/members/:id

POST   /api/v1/attendance/clock-in
POST   /api/v1/attendance/clock-out
POST   /api/v1/attendance/sync                      offline queue replay
GET    /api/v1/attendance/today
GET    /api/v1/attendance/mine
```

**One organization per account.** Enforced by a unique index on
`memberships(user_id)`, so `POST /organizations` and `POST /memberships/join`
return `409` when the caller already belongs somewhere. There is deliberately
no "list organizations" endpoint. `GET /organizations/me` is the canonical
lookup (one row, `404` before onboarding), `GET /users/me` includes a compact
organization summary so the client can route without a second call, and
`GET /organizations/:id` returns any organization the caller belongs to.

### Organization location and schedule

`POST /organizations` collects `country` (ISO 3166-1 alpha-2, required),
optional `region` / `city` / `phone`, and a `timezone` (IANA, e.g.
`Africa/Lagos`) used to derive service dates and evaluate windows.

`schedule` has two branches, discriminated by `enable_multi_shift`:

| `enable_multi_shift` | `mode` | Windows live in |
|---|---|---|
| `false` | `UNIFIED` | `window_open` / `on_time_cutoff` / `sign_out_open` / `mandatory_sign_out` |
| `false` | `PER_DAY` | `per_day["0".."6"]` — same four fields per day |
| `true` | `SAME_DAILY` | `shifts[]` — the list applies to every service day |
| `true` | `VARY_BY_DAY` | `shifts[]` defines the catalogue, `per_day_shifts["0".."6"]` lists shift ids per day |

`allow_late_check_in` and `service_days` stay top-level in all four. In
`VARY_BY_DAY`, `service_days` is **derived** from the keys of `per_day_shifts`.

Each shift is `{id, name, enabled, open, cutoff, sign_out, require_sign_out_at_shift_end}`.
Ids are uppercase snake case and immutable once a member is assigned. Members
get a shift through `PATCH /members/:id` with `assigned_shift_id`; an empty
string clears it. Punches are rejected when the member has no shift, the shift
is disabled, or (in `VARY_BY_DAY`) the shift is not scheduled that day.

Fields from the wrong branch are rejected, not ignored, and every time is
validated as `HH:MM` with `open < cutoff`. `sign_out` may be earlier than
`open` for overnight shifts.

### Presence rules

A clock-in must prove presence *before* a record is created:

1. **Router BSSID** (when `verification_mode = HYBRID` and a BSSID is configured)
   — Android only; the mobile app cannot read BSSID on iOS.
2. **GPS geofence** otherwise — `distance <= radius_meters` using the haversine
   formula.

Unconfigured anchors fail closed (`422`). The shift window is evaluated from the
organization's `policy_settings` (`UNIFIED`, `PER_DAY`, `MULTI_SHIFT`, with
per-day overrides). Punches inside the window are `ON_TIME`; past the window they
are `LATE` if `allowLateSignIn` is set, otherwise rejected.

**Device binding** enforces 1-worker-1-phone: the first `device_id` to punch is
bound to the membership, and a partial unique index stops that device being
bound to anyone else.

**Idempotency**: every punch carries a `client_punch_id`; replaying the queue
returns the original row instead of duplicating it.

## Configuration

| Variable | Default | Notes |
|---|---|---|
| `DATABASE_URL` | — | required |
| `REDIS_URL` | `redis://localhost:6379/0` | rate limits + task queue |
| `PORT` | `8000` | |
| `APP_ENV` | `development` | `production` enables release mode, HSTS, disables Swagger |
| `JWT_SECRET` | — | required, ≥ 32 bytes |
| `OTP_SECRET` | — | required, ≥ 32 bytes |
| `GOOGLE_CLIENT_ID` | empty | required for `/auth/google` |
| `APP_URL` | `http://localhost:3000` | used in email links |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000` | comma-separated exact origins |
| `TRUSTED_PROXIES` | empty | comma-separated CIDRs |
| `SMTP_*`, `MAIL_FROM` | Mailpit | see `.env.example` |
| `MAX_BODY_BYTES` | `1048576` | request body cap |
| `RATE_LIMIT_*` | see `.env.example` | stricter defaults in production |

## Known limitations (v1)

- **Service dates use the organization's timezone.** `service_date` is derived
  from the punch instant converted to `organizations.timezone`; organizations
  still on the `UTC` default behave as before.
- **Face photos are stored inline** (data URI or URL) in `memberships.face_photo_url`
  rather than object storage, matching the mobile client's current behaviour.
  Move to S3/R2 presigned uploads when the app stops sending inline images.
- **No realtime channel yet.** Clients poll `/attendance/today` and
  `/organizations/:id/attendance`. SSE/WebSocket is the next step if the mobile
  app needs live admin feeds.
- **AI verification is not proxied.** Face matching and the assistant still call
  providers directly from the mobile app; moving those behind this API removes
  the API keys from the JS bundle.
