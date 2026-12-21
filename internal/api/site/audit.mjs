import { workspace } from "./workspace-ui.mjs";
import { openAgency, clearAgency } from "./agency-ui.mjs";
import { snapshot, compare, changes, comparisonCSV } from "./compare.mjs";
import { fields, parse, guess, audit, checks, report } from "./audit-core.mjs";

const $ = (s) => document.querySelector(s);
function node(tag, text, cls = "") {
  const el = document.createElement(tag);
  el.textContent = text;
  el.className = cls;
  return el;
}
const exportsInfo = {
  source: ["Lead submissions", "Meta instant forms or other lead exports"],
  crm: ["CRM contacts", "HubSpot, Salesforce, Zoho CRM or Pipedrive"],
  deals: ["Opportunities (optional)", "Include the linked contact IDs"],
};
const sample = {
  source:
    "id,email,created_time\nA,alex@example.org,2026-04-01T10:00Z\nB,bea@example.org,2026-04-01T10:00Z\nC,cam@example.org,2026-04-01T10:00Z\nD,dani@example.org,2026-04-01T10:00Z\nE,eli@example.org,2026-04-01T10:00Z\nF,flynn@example.org,2026-04-01T10:00Z",
  crm: "contact_id,email,owner,created_at\n1,alex@example.org,Kim,2026-04-01T10:01Z\n2,cam@example.org,Kim,2026-04-01T10:32Z\n3,dani@example.org,,2026-04-01T10:02Z\n4,eli@example.org,Lee,2026-04-01T10:03Z\n5,eli@example.org,Kim,2026-04-01T10:04Z\n6,flynn@example.org,Lee,2026-04-01T10:03Z",
  deals: "contact_id\n1\n2\n6",
};
const newer = {
  ...sample,
  crm: sample.crm
    .replace("1,alex@example.org", "1,bea@example.org")
    .replace("3,dani@example.org,,", "3,dani@example.org,Kim,"),
};
for (const [label, body] of [
  ["Submissions", sample.source],
  ["Contacts", sample.crm],
  ["Opportunities", sample.deals],
  ["Later contacts", newer.crm],
]) {
  const link = node("a", label + " ↓");
  link.href = URL.createObjectURL(new Blob([body], { type: "text/csv" }));
  link.download = label + ".csv";
  $("#downloads").append(link);
}
let files = {},
  example = false,
  results = [],
  filtered = [],
  page = 0;
let baseline = null,
  latest = null,
  comparisons = null,
  comparing = false;
