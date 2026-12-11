# Change Window

Change Window helps operations teams schedule planned maintenance, compare overlapping service windows, and record approval decisions. This is Project 14 of the web portfolio. Its responsive interface supports Turkish and English.

## Screenshots

| Maintenance overview | Approval and conflict review | Turkish mobile overview |
| --- | --- | --- |
| [![English overview](docs/screenshots/overview-en.png)](docs/screenshots/overview-en.png) | [![English approval review](docs/screenshots/review-en.png)](docs/screenshots/review-en.png) | [![Turkish overview on mobile](docs/screenshots/overview-tr-mobile.png)](docs/screenshots/overview-tr-mobile.png) |

## Features

- Request a maintenance window for a service with a reason, impact level, and rollback plan.
- Filter the schedule by service, status, or search term and render it in a selected time zone. htmx swaps the results and keeps the filter URL. Standard GET forms work with JavaScript disabled.
- Warn reviewers when a pending request conflicts with an approved window for the same service.
- Approve, decline, or cancel requests according to role. Each decision records the actor, timestamp, and note.
- Protect approval decisions against stale submissions and concurrent attempts. Windows may touch at their endpoints.

## Stack and architecture

| Technology | Role |
| --- | --- |
| Go 1.27 and `net/http` | HTTP routing, server startup, time-zone validation, and session management |
| Go `html/template` and htmx | Escaped server-rendered pages and schedule fragments |
| PostgreSQL 17 and pgx | Transactional decisions, persistent sessions, and range-based exclusion constraints |
| Go tests, Playwright, and axe | Time-zone and authorization cases, PostgreSQL concurrency, browser workflows, and accessibility checks |
| Docker Compose and GitHub Actions | Reproducible setup, verification, and runtime artifacts |

```mermaid
flowchart LR
    Users["Requester and approver"] --> HTTP["Go HTTP handlers"]
    HTTP --> Templates["HTML templates and htmx fragments"]
    HTTP --> Domain["Schedule validation and role checks"]
    Domain --> Store["pgx data store"]
    Store --> PG[("PostgreSQL")]
```

The app converts wall clock input to UTC and preserves the source time zone. During daylight-saving transitions, it rejects skipped and ambiguous input and lets users enter a precise window in UTC.

Each decision transaction locks the service and the change. PostgreSQL’s GiST exclusion constraint rejects overlapping approved ranges for the same service, including writes that bypass the application. The range includes its start and excludes its end, so two adjacent windows can both be approved. State and history commit together. A unique request key makes identical submission retries idempotent.

## Database schema

```mermaid
erDiagram
    SERVICES ||--o{ CHANGES : schedules
    USERS ||--o{ CHANGES : requests
    USERS ||--o{ SESSIONS : authenticates
    USERS ||--o{ CHANGE_EVENTS : records
    CHANGES ||--|{ CHANGE_EVENTS : records
    CHANGES {
      bigint id PK
      uuid request_key UK
      smallint service_id FK
      string title
      string impact
      string requested_by FK
      datetime start_at
      datetime end_at
      string original_zone
      string state
    }
    CHANGE_EVENTS {
      bigint id PK
      bigint change_id FK
      string actor FK
      string action
      string note
      datetime recorded_at
    }
```

The initial schema installs `btree_gist`, provisions the service catalog, and defines the approved-window exclusion rule. The startup initializer holds an advisory lock while applying the idempotent schema. [SQL schema](internal/schedule/schema.sql)

## Project layout

```text
change-window/
├── .github/workflows/verify.yml
├── cmd/change-window/
├── docs/screenshots/
├── internal/
│   ├── schedule/
│   └── web/
│       ├── static/
│       └── templates/
├── scripts/
├── tests/browser/
├── compose.yml
├── Dockerfile
├── go.mod
└── package.json
```

## Local setup

Install Docker with Compose. Node.js 24 or newer is required for browser tests. From Bash or Git Bash in a fresh checkout, create credentials and start the services.

```bash
printf 'POSTGRES_PASSWORD=%s\nREQUESTER_PASSWORD=%s\nAPPROVER_PASSWORD=%s\nCW_DEMO=true\n' "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" > .env
docker compose up --build -d --wait
```

Open [the English sign-in](http://127.0.0.1:4203/en/login) or [the Turkish sign-in](http://127.0.0.1:4203/tr/login). Sign in as `requester` with `REQUESTER_PASSWORD`, or as `approver` with `APPROVER_PASSWORD`. Demo windows are fictional. Docker Compose uses a named PostgreSQL volume that persists across `docker compose down`.

For a private instance, keep `CW_DEMO=false` when initializing a fresh database. Configure the public HTTPS origin in `CW_ORIGIN` and enable `CW_SECURE_COOKIES=true` when serving over HTTPS. The app stores hashed passwords and session tokens and requires a CSRF token on mutations.

## Tests

```bash
docker compose --profile verify run --rm --no-deps --build verify
node scripts/check-coverage.mjs
npm ci
npx playwright install chromium
npm run test:e2e
npm run screenshots
```

The Go suite provisions an isolated PostgreSQL schema and exercises competing approvals, adjacent windows, cancellation, role checks, request retries, session revocation, and daylight-saving transitions. The coverage check requires 65% statement coverage in the scheduling package. Playwright verifies keyboard navigation, automated accessibility, htmx without a page reload, Turkish mobile layout, and the end-to-end approval flow. Run browser tests on demo data because they create sample windows.

GitHub Actions validates pushes to `main`, `dev`, and `test`. Each successful run attaches the tested image and Go coverage profile and records the revision in the matching GitHub Environment. The demo runs through local Docker Compose.

## Roadmap

- Service ownership and custom approval groups.
- Maintenance calendar export and team notifications.
- Recurring windows and organization-specific blackout periods.

## Assets and license

The operations-room image was created with the built-in image generation tool. DM Sans is bundled under the SIL Open Font License. [Operations-room photo](internal/web/static/operations.webp) · [Font license](internal/web/static/DM-Sans-LICENSE.txt)

<details>
<summary>Operations-room image generation prompt</summary>

> Photorealistic editorial photograph for a scheduled maintenance operations dashboard. A quiet contemporary network operations room with dark navy desks and two distant operators seen from behind on the right, soft out-of-focus wall monitors showing abstract cyan and periwinkle lines with zero readable text, and evening light through high windows. Wide landscape crop, focal area on the right, restrained indigo and slate palette, realistic documentary lighting, approachable professional workspace. No logos, no readable text, no watermark.

</details>

The code is released under the [MIT License](LICENSE).
