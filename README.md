# notes-api

A REST API for personal notes: Gin, GORM, PostgreSQL, handler → service → repository.

> **No login yet.** Anyone who can reach the API can read and change every note. Authentication comes in a later version.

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

Rules: `title` is required, 2-200 characters after trimming; `body` is at most 10000 characters;
`priority` is optional and must be `low`, `medium` (the default) or `high`.

### Errors

Invalid input → 400, unknown ID or route → 404, anything unexpected (including a panic) → 500.
Every error has the same three fields; `details` maps field names to messages and is `{}` when the error is not about one field:

```json
{
  "error": "validation_failed",
  "message": "invalid request",
  "details": {
    "title": "must be at least 2 characters",
    "priority": "must be one of: low medium high"
  }
}
```

| Status | `error` | When |
|---|---|---|
| 400 | `validation_failed` | a field breaks a rule |
| 400 | `bad_request` | body is not valid JSON, or the id is not a number |
| 404 | `not_found` | unknown note or route |
| 500 | `internal_error` | anything unexpected; details are logged, never sent |

## Try it

```bash
curl -s -X POST localhost:8080/api/v1/notes -H "Content-Type: application/json" \
  -d '{"title":"Go project","body":"Finish the notes API"}'
curl -s "localhost:8080/api/v1/notes?search=go"
curl -s -X PUT localhost:8080/api/v1/notes/1 -H "Content-Type: application/json" \
  -d '{"title":"Go project","body":"Done!","pinned":true}'
curl -s -o /dev/null -w "%{http_code}\n" -X DELETE localhost:8080/api/v1/notes/1
```

Or import [notes-api.postman_collection.json](notes-api.postman_collection.json) into Postman and run the collection; each request checks its status code. Set the `baseUrl` variable if you change `PORT`.

## Configuration

Read from environment variables; in development from `.env` (git-ignored). Real variables win over `.env`.

| Variable | Required | Default | Notes |
|---|---|---|---|
| `PORT` | no | `8080` | 1-65535 |
| `DATABASE_URL` | yes | | PostgreSQL DSN; the app stops at startup without it |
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
internal/model/      the Note type
internal/handler/    HTTP: bind, validate, map errors to status codes
internal/service/    business rules and the NoteRepository interface
internal/repository/ GORM storage (WithContext on every call)
internal/database/   connection and migration
```
