import { checks, csv } from "./audit-core.mjs";

export const changes = {
  recovered: "Recovered",
  fresh: "New leaks",
  recurring: "Recurring",
  fixed: "Issues fixed",
  first: "First seen",
  absent: "Earlier only",
  review: "Check manually",
  stable: "Still clear",
};

// A snapshot retains the join key and the evidence needed to compare checks.
export function snapshot(data, key) {
  const records = data.results.map(({ record, flags, matched }, i) => {
    const meta = data.comparison[i];
    return {
      key: meta[key],
      sourceID: meta.lead,
      // Check the exact inputs used for matching before inferring a change.
      inputs: meta.usable.split(",").map((field) => meta[field]),
      record,
      flags,
      matched: !!matched,
      checked: meta.checked,
      usable: meta.usable,
    };
  });
  if (!records.some((r) => r.key))
    throw Error(
      "Choose a mapped identifier with usable values in the lead file.",
    );
  return { records, key, limit: data.limit };
}

function index(records) {
  const map = new Map();
  for (const r of records) {
    if (r.key) map.set(r.key, map.has(r.key) ? null : r);
  }
  return map;
}
const label = (k) => checks[k][0];
const describe = (r) => (r ? r.flags.map(label).join(", ") : "—");

export function compare(before, after) {
  if (before.key !== after.key)
    throw Error("Use the same comparison key in both audits.");
  const old = index(before.records),
    current = index(after.records);
  const rows = [];
  function add(a, b, tags, notes) {
    // Never include raw keys or file contents in the view model.
    rows.push({
      earlier: a?.record ?? "",
      later: b?.record ?? "",
      tags,
      before: describe(a),
      after: describe(b),
      detail: notes.join(" · "),
    });
  }
  function ambiguous(r) {
    return (
      !r.key ||
      old.get(r.key) === null ||
      current.get(r.key) === null ||
      r.flags.includes("repeat")
    );
  }
  for (const b of after.records) {
    const a = old.get(b.key);
    if (ambiguous(b) || a?.flags.includes("repeat")) {
      add(
        null,
        b,
        ["review"],
        ["Missing or repeated comparison key or lead ID"],
      );
      continue;
    }
    if (!a) {
      add(null, b, ["first"], ["No earlier record for this key"]);
      continue;
    }
    if (
      !a.usable ||
      a.usable !== b.usable ||
      a.sourceID !== b.sourceID ||
      a.inputs.some((v, i) => v !== b.inputs[i])
    ) {
      add(a, b, ["review"], ["Lead identifiers changed or unavailable"]);
      continue;
    }
    const tags = new Set(),
      notes = [];
    const timingChanged = before.limit !== after.limit;
    if (a.flags.includes("missing") && b.matched) {
      tags.add("recovered");
      notes.push("Previously missing, now one CRM match");
    }
    for (const k of new Set([...a.flags, ...b.flags])) {
      if (k === "clear") continue;
      const had = a.flags.includes(k),
        has = b.flags.includes(k);
      if (
        !a.checked.includes(k) ||
        !b.checked.includes(k) ||
        (k === "delay" && timingChanged)
      ) {
        tags.add("review");
        notes.push(
          label(k) +
            (k === "delay" && timingChanged
              ? " — delay limit changed"
              : " — check unavailable in one audit"),
        );
      } else if (had && has) {
        tags.add("recurring");
        notes.push("Still flagged — " + label(k));
      } else if (has) {
        tags.add("fresh");
        notes.push("New — " + label(k));
      } else if (k !== "missing" || !b.matched) {
        if (!b.matched) {
          tags.add("review");
          notes.push("CRM match unresolved");
        } else {
          tags.add("fixed");
          notes.push("Fixed — " + label(k));
        }
      }
    }
    if (!tags.size && a.checked.join() !== b.checked.join()) {
      tags.add("review");
      notes.push("Check coverage changed");
    }
    if (!tags.size) {
      tags.add("stable");
      notes.push("No flags on available checks");
    }
    add(a, b, [...tags], notes);
  }
  for (const a of before.records) {
    if (ambiguous(a) || current.get(a.key)?.flags.includes("repeat"))
      add(
        a,
        null,
        ["review"],
        ["Missing or repeated comparison key or lead ID"],
      );
    else if (!current.has(a.key))
      add(a, null, ["absent"], ["No later record for this key"]);
  }
  return rows;
}

export function comparisonCSV(rows) {
  return csv([
    [
      "Earlier lead row",
      "Later lead row",
      "Change",
      "Earlier findings",
      "Later findings",
      "Details",
    ],
    ...rows.map((r) => [
      r.earlier,
      r.later,
      r.tags.map((t) => changes[t]).join(", "),
      r.before,
      r.after,
      r.detail,
    ]),
  ]);
}
