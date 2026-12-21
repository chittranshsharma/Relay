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
let files = {},
  example = false,
  results = [],
  filtered = [],
  page = 0;
const size = 20;
const inputs = {};
function clear() {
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
  filtered = results.filter(
    (r) =>
      val === "all" ||
      (val === "review" ? !r.flags.includes("clear") : r.flags.includes(val)),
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
    results = data.results;
    const c = data.coverage;
    const count = (k) => results.filter((r) => r.flags.includes(k)).length;
    const review = results.length - count("clear");
    $("#summary").textContent =
      review + " of " + results.length + " flagged for review";
    const comparable = results.length - count("unknown");
    const counts = $("#counts");
    counts.replaceChildren();
    for (const [key, n] of Object.entries({
      missing: comparable,
      multiple: comparable,
      owner: c.owner,
      deal: c.deals,
      delay: c.timed,
    })) {
      const button = node("button", "");
      button.append(
        node("strong", n ? count(key) : "—"),
        node("span", checks[key][0]),
      );
      button.disabled = !count(key);
      button.dataset.filter = key;
      button.onclick = () => {
        $("#filter").value = $("#filter").value === key ? "all" : key;
        filter();
      };
      counts.append(button);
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
    $("#stamp").textContent = example ? "SAMPLE" : "LOCAL";
    const select = $("#filter");
    select.replaceChildren(
      new Option("All records (" + results.length + ")", "all"),
      new Option("Needs review (" + review + ")", "review"),
    );
    for (const [key, [title]] of Object.entries(checks)) {
      const n = count(key);
      if (n) select.add(new Option(title + " (" + n + ")", key));
    }
    filter();
    $("#setup").hidden = true;
    $("#results").hidden = false;
    $("#edit").hidden = example;
    $("#reset").textContent = example ? "Audit my files" : "Start over";
    $("#headline").focus({ preventScroll: true });
    window.scrollTo(0, 0);
  } catch (err) {
    $("#error").textContent = err.message;
  }
}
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
$("#download").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([report(results)], { type: "text/csv;charset=utf-8" }),
  );
  link.download = example ? "relay-sample.csv" : "relay-audit.csv";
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
window.addEventListener("pagehide", clear);
clear();
if (location.hash === "#sample") demo();
