import test from "node:test";
import assert from "node:assert/strict";
import {
  timestamp,
  parse,
  guess,
  audit,
  report,
} from "../internal/api/site/audit-core.mjs";

function file(kind, text) {
  const data = parse(text);
  return { ...data, map: guess(kind, data.headers) };
}
function run(a, b, c, minutes = 15) {
  return audit(
    {
      source: file("source", a),
      crm: file("crm", b),
      deals: c && file("deals", c),
    },
    minutes,
  );
}
test("BOM, TSV, CRLF, quoted newlines, empty cells and escaped quotes", () => {
  assert.deepEqual(
    parse(
      '\uFEFFemail\t"last, first"\r\na@b.co\t"line\n""two"""\r\n\r\nb@b.co\t',
    ),
    {
      headers: ["email", "last, first"],
      rows: [
        ["a@b.co", 'line\n"two"'],
        ["b@b.co", ""],
      ],
    },
  );
  assert.deepEqual(parse('a;b\nx;"a;b"').rows, [["x", "a;b"]]);
  assert.deepEqual(parse('email\r\n""\r\n').rows, [[""]]);
});
test("reject malformed and excessive input", () => {
  for (const x of [
    "",
    "a\n",
    "a,A\n1,1",
    "a,\n1,1",
    'a\n"open',
    'a\n"a"b',
    "a,b\n1",
    "a\n\0",
    "a\n" + "x".repeat(32769),
    "a\n" + "x\n".repeat(20001),
  ])
    assert.throws(() => parse(x));
});
test("CRM record ID never autolinks to source ID, ambiguous aliases skipped", () => {
  assert.equal(guess("crm", ["id"]).lead, -1);
  assert.equal(guess("source", ["Email", "email address"]).email, -1);
  assert.throws(() => run("id\n1", "id\n1"), /same identifier/);
  assert.throws(() => run("email\na@b.co", "email\nunknown"), /usable CRM/);
});
test("shared phones, mismatches and split keys block downstream checks", () => {
  const source = "email,phone\na@b.co,12125550100";
  for (const [rows, flag] of [
    ["a@b.co,\n,12125550100", "conflict"],
    ["a@b.co,12125550101", "conflict"],
    ["a@b.co,12125550100\nb@b.co,12125550100", "multiple"],
  ]) {
    const { results, coverage } = run(
      source,
      "email,phone,owner\n" +
        rows
          .split("\n")
          .map((r) => r + ",")
          .join("\n"),
    );
    assert.ok(results[0].flags.includes(flag));
    assert.equal(coverage.owner, 0);
    assert.equal(results[0].matched, "");
  }
});
test("country code retained, placeholders never match, duplicate submissions preserved", () => {
  const { results } = run(
    "id,phone_number\n001,p:+1(212)555-0100\n001,2125550100\n000,-",
    "phone\n12125550100",
  );
  assert.deepEqual(
    results.map((r) => r.flags),
    [["repeat"], ["missing", "repeat"], ["unknown"]],
  );
});
test("lead identifiers preserve leading zeros and case", () => {
  assert.deepEqual(
    run("id\n001\n1\nAb", "facebook_lead_id\n001\nab").results.map(
      (r) => r.flags,
    ),
    [["clear"], ["missing"], ["missing"]],
  );
});
test("measures creation delay strictly above threshold, ignores timezone-less, invalid and preexisting dates", () => {
  const dates = [
    "2026-04-01T10:15Z",
    "2026-04-01T10:15:01Z",
    "2026-04-01T11:00",
    "2026-02-30T11:00Z",
    "2026-04-01T09:00Z",
  ];
  const { results, coverage } = run(
    "id,created_time\n" +
      dates.map((_, i) => i + ",2026-04-01T12:00:00+0200").join("\n"),
    "lead_id,Create Date\n" + dates.map((d, i) => i + "," + d).join("\n"),
  );
  assert.deepEqual(
    results.map((r) => r.flags),
    [["clear"], ["delay"], ["clear"], ["clear"], ["clear"]],
  );
  assert.equal(coverage.timed, 2);
  assert.equal(coverage.existing, 1);
  assert.throws(() => run("id\n1", "lead_id\n1", null, 0), /delay/);
});
test("owner and opportunity checks require coverage", () => {
  const src = "email\nA@b.co\nb@b.co\nc@b.co";
  const crm =
    "email,Record ID,Contact owner\na@b.co,1,Lee\nb@b.co,2,Unassigned\nc@b.co,,Kim";
  const { results, coverage } = run(src, crm, "Contact ID\n1");
  assert.deepEqual(
    results.map((r) => r.flags),
    [["clear"], ["owner", "deal"], ["clear"]],
  );
  assert.equal(coverage.deals, 2);
  assert.throws(() => run(src, crm, "id\n1"), /contact ID/);
  assert.throws(() => run(src, crm, "contact_id\n-"), /usable opportunity/);
});
test("CSV contains only generated evidence, never customer fields or formulas", () => {
  const { results } = run(
    "email,id\n=private@b.co,=DANGER",
    "email,owner\n=private@b.co,SECRET",
  );
  const csv = report(results);
  assert.doesNotMatch(csv, /private|SECRET|DANGER|=/);
  assert.equal(parse(csv).rows[0][1], "2");
});
test("20k identical matches yield bounded evidence per record", () => {
  const data = "email\n" + "same@example.org\n".repeat(20000);
  const { results } = run(data, data);
  assert.equal(results.length, 20000);
  assert.ok(
    results.every(
      (r) => r.flags.includes("multiple") && r.evidence.length < 100,
    ),
  );
});

