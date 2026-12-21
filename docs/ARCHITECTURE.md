# How Relay decides whether a lead still needs work

## Browser audit

Both servers embed [the audit](../internal/api/site/audit.html). Its page policy blocks connections and form submissions. The browser reads files into memory and creates a local download from generated labels and record numbers. No customer values are interpolated into HTML or exported. Standalone audits run in memory without CRM writes, AI calls or a dependency on the delivery ledger. The optional browser workspace stores client preferences and explicitly saved aggregate counts.

[Matching](../internal/api/site/audit-core.mjs) indexes each identifier separately, storing a first record and a count per key to bound work on repeated values. IDs are case sensitive. Email ignores case, and phone matching removes formatting while retaining country digits. One matching key is sufficient when other comparable keys agree. Missing usable keys, conflicts, repeated CRM contact IDs and multiple candidates require review. Repeated source IDs flag every occurrence. Counts describe submissions, so several submissions can match the same person.

Each CRM row contributes a set of values for each mapped identifier. The same number in Phone and Mobile counts once. Shared numbers across rows still require review. CRM email and phone lists accept comma or semicolon separators. The HubSpot Associated Contact IDs header also enables list parsing for deals. Other IDs remain single strings. With form, ad or ad set ID headers, the matcher removes an `l:` prefix from numeric lead IDs. Phone values can carry a `p:` prefix.

Only unambiguous matches contribute to owner, opportunity and delay coverage. Opportunities require a mapped CRM contact ID. Time comparisons use explicit timestamp offsets or an operator-specified fixed offset for that file. Year-last dates require an explicit date order. The machine time zone is never used. Earlier contacts are counted separately. No flags only describes the checks that ran. A match cannot establish delivery of a specific submission, and an absent match cannot authorize a retry.

### Audit comparison

[Comparison](../internal/api/site/compare.mjs) keeps an in-memory snapshot of earlier source keys, matching inputs, row numbers, flags and check coverage. It discards the earlier file controls and parsed exports. Two maps join unique keys in linear time. Blank or repeated keys remain unpaired. Changed source IDs or matching inputs require review. Rows unique to one export are listed separately.

Recovery requires an earlier missing match and a later unambiguous match. Other findings are compared individually only where the check ran on both records. A changed delay threshold makes a delay finding incomparable. The comparison view and download use generated descriptions and row references. Neither contains join keys.

### Client reports

[Aggregation](../internal/api/site/agency.mjs) uses the full current audit and, when selected, comparison categories. It counts normalized identifiers across all submissions and excludes repeated keys from revenue eligibility. Only unmatched submissions with no repeated mapped keys qualify. An unavailable match check or a wholly excluded unmatched population produces an unavailable estimate. Money uses integer hundredths and the close rate uses basis points, with one half-up rounding step at the end.

[The report editor](../internal/api/site/agency-ui.mjs) renders only aggregate results, entered branding and assumptions. A local canvas renders the logo. Print CSS hides the editor and audit tables. The browser handles PDF creation. Reset and page exit clear the form and report state.

### Agency workspace

The [workspace](../internal/api/site/workspace.mjs) opens IndexedDB on workspace access. Version 1 of `relay-agency` uses a client ID as the key. A profile holds a name, agency name, color, optional resized logo pixels, revision and dated audit totals. Each mutation checks the stored revision in a read-write transaction. A stale tab must refresh its workspace before writing. Browser storage is shared by the origin and browser profile. Client selection organizes local work and provides no access control.

Explicit saves project the current audit onto a fixed list of counts and a delay threshold. The charts divide missing matches by comparable submissions, flagged records by all submissions, unassigned records by records with an owner check and slow records by timed submissions. Each saved date has equal spacing. Zero coverage leaves a gap, and the delay line breaks when its threshold changes. Deleting a profile removes its saved history and branding together.

### Encrypted backup format

[Backup code](../internal/api/site/backup.mjs) uses Web Crypto. Version 1 starts with a version byte, 16 random salt bytes and a 12-byte random IV. PBKDF2-SHA-256 with 600,000 iterations derives a 256-bit AES-GCM key from the UTF-8 passphrase. The version is authenticated as additional data. The ciphertext includes the authentication tag. Each export generates fresh parameters. Restore authenticates and validates the complete document before adding profiles with fresh IDs in one IndexedDB transaction. Existing records are preserved.

## Current boundary

```text
Synthetic source
    → POST /v1/tenants/{tenant}/events
    → Go validation
    → PostgreSQL transaction
        lead_actions  (tenant_id, lead_id)    one pending business action
        source_events (tenant_id, event_id)   one immutable event binding
    → commit → HTTP receipt

Snapshot → backfill → same intake transaction per event → snapshot_cursors
GET /v1/tenants/{tenant}/leads/{lead} → scoped lookup of lead_actions
recheck → provider lookup → review_checks + conditional action update

work or manual send / recover → delivery_attempts + lead_actions ↔ loopback fake CRM
Separate CLI demo → pure recovery policy → simulated counts
```

