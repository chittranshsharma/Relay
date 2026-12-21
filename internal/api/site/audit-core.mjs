export const fields = {
  source: {
    lead: "Lead ID",
    email: "Email",
    phone: "Phone",
    time: "Submitted at",
  },
  crm: {
    lead: "Source lead ID",
    email: "Email",
    phone: "Phone",
    time: "Contact created",
    owner: "Owner",
    contact: "Contact ID",
  },
  deals: { contact: "Contact ID" },
};
const aliases = {
  lead: ["leadid", "sourceleadid", "facebookleadid", "metaleadid", "fbleadid"],
  email: ["email", "emailaddress", "workemail", "emailid"],
  phone: ["phone", "phonenumber", "mobile", "mobilenumber", "mobilephone"],
  time: [
    "createdtime",
    "createdat",
    "createddate",
    "createdon",
    "created",
    "createdatetime",
    "createdate",
    "submittedat",
  ],
  owner: [
    "owner",
    "contactowner",
    "assignedto",
    "ownerid",
    "assigneduser",
    "contactownerid",
  ],
  contact: ["contactid", "crmcontactid"],
};
export function guess(kind, headers) {
  return Object.fromEntries(
    Object.keys(fields[kind]).map((key) => {
      const names = [...aliases[key]];
      if (kind === "source" && key === "lead") names.push("id");
      if (kind === "crm" && key === "contact") names.push("id", "recordid");
      const matches = headers
        .map((h, i) =>
          names.includes(h.toLowerCase().replace(/[\s_-]/g, "")) ? i : -1,
        )
        .filter((i) => i >= 0);
      return [key, matches.length === 1 ? matches[0] : -1];
    }),
  );
}

export function parse(text) {
  text = text.replace(/^\uFEFF/, "");
  if (text.includes("\0")) throw Error("Save as UTF-8 and try again.");
  let first = "",
    inside = false;
  for (const c of text) {
    if (c === '"') inside = !inside;
    else if (!inside) {
      if (c === "\r" || c === "\n") break;
      if (c === "," || c === ";" || c === "\t") first += c;
    }
    if (first.length >= 200) throw Error("Limit each file to 200 columns.");
  }
  const sep = [",", "\t", ";"].sort(
    (a, b) => first.split(b).length - first.split(a).length,
  )[0];
  let headers,
    row = [],
    value = "",
    quoted = false,
    closed = false,
    cells = 0;
  const rows = [];
  for (let i = 0; i <= text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === undefined)
        throw Error("Unclosed quote at record " + (rows.length + 2) + ".");
      if (c !== '"') value += c;
      else if (text[i + 1] === '"') {
        value += c;
        i++;
      } else {
        quoted = false;
        closed = true;
      }
    } else if (c === sep || c === "\n" || c === "\r" || c === undefined) {
      if (++cells > 500000 || row.length >= 200)
        throw Error("Limit each file to 200 columns and 500,000 cells.");
      const explicit = closed;
      row.push(value.trim());
      value = "";
      closed = false;
      if (c === sep) continue;
      if (c === "\r" && text[i + 1] === "\n") i++;
      if (!headers) {
        headers = row;
        if (
          headers.some((h) => !h || h.length > 128) ||
          new Set(headers.map((h) => h.toLowerCase())).size !== headers.length
        )
          throw Error(
            "Use unique, non-empty column names up to 128 characters.",
          );
      } else if (row.length > 1 || row[0] || explicit) {
        if (row.length !== headers.length)
          throw Error(
            "Wrong column count at record " +
              (rows.length + 2) +
              ". Check separators and quotes.",
          );
        if (rows.length >= 20000)
          throw Error("Limit each file to 20,000 data rows.");
        rows.push(row);
      }
      row = [];
    } else if (c === '"' && !value && !closed) quoted = true;
    else if (c === '"' || closed)
      throw Error(
        "Unexpected quote or text at record " + (rows.length + 2) + ".",
      );
    else value += c;
    if (value.length > 32768) throw Error("Limit cells to 32,768 characters.");
  }
  if (!rows.length) throw Error("Include a header and at least one record.");
  return { headers, rows };
}

