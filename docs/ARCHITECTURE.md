# How Relay decides whether a lead still needs work

## Current boundary

```text
Synthetic source
    → POST /v1/tenants/{tenant}/events
    → Go validation
    → PostgreSQL transaction
        lead_actions  (tenant_id, lead_id)    one pending business action
        source_events (tenant_id, event_id)   one immutable event binding
    → commit → HTTP receipt

GET /v1/tenants/{tenant}/leads/{lead} → scoped lookup of lead_actions

Separate CLI demo → pure recovery policy → simulated counts
```

A lead ID stands in for a source record. No contact details are stored. There is one implicit source, operation (`lead.create.v1`) and destination per tenant. Before supporting more, expand identity with source, destination, operation and version where relevant. Never use the event ID alone to identify a remote business effect.

### Why there are two keys

Suppose tenant A submits `evt1 → lead7`. The first receipt creates both rows. The same submission returns both existing rows. A different notification `evt2 → lead7` records a new event without scheduling a second create. Reusing `evt1` for `lead9` conflicts. Tenant B can independently use the same IDs. This is database scoping. A trusted identity layer is still needed before any untrusted client can use it.

[Store.Accept](../internal/postgres/store.go) inserts the action and event in a single read-committed transaction. PostgreSQL unique constraints arbitrate concurrent submissions. A separate query checks the winning event binding. Any mismatch rolls back the transaction, including a speculative new action. The receipt is sent after commit. A lost client response can be resolved by resending the same event. Replaying input must never reset a completed or uncertain action.

The initial DDL is embedded from [001_intake.sql](../internal/postgres/001_intake.sql). The migrator takes a transaction-scoped advisory lock and stores a SHA-256 checksum. Treat applied files as immutable. M0 only knows version 1. Add ordered migration handling and a new file before changing the schema.

## Planned delivery boundary

```text
ready ── claim and commit attempt before I/O ──→ uncertain
uncertain ── verified single effect ──────────→ done
uncertain ── settled and proven absent ───────→ ready (bounded retry)
uncertain ── ambiguous or duplicate effect ───→ review
```

Only `ready` is written by the current service. The other states are reserved. [Decide](../internal/relay/relay.go) models post-failure evidence. `retry` is a policy output, never a stored state.

| Evidence after an uncertain write | Decision |
| --- | --- |
| Previous attempt settled, authoritative lookup, exactly one match | Done |
| Same guarantees, zero matches | Retry within budget |
| Missing lookup, stale results, possible late commit, multiple matches or invalid evidence | Review |

A lease timeout proves nothing about a provider. A worker can lose its lease while an HTTP request is still in flight. A local fencing token protects ledger updates, but only a provider guarantee can prevent late external side effects. Never use an ordinary negative read as proof of absence. A stable provider idempotency key is useful only under documented scope, expiry and payload rules.

### Next design constraints

- Claim and persist the attempt atomically. Release database locks before network I/O. Use conditional completion keyed by tenant, action and attempt token.
- Handle abandoned uncertain attempts through reconciliation. An expired claim cannot simply go back to the send queue.
- Keep the fake CRM's committed effects independent of Relay's transaction. Expose a restricted lookup to the worker and a separate test oracle for assertions. The fake must allow duplicates for the negative control.
- A lead never delivered to intake is a different failure. A later milestone compares authoritative source snapshots with the ledger.
- PostgreSQL is the only current durable service. A broker would introduce a second durability boundary. Add one only after measuring a bottleneck and defining transactional publication and consumer replay semantics.

## Evidence standard

Compare blind retry and Relay on the same fault trace. Publish expected actions, remote effects, duplicates, missing leads, false completions, review count, time to convergence and test conditions. Keep simulation, local integration, sandbox and externally observed results separate. No cross-system exactly-once guarantee is implied.
