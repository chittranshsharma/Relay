# Delivery plan

Each milestone ends in a runnable demonstration, a regression test and an update to [CONTEXT.md](../CONTEXT.md). The sequence is a working plan. Revisit it when evidence changes.

## M0 · Durable intake — implemented

- [x] Go CLI, loopback HTTP API, PostgreSQL schema and repeatable migration.
- [x] Distinct event and action keys, scoped reads and conflict rollback.
- [x] Unit tests, concurrent PostgreSQL integration tests, real HTTP round trip and CI configuration.
- [x] In-memory recovery decision demo. No external delivery in this milestone.

## M1 · One worker and a lost acknowledgement — next

**Question** — After the CRM commits a lead and the response disappears, can Relay restart without writing it twice?

1. Add an integration test reproducing the lost acknowledgement. Use a loopback fake CRM with independent committed state and duplicate-permitting writes. Test both blind retry and Relay.
2. Add a second migration and ordered checksum checks. Store per-attempt identity and outcome. Keep the original event binding and action key. Prove upgrade from M0, repeatability and conflict safety.
3. Add a bounded single-worker command and a recovery pass. Commit `uncertain` and a unique attempt token before sending. Write the outcome conditionally against that token. Never hold a transaction during HTTP. Implement explicit request deadlines.
4. Reconstruct the worker with no process memory after the fake commits and drops the reply. Only use evidence available from the fake provider's documented lookup. Preserve uncertainty or escalate to review if proof is missing.
5. Document a reproducible local fault demo and the expected ledger and CRM counts. Keep `demo` usable without services. Preserve the existing API.

**Acceptance tests** — A successful write reaches `done`. A lost reply after commit yields one CRM row after restart, whereas naive retry yields two. Confirmed non-delivery permits one bounded retry. A lagging lookup, unavailable lookup, late write or multiple matches produces review without a blind resend. Replay after `done` never reopens the action. Repeated recovery converges. Test both tenants using identical lead IDs.

## M2 · Competing workers and crash recovery — planned

Use short transactions with skip-locked claims, expiring leases, attempt fencing and bounded retry schedules. Kill a disposable test worker at the pre-send and post-commit boundaries. Prove stale workers cannot overwrite new outcomes. Test database and network interruptions, queue saturation, fair progress and shutdown. Report unresolved ambiguity explicitly.

## M3 · Missing input and operator review — planned

Reconcile a paginated source snapshot against intake with durable cursors, overlap and idempotent backfill. Demonstrate a missing webhook, duplicated pages and a crash between pages. Expose an operator timeline and audited review resolution. Add tenant identity and authorization before any shared use.

## M4 · Evidence and pilot — planned

Compare baseline and Relay against the same seeded fault trace. Add metrics, traces and a compact operational view. Publish commands, hardware, worker count, duration, error rates, recovery time and limitations. Try a permitted sandbox in read-only shadow mode first. Require explicit approval for a real integration or deployment.

## Deferred decisions

Consider NATS JetStream for measured fan-out needs, Redis for independently justified rate limits, and cloud infrastructure for an actual deployment. Avoid adding services just to list technologies. Keep the SQL ledger authoritative until a documented design replaces it.
