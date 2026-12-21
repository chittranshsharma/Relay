import { summarize, estimate } from "./agency.mjs";
const $ = (id) => document.getElementById(id);
const text = (tag, value) => {
  const el = document.createElement(tag);
  el.textContent = value;
  return el;
};
let model = null,
  logoStatus = "";
function figures(id, rows) {
  $(id).replaceChildren(
    ...rows.map(([label, value]) => {
      const box = document.createElement("div");
      box.append(text("strong", value), text("span", label));
      return box;
    }),
  );
}
function update() {
  if (!model) return;
  $("sheet").className = $("accent").value;
  $("byline").textContent = $("agencyName").value.trim() || "Relay";
  $("recipient").textContent = [
    $("clientName").value.trim(),
    $("period").value.trim(),
  ]
    .filter(Boolean)
    .join("  /  ");
  let error = logoStatus;
  $("risk").hidden = true;
  try {
    const calc = estimate(
      model.eligible,
      $("dealValue").value.trim(),
      $("closeRate").value.trim(),
      $("currency").value,
    );
    if (calc) {
      $("risk").hidden = false;
      const unavailable =
        !model.comparable || (model.missing > 0 && !model.eligible);
      $("amount").textContent = unavailable ? "Unavailable" : calc.value;
      $("formula").textContent = !model.comparable
        ? "No submissions could be checked for a CRM match."
        : unavailable
          ? "All unmatched submissions have repeated identifiers."
          : calc.formula;
      $("caveat").textContent =
        (model.movement ? "Later audit only. " : "") +
        (model.missing - model.eligible) +
        " unmatched records excluded for repeated identifiers. This scenario uses supplied assumptions. Actual losses are unknown.";
    }
  } catch (e) {
    error = e.message;
  }
  $("agencyError").textContent = error;
  $("savePDF").disabled = !!error;
}
export function openAgency(data, comparisons, sample) {
  model = summarize(data, comparisons);
  $("results").hidden = true;
  $("agency").hidden = false;
  $("issued").textContent =
    (sample ? "SAMPLE  /  " : "") +
    new Date().toLocaleDateString("en-GB", { dateStyle: "medium" });
  $("reportTitle").textContent = comparisons
    ? "Lead audit comparison"
    : "Lead audit";
  $("narrative").textContent = model.summary;
  figures("totals", model.metrics);
  $("movementWrap").hidden = !comparisons;
  if (comparisons) figures("movement", model.movement);
  $("breakdown").replaceChildren(
    ...model.findings.map(([label, n, checked]) => {
      const row = document.createElement("div");
      row.append(
        text("span", label),
        text("b", checked ? n + " / " + checked : "Unchecked"),
      );
      return row;
    }),
  );
  $("priorities").replaceChildren(...model.actions.map((v) => text("li", v)));
  $("limitations").textContent =
    (comparisons
      ? "Figures describe the later audit. Recovered means a missing record now has one match. "
      : "") +
    "Checks show flagged / checked. Counts can overlap. Export gaps can hide contacts. Creation delay measures time to CRM entry.";
  update();
  $("agencyTitle").focus({ preventScroll: true });
  window.scrollTo(0, 0);
}
function clearLogo() {
  $("logo").value = "";
  $("mark").width = 0;
  $("mark").hidden = true;
  $("removeLogo").hidden = true;
  logoStatus = "";
}
export function clearAgency() {
  model = null;
  clearLogo();
  $("branding").reset();
  $("agency").hidden = true;
  for (const id of [
    "byline",
    "recipient",
    "amount",
    "formula",
    "caveat",
    "narrative",
    "totals",
    "movement",
    "breakdown",
    "priorities",
    "agencyError",
  ])
    $(id).replaceChildren();
}
$("removeLogo").onclick = () => {
  clearLogo();
  update();
};
$("logo").onchange = async () => {
  const file = $("logo").files[0];
  if (!file) {
    clearLogo();
    update();
    return;
  }
  $("mark").hidden = true;
  $("removeLogo").hidden = false;
  logoStatus = "Reading logo…";
  update();
  let bitmap;
  try {
    if (file.size > 2000000) throw Error();
    const [a, b, c, d] = new Uint8Array(await file.slice(0, 4).arrayBuffer());
    if (
      !(a === 255 && b === 216 && c === 255) &&
      !(a === 137 && b === 80 && c === 78 && d === 71)
    )
      throw Error();
    bitmap = await createImageBitmap(file);
    if (file !== $("logo").files[0]) return;
    const scale = Math.min(1, 600 / bitmap.width, 240 / bitmap.height);
    const canvas = $("mark");
    canvas.width = Math.max(1, Math.round(bitmap.width * scale));
    canvas.height = Math.max(1, Math.round(bitmap.height * scale));
    canvas
      .getContext("2d")
      .drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    canvas.hidden = false;
    logoStatus = "";
  } catch {
    if (file !== $("logo").files[0]) return;
    logoStatus = "Choose a valid PNG or JPEG logo under 2 MB, or remove it.";
  } finally {
    bitmap?.close();
  }
  update();
};
$("branding").onsubmit = (e) => e.preventDefault();
$("branding").oninput = update;
$("savePDF").onclick = async () => {
  await document.fonts.ready;
  update();
  if (model && !$("agency").hidden && !$("savePDF").disabled) window.print();
};
$("agencyBack").onclick = () => {
  $("agency").hidden = true;
  $("results").hidden = false;
  $("agencyOpen").focus();
};

export function readBrand() {
  if (logoStatus) throw Error(logoStatus);
  const mark = $("mark");
  return {
    agency: $("agencyName").value.trim(),
    accent: $("accent").value,
    logo: mark.hidden
      ? null
      : mark.getContext("2d").getImageData(0, 0, mark.width, mark.height),
  };
}
export function applyBrand(client) {
  clearLogo();
  $("agencyName").value = client.agency;
  $("clientName").value = client.name;
  $("accent").value = client.accent;
  if (client.logo) {
    const mark = $("mark");
    mark.width = client.logo.width;
    mark.height = client.logo.height;
    mark.getContext("2d").putImageData(client.logo, 0, 0);
    mark.hidden = false;
    $("removeLogo").hidden = false;
  }
  update();
}
