# notes-api

A REST API for personal notes: Gin, GORM, PostgreSQL, handler → service → repository.

> Every notes route needs a login: send `Authorization: Bearer <access token>`. Each user sees and changes only their own notes.

## Run it (about five minutes)

Requirements: Go and Docker.

```bash
# 1. PostgreSQL in Docker (host port 5433, so it does not clash with a local Postgres)
docker run -d --name notes-pg \
  -e POSTGRES_USER=notes -e POSTGRES_PASSWORD=notes -e POSTGRES_DB=notes \
  -p 5433:5432 postgres:16-alpine

# 2. Get the code and configure it
git clone https://github.com/bhagyanshgarg/notes-api.git && cd notes-api
cp .env.example .env        # the defaults match the container above

# 3. Start the API (creates the notes table, listens on :8080)
go run ./cmd/api
```

## Endpoints

| Method | Path | Does | Success |
|---|---|---|---|
| POST | `/api/v1/notes` | Create a note | 201 + the note |
| GET | `/api/v1/notes` | List notes, newest first; `?search=` filters by title | 200 + list |
| GET | `/api/v1/notes/:id` | Get one note | 200 + the note |
| PUT | `/api/v1/notes/:id` | Update title, body and pinned | 200 + the note |
| DELETE | `/api/v1/notes/:id` | Delete a note | 204, no body |

### Accounts and tokens

| Method | Path | Token? | Does |
|---|---|---|---|
| POST | `/api/v1/auth/register` | no | `{"email","password"}`; password 8-72 characters, stored as a bcrypt (cost 12) hash. 201 + the user, 409 if the email exists |
| POST | `/api/v1/auth/login` | no | Same body. 200 + `{"token", "refresh_token", "token_type":"Bearer", "expires_in":900}`; 401 for a wrong email or password |
| POST | `/api/v1/auth/refresh` | no | `{"refresh_token"}` → a new pair; the old refresh token stops working (single use). 401 if unknown, used or expired |
| POST | `/api/v1/auth/logout` | no | `{"refresh_token"}` → 204; that token stops working |
| GET | `/api/v1/auth/me` | yes | The logged-in user |

The access token is a JWT (HS256, signed with `JWT_SECRET`) with the claims `sub` (user ID), `role`, `iat` and `exp` (15 minutes).
The refresh token is random, valid for 7 days, and only its SHA-256 hash is stored.
A missing, malformed, expired or wrongly signed access token gets 401.

### Roles

Notes belong to the user who created them. Another user's note gives **403** on read, edit and delete, and never appears in lists.
Everyone registers as `user`. To make an admin, change the role in the database, then log in again (or refresh) so the token carries it:

```bash
docker exec notes-pg psql -U notes -c "UPDATE users SET role = 'admin' WHERE email = 'you@example.com'"
```

| Method | Path | Who |
|---|---|---|
| GET | `/api/v1/admin/users` | admins only (others get 403) |
| DELETE | `/api/v1/notes/:id` | the owner, or any admin |

Rules for notes: `title` is required, 2-200 characters after trimming; `body` is at most 10000 characters;
`priority` is optional and must be `low`, `medium` (the default) or `high`.

### Errors

Invalid input → 400, unknown ID or route → 404, anything unexpected (including a panic) → 500.
Every error has `code` and `message`; validation errors add `details`, a map of field name to message:

```json
{
  "code": "VALIDATION_FAILED",
  "message": "Request body is invalid",
  "details": {
    "title": "must be at least 2 characters",
    "priority": "must be one of: low medium high"
  }
}
```

| Status | `code` | When |
|---|---|---|
| 400 | `VALIDATION_FAILED` | a field breaks a rule, the body is not valid JSON, or the id is not a number |
| 401 | `UNAUTHORIZED` | wrong email or password, or a missing, bad or expired token |
| 403 | `FORBIDDEN` | someone else's note, or an admin-only route |
| 404 | `NOT_FOUND` | unknown note or route |
| 409 | `CONFLICT` | email already registered |
| 500 | `INTERNAL` | anything unexpected (including a panic); details are logged, never sent |

## Try it

```bash
curl -s -X POST localhost:8080/api/v1/auth/register -H "Content-Type: application/json" \
  -d '{"email":"me@example.com","password":"password123"}'
TOKEN=$(curl -s -X POST localhost:8080/api/v1/auth/login -H "Content-Type: application/json" \
  -d '{"email":"me@example.com","password":"password123"}' | python3 -c "import sys,json;print(json.load(sys.stdin)['token'])")
AUTH="Authorization: Bearer $TOKEN"

curl -s -X POST localhost:8080/api/v1/notes -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"title":"Go project","body":"Finish the notes API"}'
curl -s -H "$AUTH" "localhost:8080/api/v1/notes?search=go"
curl -s -X PUT localhost:8080/api/v1/notes/1 -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"title":"Go project","body":"Done!","pinned":true}'
curl -s -o /dev/null -w "%{http_code}\n" -X DELETE -H "$AUTH" localhost:8080/api/v1/notes/1
```

Or import [notes-api.postman_collection.json](notes-api.postman_collection.json) into Postman and run the collection top to bottom; the login request stores the tokens and each request checks its status code. Set the `baseUrl` variable if you change `PORT`.

