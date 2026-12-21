# Relay

**Find the leads your CRM missed.** Compare form submissions with CRM exports, investigate gaps and share a client-ready report. The audit runs in your browser.

[**Launch the public beta**](https://relay-lead-audit.vercel.app/audit) · [Sample report](https://relay-lead-audit.vercel.app/audit#sample) · [Compare audits](https://relay-lead-audit.vercel.app/audit#compare) · [Agency workspace](https://relay-lead-audit.vercel.app/audit#workspace)

![Relay landing page](docs/preview.png)

## Try it in two minutes

1. Open [the audit](https://relay-lead-audit.vercel.app/audit) and expand **First audit? Practice with example CSVs**. Download Submissions, Contacts and Opportunities.
2. Choose those files in order. Keep the suggested mappings and run the audit. Four of six synthetic submissions need review. One has no match, one matches multiple contacts, one arrived late and one lacks both an owner and an opportunity.
3. Choose **Keep this audit & continue**. Reuse Submissions and Opportunities with **Later contacts**. Look for one recovered lead, one new leak and three recurring issues. Pick **Create PDF report** to brief a client.

## What ships

| Browser beta | Local engineering sandbox |
| --- | --- |
| CSV and TSV matching, coverage checks, comparisons | Go and PostgreSQL delivery ledger |
| Client profiles, trend charts, encrypted backups | Crash recovery, webhook backfill, tenant-scoped inbox |
| Branded PDF reports and optional revenue scenarios | Fault injection against a simulated CRM |

[Architecture](docs/ARCHITECTURE.md) · [Export checklist](#export-checklist) · [Run locally](#run-a-free-lead-leak-audit) · [Verification](#verification)

## Privacy and backups

Vercel serves static files and receives normal page requests. Relay processes CSVs, logos, comparisons and reports locally. No analytics, CRM credentials or AI service are required. A missing match only describes the supplied files. Verify the live CRM before creating records.

In **Agency workspace**, expand **Back up or restore this workspace**. Use a strong unique passphrase of at least 12 characters. The encrypted download contains saved profiles, logos and dated totals. Keep the passphrase separately. There is no password reset. To move between browsers or from localhost to the beta, select the backup on the destination and restore it with the same passphrase. Existing names receive numbered copies. Files are limited to 32 MiB.

Encryption protects downloaded backups. Local IndexedDB records remain readable by anyone using the same browser profile. Clearing site data deletes them. Protect exported CSV and PDF files separately.

## Run a free lead leak audit

With Git and Go 1.26 installed, run the following in a terminal.

```sh
git clone https://github.com/chittranshsharma/Relay.git
cd Relay
go run ./cmd/relay site
```

Open [the audit](http://127.0.0.1:8080/audit) or [try six sample leads](http://127.0.0.1:8080/audit#sample). Both work without a database, third-party scripts, AI services or a frontend build. Set `RELAY_HTTP_PORT` to change the loopback port.

1. Choose lead and CRM exports from the same business. Use CSV, semicolon-separated or tab-separated files with headers. Each file supports 5 MB, 20,000 data rows, 200 columns and 500,000 cells. Use UTF-8 or BOM-marked UTF-16.
2. Confirm the suggested columns. Share at least one identifier across the two files. Keep source lead IDs distinct from CRM contact IDs. To check opportunities, add a third export linked by contact ID.
3. Review flags by record number. The CSV download includes every result, independent of filters. Verify missing records in the live system before acting. A limited export can hide existing contacts. Creation delay measures the time from submission to contact creation, never sales response time.

![Sample lead audit with coverage, filters and next steps](docs/audit.png)

The browser holds selected files in memory. Start over to clear the audit. Downloads remain on your device. See [matching rules and limits](docs/ARCHITECTURE.md#browser-audit).

The [landing page](http://127.0.0.1:8080/#demo) also compares a blind retry with the worker’s recovery policy using synthetic CRM responses. Stop the site before starting the API on the same port.

For a terminal-only comparison, run `go run ./cmd/relay demo`.

### Agency workspace

Open the [workspace](http://127.0.0.1:8080/audit#workspace) or choose **Agency workspace** from the audit page. Create a client, set the agency name and report color, then start an audit. From the PDF editor you can save a resized logo and branding for the selected client.

History is optional. Choose an audit date and save totals explicitly. Relay asks before replacing the same date. For comparisons, only the later audit is saved. Switch between unmatched, review, unassigned and slow creation rates. The chart shows up to 12 recent dates. The list includes every saved date and the counts behind each rate.

![Local workspace showing six synthetic audits](docs/workspace.png)

Profiles, branding and dated totals stay in IndexedDB for the current browser profile and origin. Use the same hostname and port to return. Anyone with access to that browser profile can view them. Clearing site data or ending a private session can remove saved records. Delete individual dates, clear a client’s history or delete the client from the workspace. Source files, identifiers, comparison keys and revenue inputs stay out of storage. Keep the original exports for record-level comparisons.

### Compare two audits

[Try the sample comparison](http://127.0.0.1:8080/audit#compare) or run the earlier audit and choose **Keep this audit & continue**. Select the same business and export scope for the later audit. Use a unique source lead ID where possible. Email and phone can be shared or reused. Both runs need the original exports because the downloaded CSV omits identifiers. The earlier audit lasts only for this tab until reset, navigation or reload.

| Finding | Meaning |
| --- | --- |
| Recovered | A previously unmatched lead now has one consistent CRM match. Verify the contact in the live CRM. |
| New leaks | A comparable check that passed before now flags a problem. |
| Recurring | The same problem appears in both audits. |
| Issues fixed | A previous issue cleared on a confirmed match. |
| Check manually | An identifier is ambiguous or changed, or a finding lacks a comparable check. |

Counts are per record and can overlap. Use the dropdown for first-seen, earlier-only and still-clear records. The CSV includes all rows and both sets of findings, even when filtered.

![Sample comparison of six leads](docs/comparison.png)

### Prepare a client PDF

From either report choose **Create PDF report**. Add an agency name, optional PNG or JPEG logo (up to 2 MB), color, client and reporting period. Review the executive summary, check coverage and recommended actions. Choose **Print / Save PDF**, select a local PDF destination, use A4 portrait and turn off browser headers and footers. The PDF covers all rows regardless of the current filter.

For an optional estimate enter the currency, average deal value and historical close rate for comparable leads. For example, 10 eligible unmatched submissions × 12.5% × USD 2,000 gives an estimated USD 2,500 at risk. Relay excludes unmatched submissions sharing a mapped lead ID, email or phone with any other submission. Comparisons use only the later audit. The estimate depends on export completeness and your assumptions. It cannot establish actual lost sales.

The print view contains your branding, supplied figures and aggregate results. Audit records and source filenames stay out of the PDF. Keep downloaded reports private.

### Export checklist

These English column layouts are covered by synthetic tests. Account permissions, custom fields and translated headers can change the export. Check the dropdowns before running. Use the original text file so a spreadsheet cannot round long IDs.

| Export | Columns to include | Opportunity link |
| --- | --- | --- |
| Meta instant forms | `id`, `created_time`, `form_id`, `email`, `phone_number` | Use this as the submissions file |
| [HubSpot](https://knowledge.hubspot.com/import-and-export/export-records) contacts | Record ID, Email, Additional Emails, Phone Number, Mobile Phone Number, Contact owner, Create Date | Export deals with Associated Contact IDs, including all associations |
| [Salesforce](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-contact.html) Contact | Id, Email, Phone, MobilePhone, OwnerId, CreatedDate | Export [OpportunityContactRole](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitycontactrole.html) with ContactId |
| [Zoho CRM](https://help.zoho.com/portal/en/kb/crm/sales-force-automation/contacts/articles/standard-fields-contacts) contacts | Record Id, Email, Secondary Email, Phone, Mobile, Contact Owner, Created Time | Use a contact lookup ID such as `Contact Name.id` |
| [Pipedrive](https://support.pipedrive.com/en/article/updating-pipedrive-data-with-a-spreadsheet) people | Person - ID, Person - Email (Work), Person - Phone (Mobile), Person - Owner, Person - Add time | Include Person - ID in the deals file |

A deal name or deal ID cannot substitute for a contact ID. Use the same ID representation in both exports, including Salesforce ID length. Only map the CRM source lead ID if it came from the same form system. Include country codes consistently. For dates without a time zone, enter the export’s UTC offset and select day or month first as appropriate. If the offset changes within the file, use explicit offsets per row instead. Rows without usable times are excluded from delay checks.

## Publish the static beta

From a second terminal with the standalone site running and the same port setting, run `python scripts/export_site.py` from the repository root. It creates a fresh `dist/relay` directory with an explicit asset list and Vercel headers. Deploy only that directory. The exporter refuses an existing output directory. The production deployment is a static snapshot and Git pushes alone do not update it.

## Roadmap

- **Available locally** — browser lead audit, client workspaces, local trend charts, audit comparisons, branded PDF reports, revenue scenarios, downloadable findings, interactive demo, durable intake, duplicate detection, crash recovery, missing-webhook backfill, CLI review, tenant statistics and a browser delivery inbox. The destination is a loopback CRM simulator.
- **Next** — validate additional account-specific layouts with consented, anonymized samples.
- **Then** — authenticated operator review, audited rechecks and a continuously running worker.
- **Later** — validate a real CRM’s lookup guarantees in a sandbox before allowing external writes.

Read the [architecture guide](docs/ARCHITECTURE.md) for the limits of recovery and the tenant model.

## Run the intake API

Use Docker with Compose v2 for PostgreSQL 17, or supply an existing **disposable local** database via `RELAY_DATABASE_URL`. The server reads process environment variables directly. There is no dotenv loader.

```sh
docker compose up -d --wait db
go run ./cmd/relay migrate
go run ./cmd/relay serve
```

Open [the delivery inbox](http://127.0.0.1:8080/dashboard). It starts in the `demo` tenant. A fresh database will be empty. If port 8080 is busy, set `RELAY_HTTP_PORT` before starting `serve` and use that port throughout the examples. The standalone `site` command serves the landing page and browser audit without the inbox.

![Delivery inbox showing synthetic leads in all four states](docs/inbox.png)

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

Click **Refresh** in the inbox after sending the events. Filter by **Queued**, search for `lead_42`, then open the row to see the original event. Follow the [lost acknowledgement walkthrough](#reproduce-a-lost-acknowledgement) to see write attempts and recovery decisions. The inbox is read-only. Select the workspace at the top to change tenant or enter a configured bearer token. Reloading clears the token.

In a fresh database expect `202` and then `200`. The second receipt is:

```json
{"tenant_id":"demo","lead_id":"lead_42","state":"ready","new_action":false,"new_event":false}
```

The database persists between runs. If this example already exists, both responses will be `200`. Change the tenant in the URL to try a fresh namespace. Stop the API with Ctrl+C. Use `docker compose stop db` to stop the database and keep its volume.

## Reproduce a lost acknowledgement

For a repeatable comparison, set `RELAY_TEST_DATABASE_URL` as described under [Verification](#verification). Run this from the repository root. Check for PASS on both subtests because a missing URL causes skips.

```sh
go test -count=1 -v -run TestLostReply ./internal/postgres
```

Each subtest starts with its own schema and loopback servers. Two copies of the event create one action. The CRM commits the first write and drops the reply. A blind second POST outside the ledger produces **two CRM rows** and leaves the action uncertain. Reconstructing the worker and running recovery twice produces **one CRM row**, one ledger attempt and a `done` action. The test reads the fake's independent row count.

To try separate worker processes, follow the intake example above with a fresh tenant and a migrated database. Keep PostgreSQL running. Start the fake in another terminal and leave it running throughout recovery.

```sh
go run ./cmd/relay fake-crm
```

The fake listens on `127.0.0.1:18081`, drops only the first create reply per process and loses its records on exit. Use the same application database as intake. Substitute your tenant for `demo` if needed.

```sh
go run ./cmd/relay send demo lead_42
go run ./cmd/relay recover demo lead_42
go run ./cmd/relay recover demo lead_42
```

Expect `uncertain`, `done`, `done`. Each command prints the stored state. In this manual workflow, `send` issues a POST only from `ready`. Recovery uses a lookup. A settled, authoritative zero can enable one more manual send. Missing proof or an exhausted retry budget leads to `review`. Stop the fake with Ctrl+C. Use a fresh tenant and restart the fake for another run.

## Run competing workers

Run `go run ./cmd/relay migrate` to apply migration 003. Use the intake example with tenant `queue_demo` and a fresh fake CRM. Keep the same fake running. Run the following command in one or more terminals sharing the application database.

```sh
go run ./cmd/relay work queue_demo
```

Each invocation processes at most one due action for that tenant. The first create loses its reply and prints `lead_42 uncertain`. With no other work, another invocation within five seconds prints `idle`. Run it again after five seconds for `lead_42 done`. Further invocations print `idle`. A worker can skip a row another worker has locked. Idle only means no work was claimable at that instant.

Use `work` for subsequent passes on queue-owned attempts. Manual `recover` leaves those attempts alone. After a proven absence the queue delays the only permitted retry by one second. A `review` action requires investigation and stays out of the queue. No background process schedules invocations.

With `RELAY_TEST_DATABASE_URL` configured, run the crash and contention scenarios independently of the CLI servers.

```sh
go test -count=1 -v -run 'TestWorkerCrash|TestLeaseFence|TestLateWorkerReply|TestQueue' ./internal/postgres
```

| Worker killed at | CRM POSTs | Committed rows | After recovery |
| --- | ---: | ---: | --- |
| Claim committed, before send | 0 | 0 | `review` |
| CRM committed, before reply | 1 | 1 | `done` |

The parent test knows where it killed the child. The replacement worker only has the ledger and provider lookup. An unknown token cannot prove that no request is still in flight.

## Backfill a missing webhook

With PostgreSQL running, submit only the [sample event](examples/event.json) through intake for tenant `demo`. Leave the fake CRM stopped for this example. The [snapshot](examples/snapshot.csv) contains that event, two missing events and a duplicate. Run these commands against the same database.

```sh
go run ./cmd/relay migrate
go run ./cmd/relay backfill demo examples/snapshot.csv
go run ./cmd/relay backfill demo examples/snapshot.csv
go run ./cmd/relay backfill demo examples/snapshot.csv
```

| Pass | Cursor | Records scanned | New actions | Complete |
| --- | ---: | ---: | ---: | --- |
| First | 2 | 2 | 1 | No |
| Second | 4 | 3 | 1 | Yes |
| Replay | 4 | 0 | 0 | Yes |

Each invocation processes up to two new positions and overlaps one prior record. Repeat until `complete=true`. New actions enter `ready`. Backfill sends no CRM requests. Counts reflect this invocation, so a restarted page can report zero new actions after a crash.

Use a synthetic file up to 1 MiB. Line one contains `tenant_id,snapshot_id`. Each subsequent line contains `event_id,lead_id` using the original webhook IDs. Only unquoted identifiers are supported. Keep the file byte-identical for a given tenant and snapshot ID. Give a corrected export a new snapshot ID. Binding conflicts stop checkpoint advancement and require investigation. A concurrent cursor change can be retried with the same file.

## Inspect and recheck a review

After the example above, with the fake still stopped, simulate an unavailable provider.

```sh
go run ./cmd/relay send demo lead_43
go run ./cmd/relay recover demo lead_43
go run ./cmd/relay recheck demo lead_43 operator_1
go run ./cmd/relay timeline demo lead_43
```

Expect `uncertain`, `review`, `review`, then a JSON timeline with intake, attempt, original decision and operator recheck. The operator ID is a local label. A recheck only reads provider evidence and records its decision. One verified match closes the case. A settled authoritative zero can schedule one retry within budget. Inconclusive cases remain in review. An unknown token stays inconclusive even if a new fake starts.

Run the restart and late-commit scenarios with `RELAY_TEST_DATABASE_URL` set.

```sh
go test -count=1 -v -run 'Backfill|Snapshot|Recheck|Review' ./internal/postgres
```

## Inspect tenant operations

After migration, query the application database from a trusted local terminal. Neither command sends CRM requests.

```sh
go run ./cmd/relay stats demo
go run ./cmd/relay timeline demo lead_43
```

`stats` prints one JSON snapshot for the requested tenant. Use an existing lead ID for `timeline`.

| Fields | Meaning |
| --- | --- |
| `events`, `actions` | Unique event bindings and intended creates |
| `ready`, `uncertain`, `done`, `review` | Current action counts |
| `due_send`, `due_lookup` | Ready or uncertain actions whose queue deadline has passed. A row may still be locked |
| `attempts`, `second_attempts` | Durable send intents and the subset on attempt two |
| `lookup_done` | Confirmations from recovery or operator lookup |
| `unavailable_decisions`, `rechecks` | Historical unavailable evidence decisions and total operator rechecks |
| `open_snapshots`, `remaining_snapshot_rows` | Incomplete exports and positions remaining, including possible duplicates |

The ledger cannot count independent CRM effects. Only the synthetic comparison has access to the provider’s committed rows.

## HTTP contract

| Request | Meaning |
| --- | --- |
| `GET /audit` | Local file comparison and sample report, also available with `site` |
| `GET /` | Public explanation and synthetic demo, also available with `site` |
| `GET /dashboard` | Delivery inbox on the intake server |
| `GET /v1/tenants/{tenant}/deliveries` | Search by lead ID substring with `q`, filter by `state` and use `page` starting at 1. Returns 25 actions per page and counts across matching states. |
| `GET /v1/tenants/{tenant}/leads/{lead}/timeline` | Events, attempts, decisions and rechecks in time order |
| `GET /healthz` | Process liveness |
| `GET /readyz` | Database and intake tables reachable, otherwise `503` |
| `POST /v1/tenants/{tenant}/events` | Accept one JSON object containing exactly `event_id` and `lead_id` |
| `GET /v1/tenants/{tenant}/leads/{lead}` | Read the action state, or `404` if missing |

IDs use 1–64 ASCII letters, digits, hyphens or underscores. Use `application/json`. Bodies are limited to 4 KiB. Malformed or duplicate keys return `400`, oversized input can return `413` and other media types return `415`.

- `202` creates a new pending action. The receipt says nothing about external delivery.
- `200` returns an existing action. A distinct event for that lead has `new_event=true`.
- `409` rejects an event ID already bound to a different lead in this tenant. No partial action survives.
- `503` means persistence could not be confirmed. Replay the **same IDs** to resolve the outcome.

**Local sandbox only.** HTTP listens on `127.0.0.1:8080`. Compose publishes PostgreSQL on `127.0.0.1:55432` with throwaway credentials. The default application URL matches the example below. By default anyone with local access can choose a tenant. Use synthetic identifiers and keep all ports private.

To restrict HTTP intake, status, inbox data and timelines to one tenant, configure both `RELAY_HTTP_TENANT` and `RELAY_HTTP_TOKEN` before starting `serve`. Use a random 32–64 character token from the same alphabet as IDs. Supply it as a Bearer credential in the Authorization header. Missing or incorrect credentials return `401`. A valid credential for another tenant returns `403`. Partial or invalid configuration prevents startup. Health probes remain open. This option does not authenticate local CLI operators or verify webhook signatures. Keep the sandbox private.

## Verification

Run `node --test tests/audit.test.mjs` with Node 22+ for parsing, matching and export checks. The optional end-to-end test uses Python Playwright. With the site running, install Playwright and its Chromium, Firefox and WebKit browsers in a test environment, then run `python tests/audit_browser.py` and `python tests/workspace_browser.py` with the same port setting. These tests cover layout, file handling, network isolation, downloads, profile separation, history, branding, deletion and stale tabs.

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

Formatting and tidy checks should produce no diff. Look for `TestPostgresIntake`, `TestPostgresOverHTTP` and `TestPostgresRejectsEditedMigration` to pass. The [Linux CI workflow](.github/workflows/verify.yml) also runs the race detector. Run `go test -race -count=1 ./...` locally where supported.