const keys = ["lead", "email", "phone"];
function identity(k, v) {
  if (!v || /^(?:null|none|n\/a|unknown|-)$/i.test(v)) return "";
  if (k === "email")
    return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v) ? v.toLowerCase() : "";
  if (k === "phone") {
    const digits = v.replace(/^p:/i, "").replace(/[\s().-]/g, "");
    return /^\+?\d{7,15}$/.test(digits) ? digits.replace(/^\+/, "") : "";
  }
  return v;
}
function timestamp(s) {
  const m =
    /^(\d{4}-\d\d-\d\d)[T ]([01]\d|2[0-3]):[0-5]\d(?::[0-5]\d(?:\.\d+)?)?(Z|[+-]\d\d:?\d\d)$/.exec(
      s,
    );
  if (
    !m ||
    !Number.isFinite(Date.parse(m[1])) ||
    new Date(m[1]).toISOString().slice(0, 10) !== m[1]
  )
    return NaN;
  return Date.parse(s.replace(" ", "T").replace(/([+-]\d\d)(\d\d)$/, "$1:$2"));
}
export const checks = {
  missing: [
    "No match",
    "Check the export scope and search the CRM before importing.",
  ],
  multiple: [
    "Multiple contacts",
    "Compare the matching records before merging.",
  ],
  conflict: [
    "Conflicting details",
    "Verify the identifiers against the original submission.",
  ],
  unknown: [
    "No usable key",
    "Check the columns or supply a shared identifier.",
  ],
  repeat: [
    "Repeated lead ID",
    "Check for repeated submissions before counting leads.",
  ],
  owner: ["No owner", "Assign a sales rep if the contact is active."],
  deal: ["No opportunity", "Confirm eligibility and check the deal export."],
  delay: ["Slow creation", "Check sync logs and routing delays."],
  clear: ["No flags", "Only the available checks passed."],
};
export function audit({ source, crm, deals }, limit) {
  if (!Number.isInteger(limit) || limit < 1 || limit > 10080)
    throw Error("Use a delay from 1 to 10,080 whole minutes.");
  const shared = keys.filter((k) => source.map[k] >= 0 && crm.map[k] >= 0);
  if (!shared.length)
    throw Error(
      "Map the same identifier in both exports. Use lead ID, email or phone.",
    );
  for (const file of [source, crm, deals].filter(Boolean)) {
    const selected = Object.values(file.map).filter((i) => i >= 0);
    if (selected.length !== new Set(selected).size)
      throw Error("Use each column only once per file.");
  }
  if (deals && (deals.map.contact < 0 || crm.map.contact < 0))
    throw Error("Map contact ID in both CRM and opportunities.");
  const index = new Map();
  function add(k, v, i) {
    if (!v) return;
    const key = k + ":" + v;
    const entry = index.get(key);
    if (entry) entry.count++;
    else index.set(key, { first: i, count: 1 });
  }
  crm.rows.forEach((row, i) => {
    for (const k of [...shared, "contact"])
      add(k, identity(k, row[crm.map[k]]), i);
  });
  const available = new Set();
  for (const key of index.keys()) available.add(key.split(":", 1)[0]);
  if (!shared.some((k) => available.has(k)))
    throw Error("No usable CRM identifiers. Check your mapping.");
  const links = new Set(
    deals?.rows
      .map((r) => identity("contact", r[deals.map.contact]))
      .filter(Boolean),
  );
  if (deals && !links.size) throw Error("No usable opportunity contact IDs.");
  for (const r of source.rows)
    add("source", identity("lead", r[source.map.lead]));
  const coverage = { matched: 0, owner: 0, deals: 0, timed: 0, existing: 0 };
  const results = source.rows.map((row, i) => {
    const flags = [],
      evidence = [];
    const v = (k) => identity(k, row[source.map[k]]);
    const usable = shared.filter((k) => v(k));
    const hits = usable.filter((k) => index.has(k + ":" + v(k)));
    const entries = hits.map((k) => index.get(k + ":" + v(k)));
    const candidate = entries[0]?.first;
    const contact = crm.rows[candidate];
    let matched = "";
    if (!usable.length) flags.push("unknown");
    else if (!hits.length) {
      const comparable = usable.some((k) => available.has(k));
      flags.push(comparable ? "missing" : "unknown");
      evidence.push("Checked " + usable.join(", "));
    } else {
      hits.forEach((k, n) =>
        evidence.push(
          k +
            " → CRM " +
            (entries[n].first + 2) +
            (entries[n].count > 1
              ? " and " + (entries[n].count - 1) + " more"
              : ""),
        ),
      );
      const id = identity("contact", contact[crm.map.contact]);
      const repeated = id && index.get("contact:" + id).count > 1;
      if (entries.some((e) => e.count > 1) || repeated) flags.push("multiple");
      if (repeated) evidence.push("Repeated CRM contact ID");
      const different = usable.filter((k) => {
        const other = identity(k, contact[crm.map[k]]);
        return other && other !== v(k);
      });
      if (entries.some((e) => e.first !== candidate)) {
        flags.push("conflict");
        evidence.push("Keys point to different CRM records");
      } else if (different.length) {
        flags.push("conflict");
        evidence.push("Differs on " + different.join(", "));
      }
      if (!flags.length) {
        matched = candidate + 2;
        coverage.matched++;
        if (crm.map.owner >= 0) {
          coverage.owner++;
          if (
            !identity("owner", contact[crm.map.owner]) ||
            /^unassigned$/i.test(contact[crm.map.owner])
          )
            flags.push("owner");
        }
        if (deals && id) {
          coverage.deals++;
          if (!links.has(id)) flags.push("deal");
        }
        const delta =
          timestamp(contact[crm.map.time]) - timestamp(row[source.map.time]);
        if (delta >= 0) {
          coverage.timed++;
          const minutes = Math.floor(delta / 60000);
          const seconds = (delta % 60000) / 1000;
          evidence.push(
            minutes +
              " min" +
              (seconds ? " " + seconds + " sec" : "") +
              " to creation",
          );
          if (delta > limit * 60000) flags.push("delay");
        } else if (delta < 0) {
          coverage.existing++;
          evidence.push("Contact predates lead");
        }
      }
    }
    if (index.get("source:" + v("lead"))?.count > 1) flags.push("repeat");
    if (!flags.length) flags.push("clear");
    return { record: i + 2, matched, flags, evidence: evidence.join(" · ") };
  });
  return { results, coverage };
}

// Only fixed labels, generated evidence and record numbers leave the page.
export function report(rows) {
  const lines = [
    ["Lead record", "Matched CRM record", "Findings", "Evidence", "Next steps"],
  ];
  for (const r of rows)
    lines.push([
      r.record,
      r.matched,
      r.flags.map((k) => checks[k][0]).join(" / "),
      r.evidence,
      r.flags.map((k) => checks[k][1]).join(" "),
    ]);
  return lines
    .map((line) =>
      line.map((v) => '"' + String(v).replaceAll('"', '""') + '"').join(","),
    )
    .join("\r\n");
}
