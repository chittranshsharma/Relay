import { listClients, importClients } from "./workspace.mjs";
const encoder = new TextEncoder();
const max = 32 * 1024 * 1024;
async function cryptKey(password, salt) {
  if (password.trim().length < 12)
    throw Error("Use a passphrase of at least 12 characters.");
  const key = await crypto.subtle.importKey(
    "raw",
    encoder.encode(password),
    "PBKDF2",
    false,
    ["deriveKey"],
  );
  return crypto.subtle.deriveKey(
    { name: "PBKDF2", salt, iterations: 600000, hash: "SHA-256" },
    key,
    { name: "AES-GCM", length: 256 },
    false,
    ["encrypt", "decrypt"],
  );
}
function encodeLogo(image) {
  if (!image) return null;
  let raw = "";
  for (let i = 0; i < image.data.length; i += 8192)
    raw += String.fromCharCode(...image.data.subarray(i, i + 8192));
  return { width: image.width, height: image.height, pixels: btoa(raw) };
}
function clean(row) {
  const { name, agency, accent, logo, history } = row;
  if (
    typeof name !== "string" ||
    !name.trim() ||
    name.length > 52 ||
    typeof agency !== "string" ||
    agency.length > 52 ||
    !["blue", "ink", "forest", "plum"].includes(accent) ||
    !Array.isArray(history)
  )
    throw Error();
  const dates = new Set();
  const entries = history.map((item) => {
    const {
      date,
      total,
      review,
      matched,
      comparable,
      missing,
      unassigned,
      owners,
      late,
      timed,
      limit,
    } = item;
    const counts = {
      total,
      review,
      matched,
      comparable,
      missing,
      unassigned,
      owners,
      late,
      timed,
      limit,
    };
    if (
      typeof date !== "string" ||
      new Date(date).toISOString().slice(0, 10) !== date ||
      dates.has(date) ||
      Object.values(counts).some(
        (n) => !Number.isInteger(n) || n < 0 || n > 20000,
      ) ||
      !total ||
      !limit ||
      limit > 10080 ||
      review > total ||
      matched + missing > comparable ||
      comparable > total ||
      unassigned > owners ||
      owners > matched ||
      late > timed ||
      timed > matched
    )
      throw Error();
    dates.add(date);
    return { date, ...counts };
  });
  let image = null;
  if (logo) {
    const { width, height, pixels } = logo;
    if (
      !Number.isInteger(width) ||
      !Number.isInteger(height) ||
      width < 1 ||
      height < 1 ||
      width > 600 ||
      height > 240 ||
      pixels.length > 768000
    )
      throw Error();
    image = new ImageData(
      Uint8ClampedArray.from(atob(pixels), (c) => c.charCodeAt(0)),
      width,
      height,
    );
  }
  return { name: name.trim(), agency, accent, history: entries, logo: image };
}
export async function seal(rows, password) {
  if (!rows.length) throw Error("Save a client before creating a backup.");
  const data = encoder.encode(
    JSON.stringify(
      rows.map(({ name, agency, accent, logo, history }) => ({
        name,
        agency,
        accent,
        logo: encodeLogo(logo),
        history,
      })),
    ),
  );
  if (data.length + 45 > max)
    throw Error("Backup exceeds 32 MiB. Reduce logo sizes first.");
  const salt = crypto.getRandomValues(new Uint8Array(16)),
    iv = crypto.getRandomValues(new Uint8Array(12));
  const encrypted = await crypto.subtle.encrypt(
    { name: "AES-GCM", iv, additionalData: Uint8Array.of(1) },
    await cryptKey(password, salt),
    data,
  );
  return new Blob([Uint8Array.of(1), salt, iv, encrypted]);
}
export async function unseal(file, password) {
  if (file.size > max || file.size < 46)
    throw Error("Choose a Relay backup up to 32 MiB.");
  const bytes = new Uint8Array(await file.arrayBuffer());
  const key = await cryptKey(password, bytes.slice(1, 17));
  try {
    if (bytes[0] !== 1) throw Error();
    const plain = await crypto.subtle.decrypt(
      {
        name: "AES-GCM",
        iv: bytes.slice(17, 29),
        additionalData: bytes.slice(0, 1),
      },
      key,
      bytes.slice(29),
    );
    const rows = JSON.parse(new TextDecoder().decode(plain));
    if (!Array.isArray(rows) || !rows.length) throw Error();
    return rows.map(clean);
  } catch {
    throw Error("Cannot unlock backup. Check the passphrase and file.");
  }
}
export function backups(refresh) {
  const $ = (id) => document.getElementById(id);
  const status = $("backupStatus"),
    pass = $("passphrase"),
    file = $("backupFile");
  async function run(restore) {
    $("restore").disabled = $("exportBackup").disabled = true;
    status.textContent = "Working locally…";
    const password = pass.value;
    pass.value = "";
    try {
      if (restore) {
        if (!file.files.length) throw Error("Choose a backup file first.");
        const rows = await unseal(file.files[0], password);
        if (
          !confirm(
            "Restore " +
              rows.length +
              " client profiles? Matching names will be saved as copies.",
          )
        ) {
          status.textContent = "Restore cancelled.";
          return;
        }
        await importClients(rows);
        status.textContent = "Restored " + rows.length + " profiles.";
        await refresh();
      } else {
        const blob = await seal(await listClients(), password);
        const a = document.createElement("a");
        a.href = URL.createObjectURL(blob);
        a.download = "relay-workspace.relay";
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 1000);
        status.textContent =
          "Encrypted backup created. Keep your passphrase separately.";
      }
    } catch (e) {
      status.textContent = e.message;
    } finally {
      file.value = "";
      $("restore").disabled = $("exportBackup").disabled = false;
    }
  }
  $("restore").onclick = () => run(true);
  $("exportBackup").onclick = () => run(false);
}
