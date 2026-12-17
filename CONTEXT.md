# Relay · machine-to-machine handoff

**Checkpoint** · M0 complete. **Next** · M1, a single worker recovering a lost CRM acknowledgement.
**Repository** · [chittranshsharma/Relay](https://github.com/chittranshsharma/Relay) · private · default branch `main`.

This file carries the current project state across computers. The design and tests are in the repo. Nothing from the earlier conversation or laptop is needed. If this snapshot ages, consult the latest commit, actual behavior and tests before changing code.

## Start on a new computer

1. Authenticate Git as an account with access to the private repo. Clone once from a parent directory.

   ```sh
   git clone https://github.com/chittranshsharma/Relay.git
   cd Relay
   git status --short --branch
   git log -3 --oneline
   ```

2. Open the **Relay folder** in Codex. Use the following as the first message:

   > Read AGENTS.md, CONTEXT.md and MASTER_PROMPT.md from this checkout. Execute the master prompt now. Verify the baseline and continue the first unfinished milestone. Keep my existing changes and report actual test results.

3. Install Go 1.26.x if needed. The [README](README.md) has PowerShell and Bash instructions for the demo, migrations, database tests and API. PostgreSQL 17 can run via Compose or a local installation. No CRM account, cloud credentials or previous machine state are required.

## Why this project

The motivating scenario is a form-to-CRM automation. Losing a webhook, receiving duplicate notifications and losing a reply after the CRM commits are different problems. The goal is to prove which effects happened, recover what can be recovered safely and surface unresolved cases for review. This is a portfolio project with possible future sandbox use. No customer adoption or production traffic is claimed.

## What you can rely on

| Path | Current role |
| --- | --- |
| [cmd/relay](cmd/relay) | `demo`, `migrate` and `serve`. The demo is an in-memory comparison. |
| [internal/api](internal/api) | Local HTTP intake, strict bounded JSON, status lookup, liveness and readiness. |
| [internal/postgres](internal/postgres) | pgx pool, embedded migration 001, checksum guard, transactional deduplication and real database tests. |
| [internal/relay](internal/relay) | Shared types, identifier validation and pure recovery policy with unit tests. |
| [examples/event.json](examples/event.json) | Synthetic request exercised by the loopback HTTP integration test. |
| [compose.yaml](compose.yaml) | Local PostgreSQL only. The Go service runs on the host. |
| [.github/workflows/verify.yml](.github/workflows/verify.yml) | Linux CI with PostgreSQL, formatting, module checks, vet, race tests and demo. |

`POST /v1/tenants/demo/events` with `{"event_id":"evt_501","lead_id":"lead_42"}` returns `202` on first intake into a fresh namespace. Repeat it to get `200` and the same action. An event ID bound to a different lead returns `409`. `GET /v1/tenants/demo/leads/lead_42` currently remains `ready`. This is expected.

**Unimplemented** · No worker, remote write, provider lookup, restart recovery, lease, automatic backfill, dashboard, authentication, public endpoint, NATS, Redis or AWS deployment. The CLI demo calls a pure policy. The ledger does not call that policy yet. The earlier exploratory Python exercise has no runtime role.

## Evidence at initial handoff

- Implementation commit `1db2a69` and CI commit `2a4b86d`. [Verify run 50051719700](https://github.com/chittranshsharma/Relay/actions/runs/50051719700) succeeded with Go race tests and PostgreSQL on Linux. These identify the implementation baseline, not the latest documentation commit.
- On Windows, Go 1.26.12 and an isolated PostgreSQL 17.12 instance passed module verification, vet, the demo and `go test -count=1 -v ./...` with the test URL set. The CLI migration ran twice. The HTTP test uses a real loopback server with the example JSON.
- In the 32-request same-event test, one request created an action and 31 reused it. Further checks cover a distinct event for the same lead, conflict rollback and an independent tenant. This is a correctness test, not a throughput measurement.
- `docker compose config --quiet` passed. Docker Desktop's engine was offline on the original laptop, so Compose startup itself was not exercised there. Linux CI uses a PostgreSQL service container. No portable toolchain or database data is committed.

## Next working session

Open [M1 in the roadmap](docs/ROADMAP.md) and [the delivery boundary](docs/ARCHITECTURE.md). First write the failing lost-reply test. Use a duplicate-permitting HTTP fake with its own committed records. Compare naive retry and verified recovery on independent copies of the same input. Keep the fake running while reconstructing the worker. The oracle should see two rows for the naive path and one for verified recovery. These counts are **M1 acceptance criteria** until the fault scenario actually runs.

Preserve the callers' IDs, response contract and synthetic demo. M0's default API port is 8080 and Compose publishes PostgreSQL on 55432. The app uses `RELAY_DATABASE_URL`. Integration tests use a separate, opt-in `RELAY_TEST_DATABASE_URL`. See [AGENTS.md](AGENTS.md) for the completion checks.

## How to refresh this file

Replace the checkpoint and next action after each milestone. Record the actual environment, verified commands and observations, any skipped checks, decisions and remaining failure modes. Keep credentials and local machine paths out of this file. Reference a stable implementation commit or CI run when available.
