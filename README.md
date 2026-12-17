# Relay

**Recover a lead when the CRM saves it but the reply never arrives.**

A form submission can be delivered twice. A CRM can commit a write before a timeout. Relay separates the event it received, the business action it owes, and the evidence that an external change happened.

**Current milestone · M0 — durable intake.** The Go API accepts synthetic IDs, deduplicates them and persists pending actions in PostgreSQL. A separate simulation illustrates how recovery should work. The API stops at `ready`. No worker sends anything to a CRM yet.

[Continue on another computer](CONTEXT.md) · [Master prompt](MASTER_PROMPT.md) · [Agent instructions](AGENTS.md) · [Design](docs/ARCHITECTURE.md) · [Milestones](docs/ROADMAP.md)

## First run

Use Go 1.26.x. From the repository root, run the following in PowerShell, Bash or another shell. The first run downloads Go modules. The demo and unit tests need no running services or API keys.

```sh
go mod download
go mod verify
go run ./cmd/relay demo
go test -count=1 -v ./...
```

The simulation shows three possible outcomes after a missing acknowledgement.

| What the simulator knows | Blind retry | Relay decision | Final simulated rows |
| --- | ---: | --- | ---: |
| The first write committed | 2 rows | Mark done after verification | 1 |
| No write occurred and none can arrive later | 1 row | Retry after verification | 1 |
| A write committed but lookup is unavailable | 2 rows | Hold for review | 1 |

The worker in the scenario only sees the evidence available to it. The simulator can see every row. These are illustrative results. For real database coverage follow the next steps.

## Run the intake API

Use Docker with Compose v2 for PostgreSQL 17, or supply an existing **disposable local** database via `RELAY_DATABASE_URL`. The server reads process environment variables directly. There is no dotenv loader.

```sh
docker compose up -d --wait db
go run ./cmd/relay migrate
go run ./cmd/relay serve
```

Leave that terminal open. In a second terminal at the repository root, send the sample event twice.

**PowerShell**

```powershell
$base = 'http://127.0.0.1:8080'
Invoke-RestMethod "$base/readyz"
1..2 | ForEach-Object {
  $r = Invoke-WebRequest -UseBasicParsing -Method Post -Uri "$base/v1/tenants/demo/events" -ContentType 'application/json' -InFile ./examples/event.json
  $r.StatusCode
  $r.Content
}
Invoke-RestMethod "$base/v1/tenants/demo/leads/lead_42"
```

**Bash**

```sh
base=http://127.0.0.1:8080
curl -fsS "$base/readyz"
for i in 1 2; do
  curl -i -H 'Content-Type: application/json' --data-binary @examples/event.json "$base/v1/tenants/demo/events"
done
curl -fsS "$base/v1/tenants/demo/leads/lead_42"
```

In a fresh database expect `202` and then `200`. The second receipt is:

```json
{"tenant_id":"demo","lead_id":"lead_42","state":"ready","new_action":false,"new_event":false}
```

The database persists between runs. If this example already exists, both responses will be `200`. Change the tenant in the URL to try a fresh namespace. Stop the API with Ctrl+C. Use `docker compose stop db` to stop the database and keep its volume.

## HTTP contract

| Request | Meaning |
| --- | --- |
| `GET /healthz` | Process liveness |
| `GET /readyz` | Database and intake tables reachable, otherwise `503` |
| `POST /v1/tenants/{tenant}/events` | Accept one JSON object containing exactly `event_id` and `lead_id` |
| `GET /v1/tenants/{tenant}/leads/{lead}` | Read the action state, or `404` if missing |

IDs use 1–64 ASCII letters, digits, hyphens or underscores. Use `application/json`. Bodies are limited to 4 KiB. Malformed or duplicate keys return `400`, oversized input can return `413` and other media types return `415`.

- `202` creates a new pending action. The receipt says nothing about external delivery.
- `200` returns an existing action. A distinct event for that lead has `new_event=true`.
- `409` rejects an event ID already bound to a different lead in this tenant. No partial action survives.
- `503` means persistence could not be confirmed. Replay the **same IDs** to resolve the outcome.

**Local sandbox only.** HTTP listens on `127.0.0.1:8080`. Compose publishes PostgreSQL on `127.0.0.1:55432` with throwaway credentials. The default application URL matches the example below. Anyone with local access can choose a tenant. There is no authentication, authorization or signature verification. Use synthetic identifiers and keep both ports private.

## Verification

The PostgreSQL tests require `RELAY_TEST_DATABASE_URL`. Without it, Go prints skips under `-v`. Each database test creates and removes its own randomly named schema. Point this variable only at a disposable test database where the role can create schemas.

```powershell
# PowerShell with the local Compose service running
$env:RELAY_TEST_DATABASE_URL = 'postgres://relay:local_only@127.0.0.1:55432/relay?sslmode=disable'
```

```sh
# Bash equivalent
export RELAY_TEST_DATABASE_URL='postgres://relay:local_only@127.0.0.1:55432/relay?sslmode=disable'
```

Then run in the same terminal:

```sh
gofmt -l cmd internal
go mod tidy -diff
go vet ./...
go test -count=1 -v ./...
```

Formatting and tidy checks should produce no diff. Look for `TestPostgresIntake`, `TestPostgresOverHTTP` and `TestPostgresRejectsEditedMigration` to pass. The [Linux CI workflow](.github/workflows/verify.yml) also runs the race detector. See [the next milestone](docs/ROADMAP.md) for the first worker and failure tests.