## Security

| Feature | How it works | How to check it |
|---|---|---|
| SQL injection | Every query uses `?` placeholders. `?sort=` is checked against an allow-list (`-created_at`, `created_at`, `title`, `-title`, `-updated_at`, `updated_at`) and mapped to a fixed `ORDER BY`; anything else is a 400. | search `' OR '1'='1` returns only your own matching notes |
| CORS | Only the origins in `CORS_ALLOWED_ORIGINS`, credentials allowed. Other origins get no CORS headers (a preflight from them gets 403). | `curl -si -X OPTIONS localhost:8080/api/v1/notes -H 'Origin: http://localhost:3000' -H 'Access-Control-Request-Method: POST'` |
| Rate limits | 100 requests/minute per client IP overall, 5/minute on `POST /auth/login`; then 429 `RATE_LIMITED` with `Retry-After`. In memory, per process. | the 6th login attempt in a minute returns 429 |
| Client IP | `X-Forwarded-For` is ignored unless the connection comes from a proxy in `TRUSTED_PROXIES`, so nobody can pick their own IP to dodge the limit. Behind a proxy, set it, or all clients share one limit. | |
| Security headers | On every response, errors included: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, a `default-src 'none'` CSP, `Strict-Transport-Security`, `Cache-Control: no-store`. | `curl -I localhost:8080/api/v1/notes` |

Limits to know about: the limiter is a fixed window (a client can make up to twice the limit across a window boundary) and lives in one process; with several instances use a shared store such as Redis. HSTS only takes effect over HTTPS, so terminate TLS in front of the API.

### Dependency check

```bash
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck ./...
```

Last run (2026-12-08, Go 1.27.4): **No vulnerabilities found.**

## Configuration

Read from environment variables; in development from `.env` (git-ignored). Real variables win over `.env`.

| Variable | Required | Default | Notes |
|---|---|---|---|
| `PORT` | no | `8080` | 1-65535 |
| `DATABASE_URL` | yes | | PostgreSQL DSN; the app stops at startup without it |
| `JWT_SECRET` | yes | | at least 32 characters; `openssl rand -hex 24` makes one |
| `CORS_ALLOWED_ORIGINS` | no | none | browser origins allowed to call the API, comma-separated `scheme://host[:port]`; `*` is refused |
| `TRUSTED_PROXIES` | no | none | IPs/CIDRs of reverse proxies whose `X-Forwarded-For` is believed |
| `LOG_LEVEL` | no | `info` | debug, info, warn or error |
| `TEST_DATABASE_URL` | no | | a database the tests may wipe; database tests are skipped without it |

## Tests

```bash
docker exec notes-pg psql -U notes -c 'CREATE DATABASE notes_test'   # once
go vet ./...
go test -race ./...   # database tests empty the notes table of TEST_DATABASE_URL
```

## Layout

```
cmd/api/             startup and wiring
internal/config/     settings from the environment
internal/model/      the Note, User and RefreshToken types
internal/handler/    HTTP: bind, validate, map errors to status codes
internal/service/    business rules and the NoteRepository interface
internal/repository/ GORM storage (WithContext on every call)
internal/database/   connection and migration
```

## Operations

- **Logging:** structured logs with zap. `APP_ENV=production` (default) writes JSON; `APP_ENV=development` writes readable coloured lines. `LOG_LEVEL` sets the level. One line per request: `request_id`, `method`, `path`, `route`, `status`, `latency`, `bytes`, `client_ip` and `user_id` (when logged in). The query string is not logged. 5xx lines are `error`, 4xx `warn`.
- **Request ID:** every response has `X-Request-ID`, the same ID as in the log lines (also on the "request failed", "panic recovered" and "not ready" lines). A caller-supplied ID is kept only if it is at most 64 characters of `A-Z a-z 0-9 - _ .`; otherwise a new one is made.
- **Health:** `GET /healthz` is 200 while the process runs (no database call). `GET /readyz` pings the database (2 s timeout) and returns 503 when it is down. Both skip CORS and the rate limit and are logged at `debug` only.
- **Graceful shutdown:** Ctrl+C or SIGTERM stops new connections and waits up to 10 s for running requests, then closes the database. Proven in `internal/server/server_test.go`.

## Testing

```bash
go test ./...                                   # everything, incl. PostgreSQL integration tests
go test -short ./...                            # skips the repository integration tests
go test -race -coverprofile=cover.out ./...     # race detector + coverage
go tool cover -html=cover.out                   # see which lines are protected
```

- **Service tests** use in-memory fake repositories (`go test ./internal/service/` runs in well under a second).
- **Handler tests** use `httptest` through the real router and middleware; `TestEveryEndpointSuccessAndFailure` gives every endpoint a success and a failure case.
- **Repository tests** hit a real PostgreSQL (`TEST_DATABASE_URL`, see `.env.example`) in their own schema, so they can run in parallel with the handler tests. They are skipped with `-short` or when the variable is unset. The handler tests also need the database and skip without it.
- Last run: total coverage **81.0%**, race detector clean (handler tests take a few minutes under `-race` because of cost-12 bcrypt).