A lead ID stands in for a source record. No contact details are stored. There is one implicit source, operation (`lead.create.v1`) and destination per tenant. Before supporting more, expand identity with source, destination, operation and version where relevant. Never use the event ID alone to identify a remote business effect.

### Why there are two keys

Suppose tenant A submits `evt1 → lead7`. The first receipt creates both rows. The same submission returns both existing rows. A different notification `evt2 → lead7` records a new event without scheduling a second create. Reusing `evt1` for `lead9` conflicts. Tenant B can independently use the same IDs. This is database scoping. The optional [HTTP identity](../internal/api/identity.go) binds one bearer credential to a configured tenant. CLI tools remain trusted local processes. Shared use is outside this sandbox.

[Store.Accept](../internal/postgres/store.go) inserts the action and event in a single read-committed transaction. PostgreSQL unique constraints arbitrate concurrent submissions. A separate query checks the winning event binding. Any mismatch rolls back the transaction, including a speculative new action. The receipt is sent after commit. A lost client response can be resolved by resending the same event. Replaying input must never reset a completed or uncertain action.

The initial DDL is embedded from [001_intake.sql](../internal/postgres/001_intake.sql). The migrator takes a transaction-scoped advisory lock and stores a SHA-256 checksum. Treat applied files as immutable. Migration [002](../internal/postgres/002_delivery.sql) adds the attempt number and history. Migration [003](../internal/postgres/003_queue.sql) adds queue timing, a lease ID and a partial index. Migrations [004](../internal/postgres/004_snapshots.sql) and [005](../internal/postgres/005_review.sql) add snapshot progress and review history. The migrator checks all five files in order in one transaction.

## Reconciliation after missing input

The [file adapter](../internal/snapshot/file.go) reads a bounded immutable export into memory. It provides half-open page ranges over ordered rows. This assumes the export is complete and its IDs agree with the webhook source. The local digest detects changes, but cannot authenticate the publisher or detect omissions from the export.

[Backfill](../internal/relay/backfill.go) pins the byte digest and row count to a tenant and snapshot ID before processing. Position is the count of checkpointed source rows, including duplicates. A subsequent page also reads the previous row. The entire page must match the expected range length and tenant before any intake.

1. Accept each event through the existing transaction. Each success survives independently.
2. After every receipt succeeds, [advance](../internal/postgres/backfill.go) the cursor only if the identity, digest, total and old position still match. No transaction spans the source read.
3. On failure, replay from the stored position. A committed prefix remains visible to workers. A lost checkpoint acknowledgement is resolved by reading the cursor again. Overlapping readers may both write receipts, but only one advances from the same position. Event conflicts never reset a lead or advance past the conflicting page.

Completion means all rows reached intake. Delivery and review remain separate. The import never deletes absent leads or interprets a missing source row as CRM evidence.

## Delivery boundary

```text
ready ── claim and commit attempt before I/O ──→ uncertain
uncertain ── verified single effect ──────────→ done
uncertain ── settled and proven absent ───────→ ready (bounded retry)
uncertain ── ambiguous or duplicate effect ───→ review
```

Intake schedules work. Explicit CLI invocations advance it. [Decide](../internal/relay/relay.go) models post-failure evidence. `retry` is recorded as the attempt outcome and returns the action to `ready`.

| Evidence after an uncertain write | Decision |
| --- | --- |
| Previous attempt settled, authoritative lookup, exactly one match | Done |
| Same guarantees, zero matches | Retry within budget |
| Missing lookup, stale results, possible late commit, multiple matches or invalid evidence | Review |

A lease timeout proves nothing about a provider. A worker can lose its lease while an HTTP request is still in flight. A local fencing token protects ledger updates, but only a provider guarantee can prevent late external side effects. Never use an ordinary negative read as proof of absence. A stable provider idempotency key is useful only under documented scope, expiry and payload rules.

### Claim, send and reconcile

[Claim](../internal/postgres/delivery.go) updates a single ready tenant and lead, increments the attempt number and inserts a UUID token in one PostgreSQL statement. The statement commits before HTTP. A crash at this point leaves an uncertain attempt even if the request never left the host. A second send cannot claim it.

[Worker](../internal/relay/worker.go) accepts a successful create only with proof of one settled match. A lost response leaves the attempt pending. Recovery loads that attempt from PostgreSQL and only reads the provider. It records the evidence source, freshness, settlement, count and decision. Unavailable evidence has a null count. A first proven absence permits one new claim. A second absence goes to review.

Resolution updates an unresolved attempt by tenant, lead, number and token, then the corresponding uncertain action by tenant, lead and current number in the same transaction. Both updates must affect one row or both roll back. An old token or a late answer after resolution cannot replace the newer decision. The queue also checks ownership and the deadline after acquiring the action lock.

### Competing workers

[Take](../internal/postgres/queue.go) selects one due action per invocation within the supplied tenant using `FOR UPDATE SKIP LOCKED`. Ordering by availability, creation time and lead ID lets an unlocked older action precede new arrivals. Permanently locked work has no fairness guarantee. The caller chooses tenants. There is no cross-tenant scheduler.