const guide = $("#guide").textContent;
const size = 20;
const inputs = {};
const desk = workspace({
  audit: () => (example ? null : latest),
  reset: () => clear(),
  dirty: () => !!(baseline || latest || Object.keys(files).length),
});
function clear(keepClient = false) {
  if (keepClient !== true) desk.detach();
  clearAgency();
  baseline = null;
  latest = null;
  comparisons = null;
  comparing = false;
  $("#join").replaceChildren();
  $("#compareError").textContent = "";
  $("#baseline").hidden = true;
  $("#baseline").textContent = "";
  $("#sample").hidden = false;
  $("#clear").textContent = "Clear files";
  $("#stage").textContent = "Choose your exports";
  $("#run").textContent = "Run free audit →";
  files = {};
  results = [];
  filtered = [];
  example = false;
  $("#error").textContent = "";
  $("#minutes").value = 15;
  $("#files").replaceChildren();
  $("tbody").replaceChildren();
  $("#filter").replaceChildren();
  $("#counts").replaceChildren();
  $("#coverage").textContent =
    $("#summary").textContent =
    $("#range").textContent =
      "";
  for (const [key, [title, description]] of Object.entries(exportsInfo)) {
    const section = node("div", "", "source");
    const line = node("div", "", "file");
    const info = node("div", "");
    const status = node("p", description);
    const input = node("input", "");
    input.type = "file";
    input.accept = ".csv,.tsv,.txt";
    input.setAttribute("aria-label", title);
    input.autocomplete = "off";
    const mapping = node("div", "");
    const remove = node("button", "Remove", "link");
    remove.hidden = true;
    remove.onclick = () => {
      input.value = "";
      input.dispatchEvent(new Event("change"));
      input.focus();
    };
    inputs[key] = { input, status, mapping, remove };
    info.append(node("h3", title), status, remove);
    line.append(info, input);
    section.append(line, mapping);
    $("#files").append(section);
    input.onchange = async () => {
      const file = input.files[0];
      delete files[key];
      $("#error").textContent = "";
      status.textContent = description;
      mapping.replaceChildren();
      mapping.className = "";
      remove.hidden = !file;
      if (!file) return;
      status.textContent = "Reading locally…";
      try {
        if (file.size > 5000000) throw Error("Choose a file under 5 MB.");
        const data = await file.arrayBuffer();
        if (input !== inputs[key].input || input.files[0] !== file) return;
        let text;
        try {
          const [a, b] = new Uint8Array(data);
          const encoding =
            a === 255 && b === 254
              ? "utf-16le"
              : a === 254 && b === 255
                ? "utf-16be"
                : "utf-8";
          text = new TextDecoder(encoding, { fatal: true }).decode(data);
        } catch {
          throw Error("Save the file as UTF-8 CSV or TSV.");
        }
        load(key, text, file.name);
      } catch (err) {
        if (input === inputs[key].input && input.files[0] === file) {
          status.textContent = "File unavailable";
          $("#error").textContent = title + " — " + err.message;
        }
      }
    };
  }
  $("#results").hidden = true;
  $("#setup").hidden = false;
}
function timingOptions(key, file, mapping) {
  const zone = node("input", "");
  zone.type = "text";
  zone.placeholder = "+05:30";
  zone.maxLength = 6;
  zone.autocomplete = "off";
  zone.oninput = () => {
    file.offset = zone.value.trim();
  };
  const format = node("select", "");
  format.add(new Option("Year first only", ""));
  format.add(new Option("Also day first", "DMY"));
  format.add(new Option("Also month first", "MDY"));
  format.onchange = () => {
    file.order = format.value;
  };
  const note = node(
    "p",
    "Some dates have no time zone. To check delays, enter the UTC offset used in this export. For daylight saving changes, use timestamps with offsets.",
    "muted",
  );
  note.className += " timing";
  mapping.append(note);
  for (const [label, input] of [
    ["UTC offset", zone],
    ["Date order", format],
  ]) {
    const control = node("label", label);
    input.setAttribute("aria-label", exportsInfo[key][0] + " — " + label);
    control.append(input);
    mapping.append(control);
  }
  return () => {
    const i = file.map.time;
    const visible =
      i >= 0 &&
      file.rows.some((r) => r[i] && !/(Z|[+-]\d\d:?\d\d)$/.test(r[i]));
    for (const el of [note, zone.parentElement, format.parentElement])
      el.hidden = !visible;
    if (!visible) {
      zone.value = "";
      file.offset = "";
    }
  };
}
function load(key, text, name) {
  const file = parse(text);
  file.map = guess(key, file.headers);
  const { status, mapping } = inputs[key];
  status.textContent = name + " · " + file.rows.length + " records";
  mapping.className = "map";
  let refresh;
  for (const [field, label] of Object.entries(fields[key])) {
    const control = node("label", label);
    const select = node("select", "");
    select.setAttribute("aria-label", exportsInfo[key][0] + " — " + label);
    select.add(new Option("Skip", "-1"));
    file.headers.forEach((h, i) => select.add(new Option(h, String(i))));
    select.value = String(file.map[field]);
    select.onchange = () => {
      file.map[field] = Number(select.value);
      if (field === "time") refresh();
    };
    control.append(select);
    mapping.append(control);
  }
  if (key !== "deals") {
    refresh = timingOptions(key, file, mapping);
    refresh();
  }
  files[key] = file;
}
function render() {
  const start = page * size;
  const rows = filtered.slice(start, start + size);
  $("#range").textContent = rows.length
    ? start + 1 + "–" + (start + rows.length) + " of " + filtered.length
    : "No records in this view";
  $("#pages").hidden = filtered.length <= size;
  $("#prev").disabled = !page;
  $("#next").disabled = start + size >= filtered.length;
  $("tbody").replaceChildren(
    ...rows.map((r) => {
      const tr = node("tr", "");
      if (comparing) {
        tr.append(
          node("td", (r.earlier || "—") + " → " + (r.later || "—")),
          node("td", r.tags.map((t) => changes[t]).join(", ")),
          node("td", r.before + " → " + r.after),
          node("td", r.detail),
        );
        return tr;
      }
      tr.append(
        node("td", r.record),
        node(
          "td",
          r.flags.map((k) => checks[k][0]).join(" · "),
          r.flags.includes("clear") ? "" : "warning",
        ),
        node("td", r.evidence || "No comparable identifier"),
        node("td", r.flags.map((k) => checks[k][1]).join(" ")),
      );
      return tr;
    }),
  );
}
function filter() {
  const val = $("#filter").value;
  for (const b of $("#counts").children)
    b.setAttribute("aria-pressed", String(b.dataset.filter === val));
  filtered = comparing
    ? comparisons.filter((r) => val === "all" || r.tags.includes(val))
    : results.filter(
        (r) =>
          val === "all" ||
          (val === "review"
            ? !r.flags.includes("clear")
            : r.flags.includes(val)),
      );
  page = 0;
  render();
}
function run() {
  try {
    if (!files.source || !files.crm)
      throw Error("Choose a valid lead file and a CRM file to continue.");
    if (inputs.deals.input.files.length && !files.deals)
      throw Error("Check or remove the opportunities file.");
    const limit = $("#minutes").valueAsNumber;
    const data = audit(files, limit);
    comparisons = baseline
      ? compare(baseline, snapshot(data, baseline.key))
      : null;
    latest = data;
    desk.prepare();
    results = data.results;
    showReport(!!comparisons);
  } catch (err) {
    $("#error").textContent = err.message;
  }
}
function showReport(isComparison) {
  comparing = isComparison;
  $("#auditScope").textContent = baseline
    ? "Saves the later audit only."
    : "Saves counts only, without lead details.";
  const data = latest,
    limit = data.limit;
  $("#stamp").textContent = example ? "SAMPLE" : "LOCAL";
  $("#results").classList.toggle("comparing", comparing);
  $("#headline").textContent = comparing
    ? "Audit comparison"
    : baseline
      ? "Later audit"
      : "Audit report";
  $("#guide").textContent = comparing
    ? "Recovered means a previously missing lead now has one CRM match. New leaks and recurring issues require comparable checks. First-seen and earlier-only records are separate. Counts can overlap."
    : guide;
  $("#download").textContent = comparing
    ? "Download comparison ↓"
    : "Download full CSV ↓";
  $("#toggle").hidden = !baseline;
  $("#toggle").textContent = comparing ? "View later audit" : "View comparison";
  $("#comparePanel").hidden = !!baseline;
  const headings = comparing
    ? ["Rows (old → new)", "Change", "Earlier → later", "Details"]
    : ["Lead row", "Findings", "Evidence", "Next steps"];
  document
    .querySelectorAll("thead th")
    .forEach((th, i) => (th.textContent = headings[i]));
  const select = $("#filter");
  const counts = $("#counts");
  counts.replaceChildren();
  function metric(key, name, value, n) {
    const button = node("button", "");
    button.append(node("strong", value), node("span", name));
    button.disabled = !n;
    button.dataset.filter = key;
    button.onclick = () => {
      select.value = select.value === key ? "all" : key;
      filter();
    };
    counts.append(button);
  }
  if (comparing) {
    const pairs = comparisons.filter((r) => r.earlier && r.later).length;
    $("#summary").textContent =
      pairs + " paired by " + fields.source[baseline.key];
    $("#coverage").textContent =
      baseline.records.length +
      " earlier records · " +
      results.length +
      " later records · " +
      (pairs
        ? "Rows show earlier → later."
        : "No unique keys in common. Check the source files and column mappings.");
    select.replaceChildren(
      new Option("All records (" + comparisons.length + ")", "all"),
    );
    for (const [key, title] of Object.entries(changes)) {
      const n = comparisons.filter((r) => r.tags.includes(key)).length;
      if (n) select.add(new Option(title + " (" + n + ")", key));
      if (["recovered", "fresh", "recurring", "fixed", "review"].includes(key))
        metric(key, title, n, n);
    }
  } else {
    if (!baseline) {
      const join = $("#join");
      join.replaceChildren();
      for (const key of ["lead", "email", "phone"])
        if (data.comparison.some((r) => r[key]))
          join.add(new Option(fields.source[key], key));
      $("#pin").disabled = !join.options.length;
      $("#compareError").textContent = join.options.length
        ? ""
        : "Map a lead ID, email or phone to compare audits.";
      $("#pin").textContent = example
        ? "Compare sample audits →"
        : "Keep this audit & continue →";
    }
    const c = data.coverage;
    const count = (k) => results.filter((r) => r.flags.includes(k)).length;
    const review = results.length - count("clear");
    $("#summary").textContent =
      review + " of " + results.length + " flagged for review";
    const comparable = results.length - count("unknown");
    for (const [key, n] of Object.entries({
      missing: comparable,
      multiple: comparable,
      owner: c.owner,
      deal: c.deals,
      delay: c.timed,
    })) {
      metric(key, checks[key][0], n ? count(key) : "—", count(key));
    }
    $("#coverage").textContent =
      c.matched +
      " records with one consistent match · " +
      c.owner +
      " checked for owners · " +
      c.deals +
      " checked for opportunities · " +
      c.timed +
      " timed against " +
      limit +
      " min · " +
      c.existing +
      " pre-existing contacts.";

    select.replaceChildren(
      new Option("All records (" + results.length + ")", "all"),
      new Option("Needs review (" + review + ")", "review"),
    );
    for (const [key, [title]] of Object.entries(checks)) {
      const n = count(key);
      if (n) select.add(new Option(title + " (" + n + ")", key));
    }
  }
  filter();
  $("#setup").hidden = true;
  $("#results").hidden = false;
  $("#edit").hidden = example;
  $("#reset").textContent = example ? "Audit my files" : "Start over";
  $("#headline").focus({ preventScroll: true });
  window.scrollTo(0, 0);
}
$("#toggle").onclick = () => showReport(!comparing);
function keepEarlier() {
  const key = $("#join").value;
  const saved = snapshot(latest, key);
  const demoMode = example;
  clear(true);
  desk.restore();
  baseline = saved;
  $("#minutes").value = saved.limit;
  if (demoMode) {
    example = true;
    for (const k of Object.keys(newer)) load(k, newer[k], "Later sample");
    run();
    return;
  }
  $("#sample").hidden = true;
  $("#stage").textContent = "Choose the later exports";
  $("#clear").textContent = "Discard both audits";
  $("#run").textContent = "Compare audits →";
  $("#baseline").hidden = false;
  $("#baseline").textContent =
    saved.records.length +
    " earlier records kept in this tab. Map " +
    fields.source[key] +
    " in the later lead file. Use the same business, matching fields and export scope. Reloading clears both audits.";
  window.scrollTo(0, 0);
  inputs.source.input.focus({ preventScroll: true });
}
$("#pin").onclick = keepEarlier;
function reset() {
  clear();
  if (location.hash) history.replaceState(null, "", location.pathname);
  window.scrollTo(0, 0);
  inputs.source.input.focus({ preventScroll: true });
}
function demo() {
  if (
    Object.values(inputs).some(({ input }) => input.files.length) &&
    !confirm("Replace selected files with sample data?")
  )
    return;
  clear();
  example = true;
  for (const key of Object.keys(sample)) load(key, sample[key], "Sample");
  run();
}
$("#agencyOpen").onclick = () =>
  openAgency(latest, comparing ? comparisons : null, example);
$("#download").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([comparing ? comparisonCSV(comparisons) : report(results)], {
      type: "text/csv;charset=utf-8",
    }),
  );
  link.download = comparing
    ? example
      ? "relay-sample-comparison.csv"
      : "relay-comparison.csv"
    : example
      ? "relay-sample.csv"
      : "relay-audit.csv";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};
$("#edit").onclick = () => {
  $("#results").hidden = true;
  $("#setup").hidden = false;
  $("#error").textContent = "";
  inputs.source.input.focus();
};
$("#run").onclick = run;
$("#filter").onchange = filter;
for (const b of document.querySelectorAll(".reset")) b.onclick = reset;
for (const [id, step] of [
  ["prev", -1],
  ["next", 1],
])
  $("#" + id).onclick = () => {
    page += step;
    render();
    $("#filter").focus();
  };
$("#sample").onclick = (e) => {
  e.preventDefault();
  demo();
};
window.addEventListener("pagehide", () => clear());
clear();
if (location.hash === "#sample" || location.hash === "#compare") {
  demo();
  if (location.hash === "#compare") keepEarlier();
}

if (location.hash === "#workspace") desk.open();
