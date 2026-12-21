import test from "node:test";
import assert from "node:assert/strict";
import {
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