- For `ready`, create a new attempt. For `uncertain`, retain the existing token and perform lookup only. Both paths install a fresh lease UUID before committing. No database lock spans HTTP.
- For leased work, `available_at` is the five-second lease deadline on the PostgreSQL clock. An expired owner cannot resolve, even before replacement. Every takeover changes the lease while preserving the provider token. An interrupted lookup may be repeated without increasing the write budget.
- A settled, current zero on attempt one clears the lease and schedules the second create one second later. For ready work, `available_at` gates both queue and manual sends. A second confirmed absence or inconclusive lookup ends in review.
- M1 manual sends remain immediately recoverable by manual lookup. Queue workers can pick up unresolved manual attempts after five seconds. Manual recovery cannot override a queue lease. Existing uncertain attempts upgraded from 002 are eligible for lookup immediately.
- Each CLI worker has a 15-second overall deadline, including database startup. Cancellation can leave a committed intent. The next invocation follows the same lease rules. A late external write remains possible even after local fencing.

[Crash tests](../internal/postgres/crash_test.go) kill a test subprocess at a barrier before the POST or while the fake holds back the committed reply. The parent advances only the test row's deadline. [Queue tests](../internal/postgres/queue_test.go) exercise contention, cancellation, loss of database access and delayed responses. The fake stays outside the worker process.

### Local provider contract

The [adapter](../internal/crm/client.go) sends POST for create or GET for lookup to `/create/{tenant}/{lead}/{token}` on loopback. Requests have a two-second deadline, reject redirects and accept at most 512 response bytes. A valid HTTP 200 body contains four space-separated fields in order.

1. Exact request path, binding the answer to this attempt.
2. `current` for an authoritative count across this tenant and lead, or `lagging`.
3. `settled` when no earlier request for this action can still land, or `pending`.
4. Nonnegative decimal match count.

The [fake](../internal/fakecrm/server.go) permits duplicate creates. The token correlates evidence and provides no remote deduplication. Under this protocol, a new attempt can follow only a settled absence. Unknown tokens and deferred writes are pending. The fake can also explicitly terminate a request without writing. Only that settled negative establishes absence. This requires a truthful provider, all senders following the same ledger protocol and stable provider history across worker restarts. The test oracle can inspect records and release delayed commits independently of the HTTP interface.

## Operator review

A [recheck](../internal/relay/review.go) reads the current reviewed attempt, releases the database connection and uses the worker's lookup policy. The operator supplies a label and cannot supply the result. A fresh verified match permits `done`. A settled zero on attempt one permits a delayed retry. Every other result retains `review`.

[RecordReview](../internal/postgres/review.go) checks tenant, lead, attempt number, token and review state, then writes the action and audit entry in one statement. A rejected audit insert rolls back the state change. The original attempt retains its review outcome. The timeline combines immutable event bindings, attempts, decisions and rechecks. It records committed decisions, not failed commands or authenticated human identities.

### Later work

- PostgreSQL is the only current durable service. A broker would introduce a second durability boundary. Add one only after measuring a bottleneck and defining transactional publication and consumer replay semantics.

## Operational measurements

[Stats](../internal/postgres/metrics.go) reads one tenant in one PostgreSQL statement. Each relation is aggregated separately so additional events or rechecks cannot multiply the number of actions. Queue eligibility uses the database statement timestamp. An unavailable decision remains in the historical count after a later successful review. The CLI returns only ledger facts. No migration, background collector or HTTP metrics endpoint is required.

The integration tests use a separate simulator to count committed CRM rows. The worker only sees provider responses and its own ledger. Controlled arrival tests measure time to first claim. A test-only PostgreSQL trigger records the prior lease deadline and takeover timestamp so intentional waits are excluded from overdue lag.

With a disposable test database configured, run the seeded comparison or the longer placement study from the project root.

```sh
go test -count=1 -v -run TestSeededComparison ./internal/postgres -args '-relay.seed=42'
go test -count=1 -v -timeout 65m -run '^TestVariableLatency$' ./internal/postgres -args '-relay.seed=42' '-relay.stability'
```

## Browser demo

The `site` command serves the embedded page and local assets on loopback without opening a database. The intake server mounts the same page. Its three synthetic scenarios call the same Go decision function as the worker. Changing scenarios selects a precomputed result in the browser. The page has no access to tenant records, credentials or delivery controls.

## Delivery inbox

The intake server serves a read-only inbox at `/dashboard`. The HTML and assets are public on loopback. Both data routes enforce the same optional tenant credential as intake. The browser holds the token in memory and sends it in the Authorization header. Without authentication, any local client can select any tenant. Use synthetic data only.

The [inbox query](../internal/postgres/inbox.go) reads a tenant’s actions in one statement. Search is a literal case-insensitive lead ID substring. Counts reflect the search before filtering by state. Pages sort by creation time descending and break ties by lead ID. A refresh or a page change takes a new snapshot, so concurrent arrivals can shift offsets. The timeline reuses the CLI query and excludes provider tokens. The browser cannot trigger a send or recheck.