// Synthetic export layouts. All identifiers are strings, including large numeric IDs.
const meta =
  "id\tcreated_time\tadset_id\tform_id\temail\tphone_number\r\nl:9007199254740993\t2026-04-02T10:00:00+0000\tas:1\tf:2\tbuyer@example.org\tp:+12125550100";
test("Meta prefixes, HubSpot secondary email, phone and multi-contact deal", () => {
  const contacts =
    "Record ID,Email,Additional email addresses,Phone number,Mobile phone number,Contact owner,Create Date,Facebook Lead ID\n9007199254740993,other@example.org,alt@example.org;buyer@example.org,2125550101,+1 212 555 0100,Lee,2026-04-02 15:48,9007199254740993";
  const crm = { ...file("crm", contacts), offset: "+05:30" };
  const source = file("source", meta);
  const deals = file(
    "deals",
    "Record ID,Associated Contact IDs\n42,9007199254740992; 9007199254740993",
  );
  const { results, coverage } = audit({ source, crm, deals }, 15);
  assert.deepEqual(results[0].flags, ["delay"]);
  assert.match(
    results[0].evidence,
    /lead → CRM 2.*email → CRM 2.*phone → CRM 2.*18 min/,
  );
  assert.equal(coverage.deals, 1);
  assert.deepEqual(
    run(
      meta,
      contacts,
      "Record ID,Associated Contact IDs\n9007199254740993,9007199254740992",
    ).results[0].flags,
    ["deal"],
  );
});
test("Salesforce Contact and OpportunityContactRole with separate mobile and work numbers", () => {
  const result = run(
    meta,
    "Id,Email,Phone,MobilePhone,OwnerId,CreatedDate\n003Example00001,buyer@example.org,2125550101,12125550100,005Example00001,2026-04-02T10:05:00.000+0000",
    "OpportunityId,ContactId\n006Example00001,003Example00001",
  );
  assert.deepEqual(result.results[0].flags, ["clear"]);
  assert.deepEqual(result.coverage, {
    matched: 1,
    owner: 1,
    deals: 1,
    timed: 1,
    existing: 0,
  });
});
test("Zoho secondary email and lookup ID, Pipedrive person-prefixed columns", () => {
  for (const [contacts, deals] of [
    [
      "Record Id,Email,Secondary Email,Phone,Mobile,Contact Owner,Created Time\nzcrm_001,,buyer@example.org,,12125550100,,2026-04-02T10:01:00Z",
      "Record Id,Contact Name.id\nzcrm_999,zcrm_001",
    ],
    [
      "Person - ID,Person - Email (Work),Person - Phone (Mobile),Person - Owner,Person - Add time\n123,buyer@example.org,12125550100,,2026-04-02T10:01Z",
      "Deal - ID,Person - ID\n456,123",
    ],
  ]) {
    const { results, coverage } = run(meta, contacts, deals);
    assert.deepEqual(results[0].flags, ["owner"]);
    assert.equal(coverage.timed, 1);
    assert.equal(coverage.deals, 1);
    assert.match(results[0].evidence, /email → CRM 2.*phone → CRM 2/);
  }
});
test("shared secondary numbers require review, repeated values in one contact do not", () => {
  const crm =
    "Email,Phone,Mobile Phone Number\nbuyer@example.org,12125550100,+12125550100";
  assert.deepEqual(run(meta, crm).results[0].flags, ["clear"]);
  assert.ok(
    run(
      meta,
      crm + "\nother@example.org,,12125550100",
    ).results[0].flags.includes("multiple"),
  );
  assert.deepEqual(
    run(meta, "Mobile Phone Number\n12125550100").results[0].flags,
    ["clear"],
  );
  assert.deepEqual(run("id\nl:123", "lead_id\n123").results[0].flags, [
    "missing",
  ]);
});
test("no implicit date order, local zone or rollover", () => {
  const options = { offset: "-04:00", order: "MDY" };
  assert.equal(
    timestamp("04/02/2026 12:05 AM", options),
    Date.parse("2026-04-02T04:05Z"),
  );
  assert.equal(
    timestamp("02.04.2026 12:05 PM", { ...options, order: "DMY" }),
    Date.parse("2026-04-02T16:05Z"),
  );
  assert.equal(
    timestamp("2026-04-02T12:05Z", options),
    Date.parse("2026-04-02T12:05Z"),
  );
  for (const [date, opt] of [
    ["04/02/2026 10:00", { offset: "+02:00" }],
    ["2026-04-02 10:00", {}],
    ["02/29/2026 01:00", options],
    ["04/02/2026 13:00 PM", options],
  ])
    assert.ok(Number.isNaN(timestamp(date, opt)));
  assert.throws(
    () =>
      audit(
        {
          source: file("source", meta),
          crm: { ...file("crm", "email\nbuyer@example.org"), offset: "+05:90" },
        },
        15,
      ),
    /offset/,
  );
});
